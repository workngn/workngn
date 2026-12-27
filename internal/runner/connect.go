// Package runner connects a person's computer to a workspace and runs agents there
// under the rules the owner set for each folder.
package runner

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"workbench/internal/api"
	"workbench/internal/buildinfo"
	"workbench/internal/prices"
	"workbench/internal/runner/apikey"
	"workbench/internal/runner/keychain"
	"workbench/internal/runner/tool"
	"workbench/internal/visible"
)

// Runner talks to the person in its window. Create it with New.
type Runner struct {
	store store
	home  string // the person's home folder
	in    io.Reader
	out   io.Writer
	app   *app          // nil for a person in a terminal
	every time.Duration // between two questions to the server
	tries int           // for a yes without a reply
	limit time.Duration // for one answer from the server

	Diagnostics io.Writer // warnings in a terminal, nil to use out

	// Helper starts our own program as the helper that looks after another program: its path, then
	// HelperCommand. Without it, nothing else is ever started, and every check says unknown.
	Helper  []string
	find    func(name string) (string, error) // where a program is
	apps    []string                          // the folders with the person's apps
	checked time.Time                         // when keepTools last looked

	wake      chan struct{} // the server has something to do for us
	begins    chan struct{} // a run begins, so the page should know the programs of now
	real      bool          // this program starts the real Claude Code, and no pretend one
	keys      apikey.Place  // where the person's API key lies. Nil if this program can't keep one
	otherKeys apikey.Place  // where their key of OpenAI or Google lies, for OpenCode. Nil too
	kimiKeys  apikey.Place  // where their key of Moonshot AI lies, for Kimi. Nil too
	usedKeys  *usedKeys
	codexOn   bool // see tool.CodexIsOn
	kimiOn    bool // see tool.KimiIsOn

	openCodeOn bool                      // see tool.OpenCodeIsOn
	companies  map[string]prices.Company // who gets a key of OpenAI or Google. Nil means the real ones. A test uses its own

	kimiAddress string // who answers Kimi. Empty means the real company. A test uses its own

	Timing    Timing            // a test shortens it
	transport http.RoundTripper // nil is the normal one. A test uses its own
}

// ProgramName is what people type. Beta, Canary and the test builds of pull requests have names of their own.
func ProgramName() string { return ofChannel("workngn-runner") }

// settingsFolder has the project's older name, because computers that are connected keep their settings there. Another
// name would lose their connection and the work of their agents. The package keyplaces knows all of these folders.
func settingsFolder() string { return ofChannel("workbench-runner") }

func ofChannel(name string) string {
	if channel := buildinfo.Channel(); channel != "" {
		return name + "-" + channel
	}
	return name
}

// New returns a Runner that keeps its file in the person's settings folder.
func New(in io.Reader, out io.Writer) (*Runner, error) {
	folder, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("can't find the settings folder. Check your account's home and settings folders")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("can't find your home folder. Check your account's home folder")
	}
	r := &Runner{
		usedKeys: &usedKeys{}, codexOn: tool.CodexIsOn(), kimiOn: tool.KimiIsOn(), openCodeOn: tool.OpenCodeIsOn(),
		store: store{filepath.Join(folder, settingsFolder())}, home: home, apps: appFolders(home), in: in, out: out,
		every: 2 * time.Second, tries: 15, limit: 10 * time.Second, find: exec.LookPath, wake: make(chan struct{}, 1), begins: make(chan struct{}, 1), Timing: normal,
	}
	if r.real = tool.IsReal(); r.real { // no other program has a use for a key
		r.keys = keychain.New(ProgramName())
	}
	return r, nil
}

// Status says where this computer belongs.
func (r *Runner) Status() error {
	if err := r.store.cleanUp(); err != nil {
		return err
	}
	computer, err := r.store.load()
	if err != nil {
		return err
	}
	found := saved{}
	if computer != nil {
		found = *computer
	}
	r.tell("status", fields{"connected": computer != nil && !found.Unfinished, "unfinished": found.Unfinished,
		"server": found.Server, "computer": found.Computer, "workspace": found.Workspace})
	switch {
	case computer == nil:
		r.say("%s\n", Sentence(notConnected()))
	case computer.Unfinished:
		r.say("The server didn't answer the last yes. To find out how it ended, run: %s connect %s\n", ProgramName(), computer.Server)
	default:
		r.say("The saved connection says this computer belongs to the workspace %s on %s, as %s.\n", quoted(computer.Workspace), computer.Server, quoted(computer.Computer))
	}
	return nil
}

// Connect shows a code, waits until someone enters it, and asks whether that is right. After a
// yes, it stays online. It returns an error unless that worked. Ending ctx means Ctrl+C.
func (r *Runner) Connect(ctx context.Context, address string, insecure bool) error {
	address, risky, err := checkAddress(address, insecure)
	if err != nil {
		return err
	}
	// Two windows at the same time could replace or delete each other's key.
	unlock, err := r.store.lock()
	if err != nil {
		return err
	}
	defer unlock()
	var window *window
	if r.app == nil {
		window = openWindow(r.in, r.out)
	}
	before, err := r.store.load()
	if err != nil {
		return err
	}
	if before != nil {
		connected, err := r.settle(ctx, window, *before, address)
		if err != nil {
			return err
		}
		if connected != nil {
			return r.stay(ctx, *connected)
		}
	}
	if risky {
		r.warn("Warning: without https, others on the network can read this computer's secret key.\n")
	}

	key := newKey()
	server := r.serverAt(address, key)
	started, err := server.start(ctx, api.NewPairing{Name: computerName(), System: system(), Version: buildinfo.Version})
	if err != nil {
		return err
	}
	if before != nil {
		r.say("Here is a new code.\n")
	}
	r.say("\nOpen Workngn, choose Computers, then \"Connect a computer\", and enter:\n\n    %s        (works for %d minutes)\n\n",
		visible.Text(started.Code), (started.SecondsLeft+59)/60)
	r.tell("code", fields{"code": visible.Text(started.Code), "secondsLeft": started.SecondsLeft})
	person, err := r.wait(ctx, server, time.Duration(started.SecondsLeft)*time.Second)
	if err != nil {
		return err
	}
	email, check := showEmail(person.Email), "Say no if this isn't your email address."
	if person.Email == "" { // on somebody's own computer, a name can be enough
		email, check = "none", "Say no if this isn't you."
	}
	r.say("Someone entered the code and wants to connect this computer:\n\n    Email:      %s\n    Name:       %s\n    Workspace:  %s\n\n"+
		check+"\n", email, quoted(person.Name), quoted(person.WorkspaceName))
	var yes bool
	if r.app != nil {
		yes = r.askApp(ctx, "question", fields{
			"email": showEmail(person.Email), "name": visible.Text(person.Name), "workspace": visible.Text(person.WorkspaceName),
		})
	} else {
		yes = window.isYes(ctx, "Is that you?")
	}
	if !yes {
		r.say("\n")
		err := r.refuse(ctx, server)
		if window != nil && window.ended {
			return window.cancelled(err)
		}
		return err
	}
	// Saved before the yes. Otherwise a crash could leave a connected computer without its key.
	computer := saved{Server: address, Workspace: visible.Text(person.WorkspaceName), Key: key, Unfinished: true}
	if err := r.store.save(computer); err != nil {
		r.refuse(ctx, server)
		return fmt.Errorf("can't save the key: %w", err)
	}
	connected, err := r.finish(ctx, server, computer)
	if refusedWith(err, api.CodeEnded) || refusedWith(err, api.UnknownKey) {
		return ending{"codeExpired", "too late. Nothing was connected"}
	}
	if err != nil {
		return err
	}
	return r.stay(ctx, *connected)
}

// settle deals with what is already in the file. It returns the computer if it is connected now.
func (r *Runner) settle(ctx context.Context, window *window, before saved, address string) (connected *saved, err error) {
	if !before.Unfinished {
		return nil, ending{"alreadyConnected", fmt.Sprintf("the saved connection says this computer already belongs to the workspace %s on %s. To go online, run: %s run\nTo connect it to another workspace, first run: %s disconnect", quoted(before.Workspace), before.Server, ProgramName(), ProgramName())}
	}
	server := r.serverAt(before.Server, before.Key)
	if before.Server == address {
		r.say("Asking %s how the last try ended.\n", before.Server)
		connected, err := r.finish(ctx, server, before)
		if refusedWith(err, api.CodeEnded) || refusedWith(err, api.UnknownKey) {
			r.say("The last try didn't work. Asking for a new code.\n")
			return nil, nil
		}
		return connected, err
	}
	if r.app != nil {
		return nil, ending{reason: "unfinished"}
	}
	r.say("An earlier try isn't finished. This computer said yes to the workspace %s on %s, but got no answer.\n"+
		"If you forget it, that server may still list this computer. You can disconnect it there.\n", quoted(before.Workspace), before.Server)
	if !window.isYes(ctx, "Forget it, and connect to "+address+" instead?") {
		if window.ended {
			return nil, window.cancelled(ending{"refused", "nothing changed"})
		}
		return nil, fmt.Errorf("nothing changed. To finish the earlier try, run: %s connect %s", ProgramName(), before.Server)
	}
	r.refuse(ctx, server) // in case the yes never arrived
	return nil, r.store.remove()
}

// wait returns the person who entered the code. A short network problem doesn't matter.
func (r *Runner) wait(ctx context.Context, server server, left time.Duration) (*api.PairingPerson, error) {
	timeOver := time.After(left)
	for {
		person, err := server.person(ctx)
		if err == nil && person != nil {
			return person, nil
		}
		if refusedWith(err, api.CodeEnded) || refusedWith(err, api.UnknownKey) {
			return nil, errCodeOver
		}
		select {
		case <-ctx.Done():
			return nil, r.refuse(ctx, server)
		case <-timeOver:
			return nil, errCodeOver
		case <-time.After(r.every):
		}
	}
}

var (
	errCodeOver = ending{"codeExpired", "this code no longer works. Nothing was connected. Run connect again for a new one"}
	errRefused  = ending{"refused", "nothing was connected"}
)

// refuse tells the server no, also after Ctrl+C. If that fails, the code ends by itself.
func (r *Runner) refuse(ctx context.Context, server server) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	server.no(ctx)
	return errRefused
}

// finish sends the yes until the server answers. Sending it twice is safe. The file stays unless the
// server clearly refuses.
func (r *Runner) finish(ctx context.Context, server server, computer saved) (*saved, error) {
	for try := 1; ; try++ {
		connected, err := server.yes(ctx)
		if err == nil {
			computer.Computer, computer.Workspace, computer.Unfinished = visible.Text(connected.ComputerName), visible.Text(connected.WorkspaceName), false
			if err := r.store.save(computer); err != nil {
				return nil, fmt.Errorf("connected, but can't save that: %w", err)
			}
			r.say("\nConnected as %s.\n", quoted(computer.Computer))
			r.tell("connected", fields{"computer": computer.Computer, "workspace": computer.Workspace})
			return &computer, nil
		}
		if refusedWith(err, api.CodeEnded) || refusedWith(err, api.UnknownKey) {
			if removing := r.store.remove(); removing != nil {
				return nil, removing
			}
			return nil, err
		}
		if try == r.tries || ctx.Err() != nil {
			return nil, ending{"unfinished", "the server didn't answer, so we don't know whether this computer is connected. Run " + ProgramName() + " connect " + computer.Server + " again to find out"}
		}
		select {
		case <-ctx.Done():
		case <-time.After(r.every):
		}
	}
}

// say writes a sentence for a person. The app gets messages instead, see tell.
func (r *Runner) say(format string, args ...any) {
	if r.app == nil {
		fmt.Fprint(r.out, displayed(r.out, fmt.Sprintf(format, args...)))
	}
}

func computerName() string {
	host, _ := os.Hostname()
	name := []rune(strings.TrimSuffix(visible.Text(host), ".local"))
	if len(name) == 0 {
		return "computer"
	}
	return string(name[:min(len(name), 80)])
}

func system() string {
	name := map[string]string{"darwin": "macOS", "linux": "Linux", "windows": "Windows"}[runtime.GOOS]
	if name == "" {
		name = runtime.GOOS
	}
	return name + " (" + runtime.GOARCH + ")"
}

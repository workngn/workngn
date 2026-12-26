package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"workbench/internal/prices"
	"workbench/internal/runner/area"
	"workbench/internal/runner/relay"
	"workbench/internal/runner/srt"
	"workbench/internal/runner/tool"
)

// Beside a Workngn on this same computer, Claude Code works in an area of ours, like OpenCode. Its own sandbox holds
// only its commands, and not its other tools. macOS also refuses a sandbox inside of another one. So its own is off
// there, and ours is around the whole program. Its own rules still count, as a second layer.
//
// Its key stays outside. It reaches Anthropic only through our relay, which counts the cost too.

const anthropic = "https://api.anthropic.com"

// nobody answers there, so a program for tests can't reach Anthropic, not even by mistake.
const nobody = "http://127.0.0.1:1"

// MorePrograms is what people read if something for our area is missing.
const MorePrograms = "Beside a Workngn on this same computer, Claude Code also needs Node and the program Sandbox Runtime, version " + srt.Version + "."

func (t Tool) address() string {
	switch {
	case t.Address != "":
		return t.Address
	case tool.IsReal():
		return anthropic
	}
	return nobody
}

// lookBeside says if a Claude Code that works can also start beside a Workngn on this computer, if there is one.
func (t Tool) lookBeside(ctx context.Context, version string) tool.Found {
	home, err := t.person()
	if err != nil {
		return tool.Found{State: tool.Unclear}
	}
	local, err := t.beside(home)
	if err != nil {
		return tool.Found{State: tool.Unclear}
	}
	if local != nil && t.NotBeside {
		return tool.Found{State: tool.OnlyFound}
	}
	if local != nil {
		if slices.ContainsFunc(t.theirSettings(home), something) {
			return tool.Found{State: tool.OnlyFound}
		}
		if _, err := t.programs(ctx); errors.Is(err, errNoSandbox) {
			return tool.Found{State: tool.NeedsPackages}
		} else if err != nil {
			return tool.Found{State: tool.Unclear}
		}
	}
	return tool.Found{State: tool.Ready, Version: version}
}

// folders are ours. all has one folder for each session, and one is that of this session. Both are empty if there is
// no area of ours around the run.
type folders struct{ all, one string }

func (f folders) inOurArea() bool { return f.one != "" }

// fixed can be read in the area and never changed. memory has what Claude Code writes for itself, above all what was
// said, so it's open. Nothing outside of the area ever reads what is in there.
func (f folders) fixed() string  { return filepath.Join(f.one, "settings") }
func (f folders) memory() string { return filepath.Join(f.one, "memory") }

// beside finds the Workngn on this computer. Nil means that there is none, or that we have no folder for the area.
func (t Tool) beside(home string) (*area.Local, error) {
	if t.Home == "" {
		return nil, nil
	}
	return area.Find(home)
}

func (t Tool) person() (home string, err error) {
	if home = t.home; home == "" {
		if home, err = os.UserHomeDir(); err != nil {
			return "", err
		}
	}
	return filepath.EvalSymlinks(home)
}

// theirSettings are the places of settings that come before ours, whatever we say. home is the person's.
func (t Tool) theirSettings(home string) []string {
	if t.managed != nil {
		return t.managed
	}
	const own, all = "/Library/Application Support/ClaudeCode/", "/Library/Managed Preferences"
	places := []string{own + "managed-settings.json", own + "managed-settings.d", own + "managed-mcp.json",
		all + "/com.anthropic.claudecode.plist", filepath.Join(all, filepath.Base(home), "com.anthropic.claudecode.plist")}
	if me, err := user.Current(); err == nil { // the home folder can have another name
		places = append(places, filepath.Join(all, me.Username, "com.anthropic.claudecode.plist"))
	}
	return places
}

// something says if there is a file, or a folder that isn't empty. If we can't look, there may be.
func something(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	if !info.IsDir() {
		return true
	}
	inside, err := os.ReadDir(path)
	return err != nil || len(inside) > 0
}

var (
	errNoSandbox = errors.New("beside a Workngn on this same computer, Claude Code needs the program Sandbox Runtime, version " + srt.Version)
	errNoKey     = errors.New("beside a Workngn on this same computer, Claude Code needs an API key")
)

// programs are what the area needs. No agent may be able to change them.
type needs struct{ node, sandbox, library string }

func (t Tool) programs(ctx context.Context) (p needs, err error) {
	if t.Find == nil {
		return p, errNoSandbox
	}
	finder := srt.Finder{Helper: t.Helper, Find: t.Find, Environment: func(get func(string) string, empty string) []string {
		return []string{"HOME=" + empty, "TMPDIR=" + empty, "PATH=" + get("PATH")}
	}}
	if p.sandbox, err = finder.Program(ctx); errors.Is(err, srt.ErrMissing) {
		return p, errNoSandbox
	} else if err != nil {
		return p, err
	}
	if p.node, err = t.Find("node"); err != nil {
		return p, errNoSandbox // it needs Node itself
	}
	if p.library = t.library; p.library == "" {
		p.library = srt.LibraryOf(p.sandbox)
	}
	return p, nil
}

// startBeside starts the job in our area. home is the person's.
func (t Tool) startBeside(home string, local area.Local, asked tool.Job) (_ tool.Run, err error) {
	if err := tool.OnlyPretend(asked.Program); err != nil {
		return nil, err
	}
	if asked.APIKey == nil || asked.APIKey() == "" {
		return nil, errNoKey
	}
	if !sessionID.MatchString(asked.Session) {
		return nil, errors.New("the session's ID can't be the name of a folder")
	}
	if slices.ContainsFunc(t.theirSettings(home), something) {
		return nil, errors.New("this computer has settings of a company for Claude Code, and they would count more than ours")
	}
	if _, known := prices.Listed(prices.Anthropic, asked.Model, time.Now()); !known && strings.HasPrefix(asked.Model, "claude-") {
		return nil, errors.New("nobody knows what the model " + tool.Short(asked.Model) + " costs, so its limit would be empty. Choose another one for the agent")
	}
	service, err := relay.ForClaude(t.address()+"/v1", asked.Model)
	if err != nil {
		return nil, err
	}
	service.Tell = t.Tell
	need, err := t.programs(context.Background())
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(t.Home, 0o700); err != nil {
		return nil, err
	}
	job := work{Job: asked, folders: folders{all: tool.Spelled(t.Home)}}
	if job.one = filepath.Join(job.all, job.Session); job.OnlyReads { // nobody goes on with it, and this one goes away with the job
		job.one = filepath.Join(tool.Spelled(job.Temp), "claude")
	}
	if err := job.check(home); err != nil {
		return nil, err
	}
	if err := job.checkArea(home, need); err != nil {
		return nil, err
	}
	job.Job, home = job.Spelled(), tool.Spelled(home)
	forgetOld(job.all, time.Now())

	listener, err := net.Listen("tcp", net.JoinHostPort(relay.Host(), "0"))
	if err != nil {
		return nil, err
	}
	between := relay.Start(listener, service, asked.APIKey, job.Budget)
	defer func() {
		if err != nil {
			between.Close(0)
		}
	}()
	job.Secrets = append(slices.Clip(job.Secrets), between.Word)
	// Anew before each run, so nothing that an earlier one may have left there counts.
	if err := errors.Join(os.RemoveAll(job.fixed()), os.MkdirAll(job.fixed(), 0o700), os.MkdirAll(job.memory(), 0o700)); err != nil {
		return nil, err
	}
	arguments, err := job.write(home)
	if err != nil {
		return nil, err
	}
	if arguments, err = job.around(home, local, need.library, between.Place(), arguments); err != nil {
		return nil, err
	}
	started := job.Job
	started.Program = need.node
	return tool.Launch(t, started, area.Ours, home, arguments, job.environmentBeside(os.Getenv, between), language{job: job, relay: between})
}

// around returns the arguments for Node that start Claude Code with these arguments in the area.
func (job work) around(home string, local area.Local, library, relay string, arguments []string) ([]string, error) {
	text, err := json.MarshalIndent(job.area(home, relay), "", "\t")
	if err != nil {
		return nil, err
	}
	settings := filepath.Join(job.Folder, "sandbox.json")
	if err := os.WriteFile(settings, text, 0o600); err != nil {
		return nil, err
	}
	arguments, err = srt.Beside(local, library, settings, job.Folder, append([]string{job.Program}, arguments...)...)
	if errors.Is(err, srt.ErrMissing) {
		err = errNoSandbox
	}
	return arguments, err
}

// checkArea refuses what would open the area. An agent could change a program that protects us the next time, also only
// the link to it.
func (job work) checkArea(home string, need needs) error {
	if err := errors.Join(tool.Plain(job.all), tool.Plain(tool.Spelled(job.Program))); err != nil {
		return err
	}
	for _, open := range slices.Concat([]string{job.Copy, job.Temp}, job.Reads()) {
		if tool.Inside(job.all, open) || tool.Inside(open, job.all) {
			return errors.New("the agent could open the folder with Claude Code's settings")
		}
	}
	programs := []string{job.Program, need.node, need.sandbox, need.library}
	if job.Workspace != nil {
		programs = append(programs, job.Workspace.Command[0])
	}
	for _, program := range programs {
		for _, way := range []string{program, tool.Spelled(program)} {
			if tool.Inside(way, job.Copy) || tool.Inside(way, job.Temp) {
				return errors.New("Claude Code or Sandbox Runtime lies in a folder that agents can change")
			}
		}
	}
	for _, shut := range job.closed(home) {
		if tool.Inside(tool.Spelled(job.Program), shut) {
			return errors.New("Claude Code lies in a folder that must stay closed")
		}
	}
	return nil
}

// others are the folders of other people and other disks. Without an area of ours, Claude Code closes them itself.
var others = []string{"/Users", "/Volumes"}

// area are the settings of Sandbox Runtime around Claude Code and everything that it starts.
func (job work) area(home, relay string) map[string]any {
	git := srt.Git(job.Copy)
	open := srt.Open{
		Write: []string{job.Copy, job.Temp, job.memory()},
		Read:  slices.Concat([]string{job.fixed()}, job.Reads(), tool.BothWays([]string{job.Program})),
		Shut:  slices.Concat(job.closed(home), []string{git}, others),
		Fixed: slices.Concat(job.Reads(), []string{job.fixed(), git}), Websites: job.Websites, Relay: relay,
	}
	if job.OnlyReads {
		open.Write, open.Read = open.Write[1:], append(open.Read, job.Copy)
	}
	if ours := job.Workspace; ours != nil { // Claude Code starts it, so it's in the area too
		open.Read = append(open.Read, tool.BothWays(ours.Command[:1])...)
		if ours.Socket != "" {
			open.Sockets = []string{ours.Socket}
		}
	}
	return srt.Settings(home, open)
}

// environmentBeside is everything that Claude Code gets in our area. It gets a word instead of the key, and that only
// opens the relay. What the relay refuses is switched off here.
func (job work) environmentBeside(get func(string) string, between *relay.Relay) []string {
	env := environment(func(name string) string {
		if name == "CLAUDE_CONFIG_DIR" {
			return job.memory()
		}
		return get(name)
	}, job.Temp, job.Temp)
	return append(env, "GIT_CEILING_DIRECTORIES="+filepath.Dir(job.Copy),
		"ANTHROPIC_BASE_URL=http://"+between.Place(), "ANTHROPIC_API_KEY="+between.Word,
		"ENABLE_TOOL_SEARCH=false", "CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS=1", "CLAUDE_CODE_DISABLE_FAST_MODE=1",
		"CLAUDE_CODE_DISABLE_NONSTREAMING_FALLBACK=1", "CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1",
		"CLAUDE_CODE_MAX_OUTPUT_TOKENS="+strconv.Itoa(relay.LongestMessage),
		// The relay takes no longer conversations.
		"CLAUDE_CODE_DISABLE_1M_CONTEXT=1", "CLAUDE_CODE_AUTO_COMPACT_WINDOW=150000",
		"MCP_CONNECTION_NONBLOCKING=0", // our own tools must be there before its first message, see tool.Server.Shut
	)
}

// Claude Code deletes its sessions after 30 days, but only when it starts with the same folder. So we do it for the
// others.
const longestMemory = 30 * 24 * time.Hour

func forgetOld(all string, now time.Time) {
	sessions, _ := os.ReadDir(all)
	for _, one := range sessions {
		// This folder is new before each run, and no agent can touch it.
		info, err := os.Lstat(filepath.Join(all, one.Name(), "settings"))
		if err == nil && sessionID.MatchString(one.Name()) && now.Sub(info.ModTime()) > longestMemory {
			os.RemoveAll(filepath.Join(all, one.Name()))
		}
	}
}

// How long a request may still take after Claude Code's last word, so that we know its cost.
const lastRequest = 5 * time.Second

// follow ends the run when the relay says so. What it returns closes the relay, and says what the run has cost: the
// relay knows it better than Claude Code, because it has seen every request.
func (l language) follow(to *tool.Working) (settle func(seen *tool.Seen, good bool)) {
	over, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		select {
		case <-l.relay.Full:
			to.TooMuch()
		case <-l.relay.Broken:
			to.Wrong() // without the AI service, it could only try again until its time is over
		case <-over:
		}
	}()
	return func(seen *tool.Seen, good bool) {
		close(over)
		<-ended
		wait := time.Duration(0)
		if seen.Ended {
			wait = lastRequest
		}
		if l.relay.IsBroken() && seen.Wrong == "" && !good {
			seen.Ended, seen.Why, seen.Own = true, tool.WithError, "The runner's connection between Claude Code and the AI service broke."
		}
		l.relay.Close(wait)
		if problem := l.relay.Problem(); problem != "" && seen.Ended && seen.Wrong == "" && !good && seen.Why != tool.CostLimit {
			seen.Why, seen.Own = tool.WithError, problem // Claude Code would only name a number, or say that it isn't signed in
		}
		cost, known, answered := l.relay.Sum()
		seen.Tokens, seen.Used = l.relay.Tokens(), nil
		seen.Cost, seen.Spent, seen.How, seen.Worked = cost, cost, tool.Unknown, seen.Worked || answered
		if known {
			seen.How = tool.Estimated
		}
		if l.job.GoesOn {
			if seen.Spent += l.job.Spent; l.job.Spent < 0 {
				seen.Spent = -1
			}
		}
	}
}

// remembersBeside says if there is a session from our area.
func (t Tool) remembersBeside(session string) bool {
	if !sessionID.MatchString(session) {
		return false
	}
	return hasSession(filepath.Join(t.Home, session, "memory"), session)
}

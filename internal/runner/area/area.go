// Package area keeps the programs that the runner starts away from a Workngn that runs on this same
// computer: its database, files, backups and key, and the port of its page. Only a Mac can have one so far.
// As long as there is none, nothing changes.
//
// Every program names its area, or it doesn't start, see process.Command. So nobody can forget it.
package area

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"workbench/internal/runner/keyplaces"
)

// Kind says what closes a program off.
type Kind int

const (
	// Ours means that the caller has put the program into an area of ours that opens only what is named,
	// and that the probe has tried it, see Local.Probe.
	Ours Kind = iota + 1
	// Light opens everything except what belongs to Workngn itself. Around puts it on.
	Light
	// Its means that the program closes itself off. We can't check that, so it doesn't start beside a
	// Workngn on this computer.
	Its
	// None means that the program has all rights of the person. It doesn't start there either.
	None
)

var (
	// ErrOpen means that a program could reach the Workngn on this computer.
	ErrOpen = errors.New("this computer has a Workngn of its own, and nothing would keep this program away from its messages. So it can't run here yet")
	// ErrProbe means that the area didn't hold when we tried it.
	ErrProbe = errors.New("this computer has a Workngn of its own, and the protection around it didn't work when we tried it. So nothing was started")
)

// Local is the Workngn on this computer.
type Local struct {
	Folder string
	Port   int // of its page
}

// Find returns the Workngn on this computer, or nil if there is none. It's there as soon as its folder is,
// also while it doesn't run. Its port is in the file "port", which is there before it starts for the first time.
func Find(home string) (*Local, error) {
	if runtime.GOOS != "darwin" {
		return nil, nil
	}
	folder := keyplaces.Local(home)
	if _, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("look for a Workngn on this computer: %w", err)
	}
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil, fmt.Errorf("look for a Workngn on this computer: %w", err)
	}
	text, err := os.ReadFile(filepath.Join(real, "port"))
	if err != nil {
		return nil, fmt.Errorf("the Workngn on this computer doesn't say its port: %w", err)
	}
	port, err := strconv.ParseUint(strings.TrimSpace(string(text)), 10, 16)
	if err != nil || port == 0 {
		return nil, errors.New("the Workngn on this computer doesn't say its port")
	}
	return &Local{Folder: real, Port: int(port)}, nil
}

// Around returns what to start instead of this program, so that it's in its area. It returns an error if
// the program may not start at all.
func (k Kind) Around(home, path string, args []string) (string, []string, error) {
	if k < Ours || k > None {
		return "", nil, errors.New("area: a program must say what closes it off")
	}
	local, err := Find(home)
	if err != nil || local == nil || k == Ours {
		return path, args, err
	}
	if k != Light {
		return "", nil, ErrOpen
	}
	rules, err := local.light(home)
	if err != nil {
		return "", nil, err
	}
	around := []string{"-p", rules}
	if err := local.try(append([]string{sandbox}, around...)); err != nil {
		return "", nil, err
	}
	return sandbox, slices.Concat(around, []string{path}, args), nil
}

const sandbox = "/usr/bin/sandbox-exec" // part of macOS

// light are the rules of the light area, in the language of macOS's own sandbox. Of two rules with a filter, the later one counts.
func (l Local) light(home string) (string, error) {
	home, err := filepath.EvalSymlinks(home)
	if err != nil {
		return "", err
	}
	var shut, above []string
	for _, place := range append(keyplaces.OurOwn(home), l.Folder) {
		ways := []string{place}
		if real, err := filepath.EvalSymlinks(place); err == nil && real != place {
			ways = append(ways, real)
		}
		for _, way := range ways {
			shut = append(shut, way)
			// Whoever can move a folder above ours finds everything under a name that no rule knows.
			for up := filepath.Dir(way); up != "/" && up != "."; up = filepath.Dir(up) {
				if !slices.Contains(above, up) {
					above = append(above, up)
				}
			}
		}
	}
	rules := []string{"(version 1)", "(allow default)",
		// Other programs would do it for them, outside of the area.
		"(deny appleevent-send job-creation lsopen mach-priv-task-port)",
		"(deny signal)", "(allow signal (target same-sandbox))"}
	for _, folder := range above {
		if err := plain(folder); err != nil {
			return "", err
		}
		rules = append(rules, fmt.Sprintf(`(deny file-write* (literal "%s"))`, folder))
	}
	for _, place := range shut {
		if err := plain(place); err != nil {
			return "", err
		}
		rules = append(rules, fmt.Sprintf(`(deny file-read* file-write* (subpath "%s"))`, place),
			fmt.Sprintf(`(deny network-outbound (remote unix-socket (subpath "%s")))`, place))
	}
	return strings.Join(append(rules, l.PortRules()), "\n"), nil
}

// PortRules refuse to reach the page and to take its port, in the language of macOS's own sandbox.
func (l Local) PortRules() string {
	return fmt.Sprintf("(deny network-outbound (remote ip \"localhost:%d\"))\n(deny network-bind (local ip \"*:%d\"))", l.Port, l.Port)
}

func plain(path string) error {
	if strings.ContainsAny(path, "\"\\") || strings.ContainsFunc(path, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return errors.New("the path of a folder has a character that can't be in a rule")
	}
	return nil
}

// Closed is what the probe prints if everything was refused.
const Closed = "closed"

// The words matter: a page that doesn't run at the moment refuses too, and that proves nothing.
const probe = `refused() { case "$1" in *"Operation not permitted"*) ;; *) exit 3 ;; esac; }
LC_ALL=C; export LC_ALL
said=$(/bin/ls "$1" 2>&1) && exit 3
refused "$said"
said=$(/usr/bin/nc -vz -w 2 127.0.0.1 "$2" 2>&1) && exit 3
refused "$said"
echo ` + Closed

// Probe is a program that tries to look into the folder and to reach the page. In an area that holds, it
// prints Closed. Start it in the same area as the real program, right before it.
func (l Local) Probe() []string {
	return []string{"/bin/sh", "-c", probe, "probe", l.Folder, strconv.Itoa(l.Port)}
}

// try starts the probe behind these words.
func (l Local) try(around []string) error {
	if _, err := os.ReadDir(l.Folder); err != nil { // if we can't either, the probe proves nothing
		return fmt.Errorf("%w (%w)", ErrProbe, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	all := slices.Concat(around, l.Probe())
	program := exec.CommandContext(ctx, all[0], all[1:]...)
	program.Env, program.Dir, program.WaitDelay = []string{}, "/", time.Second
	out, err := program.Output()
	if err != nil || string(bytes.TrimSpace(out)) != Closed {
		return ErrProbe
	}
	return nil
}

// Package area keeps the programs that the runner starts away from every Workngn that runs on this same
// computer: its database, files, backups and key, and the port of its page. There can be several, one for each app. Only a Mac can have one so far.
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
	"regexp"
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
	// Nothing of ours uses it, only tests.
	None
)

var (
	// ErrOpen means that a program could reach the Workngn on this computer.
	ErrOpen = errors.New("this computer has a Workngn of its own, and nothing would keep this program away from its messages. So it can't run here yet")
	// ErrProbe means that the area didn't hold when we tried it.
	ErrProbe = errors.New("this computer has a Workngn of its own, and the protection around it didn't work when we tried it. So nothing was started")
)

// Local is what to close: the folders of the Workngn on this computer, and the ports of their pages.
type Local struct {
	Folders []string // only those that are there
	Ports   []int    // always all of them, because another one can start later
}

// Find returns what to close, or nil if there is no Workngn on this computer. One is there as soon as its folder
// is, also while it doesn't run. The file "port" is there before it starts for the first time.
func Find(home string) (*Local, error) {
	if runtime.GOOS != "darwin" {
		return nil, nil
	}
	var local Local
	for _, place := range keyplaces.Locals(home) {
		local.Ports = append(local.Ports, place.Port)
	}
	for _, place := range keyplaces.Locals(home) {
		if _, err := os.Lstat(place.Folder); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("look for a Workngn on this computer: %w", err)
		}
		folder, port, err := look(place.Folder)
		if err != nil {
			return nil, err
		}
		local.Folders = append(local.Folders, folder)
		if !slices.Contains(local.Ports, port) { // somebody has changed the file
			local.Ports = append(local.Ports, port)
		}
	}
	if len(local.Folders) == 0 {
		return nil, nil
	}
	return &local, nil
}

func look(folder string) (real string, port int, err error) {
	real, err = filepath.EvalSymlinks(folder)
	if err != nil {
		return "", 0, fmt.Errorf("look for a Workngn on this computer: %w", err)
	}
	text, err := os.ReadFile(filepath.Join(real, "port"))
	if err != nil {
		return "", 0, fmt.Errorf("the Workngn on this computer doesn't say its port: %w", err)
	}
	number, err := strconv.ParseUint(strings.TrimSpace(string(text)), 10, 16)
	if err != nil || number == 0 {
		return "", 0, errors.New("the Workngn on this computer doesn't say its port")
	}
	return real, int(number), nil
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
	running, err := os.Executable()
	if err != nil {
		return "", nil, err
	}
	rules, err := local.light(home, running)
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
// running is the program that starts it, the runner.
func (l Local) light(home, running string) (string, error) {
	home, err := filepath.EvalSymlinks(home)
	if err != nil {
		return "", err
	}
	later, err := startsLater(home)
	if err != nil {
		return "", err
	}
	own := append(keyplaces.OurOwn(home), l.Folders...)
	makeAbove(home, slices.Concat(own, later))
	later = append(later, ourPrograms([]string{"/Applications", filepath.Join(home, "Applications")}, running)...)
	var shut, unchanged, above []string
	closed := func(way string) {
		// Whoever can move a folder above it finds everything under a name that no rule knows.
		for up := filepath.Dir(way); up != "/" && up != "."; up = filepath.Dir(up) {
			if !slices.Contains(above, up) {
				above = append(above, up)
			}
		}
	}
	for _, place := range slices.Concat(own, later) {
		ways, links := waysTo(place)
		for _, way := range ways {
			closed(way)
		}
		for _, link := range links {
			closed(link)
			if !slices.Contains(above, link) {
				above = append(above, link)
			}
		}
		if slices.Contains(own, place) {
			shut = append(shut, ways...)
		} else {
			unchanged = append(unchanged, ways...)
		}
	}
	rules := []string{"(version 1)", "(allow default)",
		// Other programs would do it for them, outside of the area.
		"(deny appleevent-send job-creation lsopen mach-priv-task-port)",
		"(deny signal)", "(allow signal (target same-sandbox))"}
	// Whoever lays a disk or a disk image over a folder replaces what is in it, and writes no file there. That is "file-mount".
	for _, folder := range above {
		if err := plain(folder); err != nil {
			return "", err
		}
		rules = append(rules, fmt.Sprintf(`(deny file-write* file-mount (literal "%s"))`, folder))
	}
	for _, place := range shut {
		if err := plain(place); err != nil {
			return "", err
		}
		rules = append(rules, fmt.Sprintf(`(deny file-read* file-write* file-mount (subpath "%s"))`, place),
			fmt.Sprintf(`(deny network-outbound (remote unix-socket (subpath "%s")))`, place))
	}
	for _, place := range unchanged {
		if err := plain(place); err != nil {
			return "", err
		}
		rules = append(rules, fmt.Sprintf(`(deny file-write* file-mount (subpath "%s"))`, place))
	}
	for _, place := range containers {
		where := filepath.Join(home, filepath.FromSlash(place))
		if err := plain(where); err != nil {
			return "", err
		}
		rules = append(rules, fmt.Sprintf(`(deny network-outbound (remote unix-socket (subpath "%s")))`, where))
		if place != dockerSettings { // the others keep the key for their virtual machine there
			rules = append(rules, fmt.Sprintf(`(deny file-read* (subpath "%s"))`, where))
		}
	}
	rules = append(rules, containerRules)
	return strings.Join(append(rules, l.PortRules()), "\n"), nil
}

// ourPrograms returns the desktop apps in these folders, and what runs now: its whole app, wherever that lies, or only
// the file if it's in none, because its folder can be one for all programs. They read what the light area closes.
func ourPrograms(folders []string, running string) (all []string) {
	for _, folder := range folders {
		entries, _ := os.ReadDir(folder) // often there is none at home
		for _, entry := range entries {
			if name := entry.Name(); strings.HasPrefix(name, "Workngn") && strings.HasSuffix(name, ".app") {
				all = append(all, filepath.Join(folder, name))
			}
		}
	}
	ways, _ := waysTo(running)
	for _, way := range ways {
		whole := way
		for up := way; up != "/" && up != "."; up = filepath.Dir(up) {
			if strings.HasSuffix(up, ".app") {
				whole = up
			}
		}
		all = append(all, whole)
	}
	return all
}

// waysTo returns the place, and where it leads if it's a link, step by step. Whoever keeps the settings of their
// shell in another folder has such links. The links to folders on the way there are in a list of their own.
func waysTo(place string) (ways, links []string) {
	names := func(path string) []string {
		return strings.FieldsFunc(path, func(r rune) bool { return r == '/' })
	}
	add := func(all *[]string, way string) {
		if !slices.Contains(*all, way) {
			*all = append(*all, way)
		}
	}
	add(&ways, place)
	at, rest := "/", names(place)
	for followed := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		if name == "." {
			continue
		}
		next := filepath.Join(at, name) // with "..", the folder above the real one
		to, err := os.Readlink(next)
		if err != nil {
			at = next
			continue
		}
		if len(rest) == 0 {
			add(&ways, next)
		} else {
			add(&links, next)
		}
		if followed++; followed > 40 { // a circle of links never ends, and macOS doesn't follow so many
			return ways, links
		}
		if filepath.IsAbs(to) {
			at = "/"
		}
		rest = append(names(to), rest...)
	}
	add(&ways, at)
	return ways, links
}

// makeAbove makes the missing folders above these places, such as .config. The rules close them by name, so nobody in
// the light area could make them. If it can't, they only stay closed.
func makeAbove(home string, places []string) {
	for _, place := range places {
		if folder := filepath.Dir(place); strings.HasPrefix(folder, home+"/") {
			_ = os.MkdirAll(folder, 0o700)
		}
	}
}

// mostLater is how many files and folders we look at to find links. Somebody's shell has a few thousand at most.
const mostLater = 50_000

// startsLater returns the places of runLater, and every link inside of them, also behind other links.
func startsLater(home string) (all []string, err error) {
	for _, place := range runLater {
		all = append(all, filepath.Join(home, filepath.FromSlash(place)))
	}
	seen, looked := map[string]bool{}, 0
	for i := 0; i < len(all); i++ { // it grows meanwhile
		real, err := filepath.EvalSymlinks(all[i])
		if err != nil || seen[real] {
			continue // it isn't there yet, or we were there
		}
		seen[real] = true
		if err := filepath.WalkDir(real, func(path string, entry fs.DirEntry, err error) error {
			if looked++; looked > mostLater {
				return errors.New("the folders that your terminal or your sign-in starts from have too many files to protect them. Look for a link in them that leads to a large folder")
			}
			if err == nil && entry.Type()&fs.ModeSymlink != 0 {
				all = append(all, path)
			}
			return nil // what we can't read, nobody in the area can read either
		}); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// What is in here starts by itself, at the next sign-in or in the next terminal, and then outside of the area. So
// nobody in the light area may write there. Reading stays open. macOS itself keeps crontab and at out of every area.
var runLater = []string{
	"Library/LaunchAgents", ".zshenv", ".zprofile", ".zshrc", ".zlogin", ".zlogout",
	".zshenv.zwc", ".zprofile.zwc", ".zshrc.zwc", ".zlogin.zwc", ".zlogout.zwc",
	".bash_profile", ".bash_login", ".bashrc", ".profile", ".config/fish", ".local/share/fish/vendor_conf.d", ".config/zsh",
	".ssh/authorized_keys", ".ssh/rc",
}

const runLaterNames = `(LaunchAgents|\.zshenv|\.zprofile|\.zshrc|\.zlogin|\.zlogout|\.bash_profile|\.bash_login|\.bashrc|\.profile|\.config/fish|\.config/zsh|vendor_conf\.d|authorized_keys|\.ssh/rc)\b`

// Some programs name the file before the reason, and some after it.
var writesRunLater = regexp.MustCompile(`(?i)` + runLaterNames + `[^\n]*(not permitted|permission denied)|(not permitted|permission denied)[^\n]*` + runLaterNames)

// Programs for containers work outside of the area. Whoever may ask one of them for a container can put any
// folder into it, also the one of the Workngn on this computer. So beside it, nobody in the light area reaches one.
const dockerSettings = ".docker"

var containers = []string{
	dockerSettings, "Library/Containers/com.docker.docker", "Library/Group Containers/group.com.docker",
	".orbstack", ".colima", ".config/colima", ".lima", ".rd", "Library/Application Support/rancher-desktop",
	".local/share/containers", ".config/containers",
}

// Some have their sockets elsewhere, such as in /var/run or in a temporary folder. Docker can also listen on a
// port, and Apple's own program is a service of the system.
const containerRules = `(deny network-outbound (remote unix-socket (regex #"/[^/]*(docker|podman|containerd|buildkit)[^/]*\.sock$")))
(deny network-outbound (remote ip "localhost:2375") (remote ip "localhost:2376"))
(deny mach-lookup (global-name-prefix "com.apple.container."))`

var asksForContainers = regexp.MustCompile(`(?i)docker daemon|docker API|docker\.sock|podman[^\n]*(connect|socket|machine)|colima|orbstack|containerd`)

// Why explains the errors of a program that the light area caused, or returns "" if it looks like something else.
func Why(home string, errors []byte) string {
	if local, err := Find(home); local == nil && err == nil {
		return ""
	}
	switch {
	case bytes.Contains(errors, []byte("sandbox_apply: Operation not permitted")): // as with swift build
		return "A program tried to start a sandbox of its own. That can't work beside a Workngn on this same computer, because it already runs in one. Switch the program's own off, for example with: swift build --disable-sandbox"
	case writesRunLater.Match(errors):
		return "A program tried to change a file that starts by itself later, such as .zshrc or one in LaunchAgents. That can't work beside a Workngn on this same computer, because it would then run without any protection. If you want this change, make it yourself in a terminal"
	case asksForContainers.Match(errors):
		return "Docker and other programs for containers can't be used beside a Workngn on this same computer, because a container could open its messages. If you need them, run Workngn on a server of your own, on another computer"
	}
	return ""
}

// PortRules refuse to reach the pages and to take their ports, in the language of macOS's own sandbox.
func (l Local) PortRules() string {
	var rules []string
	for _, port := range l.Ports {
		rules = append(rules, fmt.Sprintf("(deny network-outbound (remote ip \"localhost:%d\"))\n(deny network-bind (local ip \"*:%d\"))", port, port))
	}
	return strings.Join(rules, "\n")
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
ports=
for one; do
	if [ "$one" = ports ]; then ports=1; continue; fi
	if [ "$ports" ]; then said=$(/usr/bin/nc -vz -w 2 127.0.0.1 "$one" 2>&1) && exit 3
	else said=$(/bin/ls "$one" 2>&1) && exit 3; fi
	refused "$said"
done
[ "$ports" ] || exit 3
echo ` + Closed

// Probe is a program that tries to look into the folders and to reach the pages. In an area that holds, it
// prints Closed. Start it in the same area as the real program, right before it.
func (l Local) Probe() []string {
	words := append([]string{"/bin/sh", "-c", probe, "probe"}, l.Folders...)
	words = append(words, "ports")
	for _, port := range l.Ports {
		words = append(words, strconv.Itoa(port))
	}
	return words
}

// try starts the probe behind these words.
func (l Local) try(around []string) error {
	for _, folder := range l.Folders {
		if _, err := os.ReadDir(folder); err != nil { // if we can't either, the probe proves nothing
			return fmt.Errorf("%w (%w)", ErrProbe, err)
		}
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

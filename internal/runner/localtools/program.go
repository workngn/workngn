// Package localtools knows the programs that a computer's owner lets their agents use as tools, and talks to
// them. Such a program runs outside every sandbox, with all rights of the person, except that a Workngn on this computer stays closed to it. So only a yes in this
// computer's terminal adds one, and it counts only for the files that were there then.
package localtools

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"workbench/internal/mcp"
	"workbench/internal/runner/tool"
	"workbench/internal/visible"
)

// Program is one that the person said yes to.
type Program struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"` // what people and agents call it
	Path   string            `json:"path"`
	Args   []string          `json:"args"`
	Files  []File            `json:"files"`  // the program first, and then the scripts among the arguments
	Levels map[string]Choice `json:"levels"` // by the action's name. What isn't here needs approval
}

// File is one whose content the yes was for.
type File struct {
	Path string `json:"path"` // without links
	Sum  string `json:"sum"`
}

// Choice is what the person chose for an action, as it was then.
type Choice struct {
	Level mcp.Level `json:"level"`
	Print string    `json:"print"`
}

// ErrNeedsKey is for programs that can't work yet.
var ErrNeedsKey = errors.New("this version of the runner can't keep a key for a program yet, so programs that need a key or a password don't work. Nothing was added")

// starters fetch code from the internet, or start whatever their arguments say. A yes would be worth nothing.
var starters = map[string]bool{}

func init() {
	for name := range strings.FieldsSeq(`npx npx-cli.js npm npm-cli.js pnpm pnpm.cjs pnpx yarn yarn.js yarnpkg bunx corepack uv uvx pip pip3 pipx
		docker podman nerdctl go cargo nix nix-shell nix-run brew mise asdf volta curl wget ssh
		sh bash zsh dash ksh fish csh tcsh env sudo doas xargs nohup nice time open osascript`) {
		starters[name] = true
	}
}

var (
	remoteCode = regexp.MustCompile(`(?i)^(npm|jsr|https?|git|git\+[a-z]+):`)
	keyName    = regexp.MustCompile(`(?i)^(-{1,2}[a-z0-9_-]*(key|token|secret|password|passwd|credential)s?|[a-z0-9_]*(key|token|secret|password|passwd|credential)s?=.*|-{1,2}[a-z0-9_-]*(key|token|secret|password|passwd|credential)s?=.*)$`)
	runs       = regexp.MustCompile(`^(node|nodejs|deno|bun|python[0-9.]*|ruby|perl|php)$`) // programs that run a script
)

const mostArgs = 30

// code are the endings of files that a program runs. Other files among the arguments can be its data, such as a
// list of notes. The program itself changes those, so the yes doesn't hang on them. People are told which they are.
var code = map[string]bool{}

func init() {
	for ending := range strings.FieldsSeq(".js .mjs .cjs .ts .mts .cts .jsx .tsx .py .pyz .rb .pl .php .lua .sh .jar .wasm .so .dylib .node") {
		code[ending] = true
	}
}

// Look finds the program behind what the person typed, and all files that the yes will be for.
func Look(name, program string, args []string) (Program, error) {
	return find(name, program, args, func(arg string) bool { return strings.ContainsAny(arg, "/.") })
}

// find turns the arguments that can be a path into whole ones, if there is such a file or folder.
func find(name, program string, args []string, canBePath func(string) bool) (Program, error) {
	if name = strings.TrimSpace(name); name == "" || len([]rune(name)) > 40 || visible.Text(name) != name {
		return Program{}, errors.New("choose a short name, with at most 40 characters")
	}
	path, err := exec.LookPath(program)
	if err != nil {
		return Program{}, errors.New("this program doesn't exist, or can't be started")
	}
	if path, err = filepath.Abs(path); err != nil {
		return Program{}, err
	}
	main, err := look(path)
	if err != nil {
		return Program{}, err
	}
	for _, one := range []string{path, main.Path} {
		if starters[strings.ToLower(filepath.Base(one))] {
			return Program{}, fmt.Errorf("%s fetches or starts other programs, so nobody could say what a yes is for. Install the tool first, and then name its own program with the full path", filepath.Base(path))
		}
	}
	if len(args) > mostArgs {
		return Program{}, errors.New("these are too many arguments")
	}
	p := Program{Name: name, Path: path, Args: []string{}, Files: []File{main}}
	script := runs.MatchString(strings.ToLower(filepath.Base(main.Path))) || runs.MatchString(strings.ToLower(filepath.Base(path)))
	for i, arg := range args {
		if keyName.MatchString(arg) || tool.NewHider("").Clean(arg) != arg && visible.Text(arg) == arg {
			return Program{}, ErrNeedsKey
		}
		if visible.Text(arg) != arg {
			return Program{}, errors.New("an argument has characters that can't be shown here, so you couldn't check it")
		}
		if script && (remoteCode.MatchString(arg) || i == 0 && arg == "x") {
			return Program{}, errors.New("this fetches code from the internet each time, so nobody could say what a yes is for. Install the tool first")
		}
		info, err := os.Stat(arg)
		if err != nil || !canBePath(arg) {
			p.Args = append(p.Args, arg)
			continue
		}
		first := script && !slices.ContainsFunc(args[:i], func(earlier string) bool { return !strings.HasPrefix(earlier, "-") })
		if info.IsDir() && first {
			return Program{}, errors.New("name the script itself, and not its folder. Then we notice when it changes")
		}
		if arg, err = filepath.Abs(arg); err != nil { // the program starts in another folder
			return Program{}, err
		}
		if info.Mode().IsRegular() && (first || info.Mode()&0o111 != 0 || code[strings.ToLower(filepath.Ext(arg))]) {
			file, err := look(arg)
			if err != nil {
				return Program{}, err
			}
			p.Files = append(p.Files, file)
		}
		p.Args = append(p.Args, arg)
	}
	return p, nil
}

func look(path string) (File, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return File{}, fmt.Errorf("can't open %s", path)
	}
	if visible.Text(real) != real || visible.Text(path) != path {
		return File{}, errors.New("the path has characters that can't be shown here, so you couldn't check it")
	}
	file, err := os.Open(real)
	if err != nil {
		return File{}, fmt.Errorf("can't read %s, so we couldn't notice a change", path)
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return File{}, fmt.Errorf("%s isn't an ordinary file", path)
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return File{}, fmt.Errorf("can't read %s, so we couldn't notice a change", path)
	}
	return File{real, hex.EncodeToString(sum.Sum(nil))}, nil
}

// Changed says in short lines what is different from the yes. Without one, it's all the same.
func (p Program) Changed() []string {
	now, err := find(p.Name, p.Path, p.Args, filepath.IsAbs) // whatever folder we are in now
	if err != nil {
		return []string{err.Error()}
	}
	return now.Since(p)
}

// Unchecked are the files among the arguments that can change without a new yes.
func (p Program) Unchecked() (all []string) {
	for _, arg := range p.Args {
		info, err := os.Stat(arg)
		real, err2 := filepath.EvalSymlinks(arg)
		if filepath.IsAbs(arg) && err == nil && err2 == nil && info.Mode().IsRegular() && !slices.ContainsFunc(p.Files, func(one File) bool { return one.Path == real }) {
			all = append(all, arg)
		}
	}
	return all
}

// Since says what is different from an earlier yes.
func (p Program) Since(old Program) (changes []string) {
	if p.Path != old.Path {
		changes = append(changes, "the program was "+old.Path)
	}
	if !slices.Equal(p.Args, old.Args) {
		changes = append(changes, "the arguments were "+Words(old.Args))
	}
	for _, file := range p.Files {
		at := slices.IndexFunc(old.Files, func(one File) bool { return one.Path == file.Path })
		switch {
		case at < 0:
			changes = append(changes, "new: "+file.Path)
		case old.Files[at].Sum != file.Sum:
			changes = append(changes, "changed: "+file.Path)
		}
	}
	for _, file := range old.Files {
		if !slices.ContainsFunc(p.Files, func(one File) bool { return one.Path == file.Path }) {
			changes = append(changes, "no longer used: "+file.Path)
		}
	}
	return changes
}

// Words writes arguments so that people see where each one ends.
func Words(args []string) string {
	if len(args) == 0 {
		return "none"
	}
	var all []string
	for _, arg := range args {
		all = append(all, fmt.Sprintf("%q", arg))
	}
	return strings.Join(all, " ")
}

// Level is what an agent may do with an action now. If the action has changed since the choice, it needs
// approval again, and a blocked one stays blocked.
func (p Program) Level(action mcp.Action) mcp.Level {
	chosen, ok := p.Levels[action.Name]
	switch {
	case ok && chosen.Level == mcp.Blocked:
		return mcp.Blocked
	case ok && chosen.Level == mcp.Allowed && chosen.Print == action.Print:
		return mcp.Allowed
	}
	return mcp.NeedsApproval
}

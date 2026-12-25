package copies

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// The agent can write its own ignore rules, and Git then leaves files out of the commit without a
// word. To find those, we keep the rules from before its work: those of the starting commit, and
// those that the prepare command made. For example, Python hides a new .venv by itself.

const (
	ignoreFile = ".gitignore"
	mostHidden = 100
)

// rulesFolder has nothing but the earlier files with rules, in the same places as in the copy.
func (r *run) rulesFolder() string { return filepath.Join(r.place(r.id), "rules") }

// firstRules keeps the rules of the starting commit.
func (r *run) firstRules() error {
	if err := os.MkdirAll(r.rulesFolder(), 0o700); err != nil {
		return err
	}
	out, err := r.inCopy(nil, "ls-files", "-z")
	if err != nil {
		return err
	}
	return r.keepRules(slices.DeleteFunc(fields(out), func(name string) bool { return path.Base(name) != ignoreFile }))
}

// addRules keeps what the prepare command changed. Rules in folders that were hidden before, such as
// the many in node_modules, say nothing new.
func (r *run) addRules() error {
	before, err := r.hiddenBefore(r.rules)
	if err != nil {
		return err
	}
	return r.keepRules(slices.DeleteFunc(r.rules, func(name string) bool { return before[name] }))
}

func (r *run) keepRules(names []string) error {
	for _, name := range names {
		if !r.isPlainFile(name) {
			continue // Git doesn't follow a link here either
		}
		text, err := os.ReadFile(filepath.Join(r.Folder, name))
		if err != nil {
			return err
		}
		to := filepath.Join(r.rulesFolder(), name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o700), os.WriteFile(to, text, fs.FileMode(0o600))); err != nil {
			return err
		}
	}
	return nil
}

// hiddenBefore says which of these files the earlier rules hide. They don't have to exist.
func (r *run) hiddenBefore(names []string) (map[string]bool, error) {
	before := map[string]bool{}
	if len(names) == 0 {
		return before, nil
	}
	env := append(r.quietEnv(r.Settings...), "GIT_DIR="+r.shadow(), "GIT_WORK_TREE="+r.rulesFolder(), "GIT_INDEX_FILE="+filepath.Join(r.shadow(), "none"),
		"GIT_OBJECT_DIRECTORY="+filepath.Join(r.Common, "objects"))
	out, err := r.start(r.rulesFolder(), env, []byte(strings.Join(names, "\x00")), "check-ignore", "--no-index", "-z", "--stdin")
	var failed *gitError
	if errors.As(err, &failed) && failed.code == 1 {
		return before, nil // none of them
	}
	for _, name := range fields(out) {
		before[name] = true
	}
	return before, err
}

// hidden finds the files that only newer rules hide.
func (r *run) hidden() ([]string, error) {
	out, err := r.inCopy(nil, "ls-files", "-z", "--others", "--ignored", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	now := fields(out)
	before, err := r.hiddenBefore(now)
	return slices.DeleteFunc(now, func(name string) bool { return before[name] }), err
}

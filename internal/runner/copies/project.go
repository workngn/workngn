package copies

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// What stops a copy and somebody can solve. The computer's owner reads these words. The ticket has its own.
var (
	ErrNoCommit  = errors.New("the project has no commit yet. Make the first one, then try again")
	ErrDetached  = errors.New("no branch is open in the project. Switch to one, then try again")
	ErrSubmodule = errors.New("the project contains another one, a Git submodule. Runs can't copy that yet")
)

// noBranch names a branch that the project doesn't have.
type noBranch struct{ name string }

func (n noBranch) Error() string { return fmt.Sprintf("the project has no branch named %q", n.name) }

// look checks whether we can copy the project, and finds what we need to know about it. It changes
// nothing.
func (r *run) look(order Order) (record, error) {
	var found record
	fail := func(text string, values ...any) (record, error) { return record{}, fmt.Errorf(text, values...) }
	if err := r.checkVersion(); err != nil {
		return found, err
	}
	if !filepath.IsAbs(order.Project) {
		return fail("the project %q needs its full path", order.Project)
	}
	info, err := os.Stat(order.Project)
	if errors.Is(err, os.ErrNotExist) {
		return fail("there is no folder %s. If it has moved, approve it again in its new place", order.Project)
	}
	if err != nil {
		return found, err
	}
	if !info.IsDir() {
		return fail("%s isn't a folder", order.Project)
	}
	if found.Project, err = filepath.EvalSymlinks(order.Project); err != nil {
		return found, err
	}
	if mayLieIn(r.runs, found.Project) {
		return fail("the folder for runs, %s, is inside the project. It has to be somewhere else", r.runs)
	}
	if mayLieIn(found.Project, r.runs) {
		return fail("the project is inside the runs folder, %s. It has to be somewhere else", r.runs)
	}

	top, err := r.start(found.Project, r.quietEnv(), nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return fail("%s isn't a project that Git can copy: %w", found.Project, err)
	}
	if folder, err := os.Stat(strings.TrimSuffix(string(top), "\n")); err != nil || !os.SameFile(folder, info) {
		return fail("%s isn't the top folder of its Git project", found.Project)
	}
	common, err := r.start(found.Project, r.quietEnv(), nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return found, err
	}
	if found.Common, err = filepath.EvalSymlinks(strings.TrimSuffix(string(common), "\n")); err != nil {
		return found, err
	}
	format, err := r.start(found.Project, r.quietEnv(), nil, "rev-parse", "--show-object-format")
	if err != nil {
		return found, err
	}
	found.Format = strings.TrimSpace(string(format))

	if order.From == "" {
		open, err := r.start(found.Project, r.quietEnv(), nil, "symbolic-ref", "--quiet", "--short", "HEAD")
		if err != nil {
			return found, ErrDetached
		}
		order.From = strings.TrimSpace(string(open))
	}
	found.From = order.From
	if found.Start, err = r.hash(found.Common, "refs/heads/"+order.From); err != nil {
		return found, err
	}
	if found.Start == "" {
		if any, err := r.inRepository(found.Common, nil, "for-each-ref", "--count=1", "refs/heads"); err == nil && len(any) == 0 {
			return found, ErrNoCommit
		}
		return found, noBranch{order.From}
	}
	personal, err := r.takeSettings(&found)
	if err != nil {
		return found, err
	}
	if err := r.checkFiles(&found, personal); err != nil {
		return found, err
	}

	off, err := r.switchOff(found.Common)
	if err != nil {
		return found, err
	}
	changes, err := r.start(found.Project, r.quietEnv(append(off, found.Settings...)...), nil, "status", "--porcelain", "--ignore-submodules=all")
	if err != nil {
		return found, err
	}
	found.Uncommitted = len(changes) > 0
	return found, nil
}

// settings asks for the person's own settings of a project, as "git config" does.
func (r *run) settings(project string, args ...string) ([]string, error) {
	return r.settingsOf(project, nil, args...)
}

func (r *run) settingsOf(folder string, more []string, args ...string) ([]string, error) {
	env := append(append(r.person("GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM"), "LC_ALL=C", "GIT_TRACE2=0", "GIT_TRACE2_EVENT=0", "GIT_TRACE2_PERF=0"), more...)
	out, err := r.start(folder, env, nil, append([]string{"config", "--null"}, args...)...)
	var failed *gitError
	if errors.As(err, &failed) && failed.code == 1 {
		return nil, nil // not set
	}
	return fields(out), err
}

// ErrNoName means that Git knows no name or email address for the commits. A new computer often has neither. It names
// no path, so everybody may read it.
var ErrNoName = errors.New(`Git on this computer doesn't know its owner's name and email address, and every commit needs both. The owner sets them there once: git config --global user.name "Ana Example" and git config --global user.email "ana@example.com"`)

// takeSettings reads the person's own settings once. We take over their name and a few settings that
// change how files are saved. None of these can start a program. It returns the files with personal
// attributes.
func (r *run) takeSettings(found *record) (attributes []string, err error) {
	ask := func(args ...string) ([]string, error) { return r.settings(found.Project, args...) }
	lines, err := ask("--get-regexp", `^(user\.(name|email)|core\.(autocrlf|eol|filemode|ignorecase|precomposeunicode|symlinks)|lfs\.storage|extensions\.partialclone|remote\..*\.promisor)$`)
	if err != nil {
		return nil, err
	}
	for _, line := range lines {
		key, value, hasValue := strings.Cut(line, "\n")
		if !hasValue {
			value = "true"
		}
		switch {
		case key == "user.name":
			found.Author = value
		case key == "user.email":
			found.Email = value
		case key == "lfs.storage":
			found.Large = value
		case strings.HasPrefix(key, "core."):
			found.Settings = append(found.Settings, [2]string{key, value})
		default:
			return nil, errors.New("this clone of the project is incomplete: Git downloads some files only when it needs them. Make a full clone, and approve that")
		}
	}
	if strings.TrimSpace(found.Author) == "" || strings.TrimSpace(found.Email) == "" {
		return nil, ErrNoName
	}
	if found.Large == "" {
		found.Large = "lfs"
	}
	if !filepath.IsAbs(found.Large) {
		found.Large = filepath.Join(found.Common, found.Large)
	}

	settings := r.variable("XDG_CONFIG_HOME")
	if settings == "" {
		settings = filepath.Join(r.variable("HOME"), ".config")
	}
	for _, kind := range []struct{ key, normal string }{{"core.excludesFile", "ignore"}, {"core.attributesFile", "attributes"}} {
		named, err := ask("--type=path", "--get", kind.key)
		if err != nil {
			return nil, err
		}
		file := filepath.Join(settings, "git", kind.normal)
		if len(named) > 0 {
			file = named[len(named)-1]
		}
		if file != "" && !filepath.IsAbs(file) {
			file = filepath.Join(found.Project, file)
		}
		found.Settings = append(found.Settings, [2]string{kind.key, file})
		if kind.normal == "attributes" {
			attributes = append(attributes, file)
		}
	}
	return append(attributes, "/etc/gitattributes", filepath.Join(found.Common, "info", "attributes")), nil
}

// file is one file of a commit.
type file struct{ mode, hash string }

const submodule = "160000"

func (r *run) filesOf(common, commit string) (map[string]file, error) {
	out, err := r.inRepository(common, nil, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	files := map[string]file{}
	for _, line := range fields(out) {
		about, name, _ := strings.Cut(line, "\t")
		parts := strings.Fields(about) // mode, kind, hash
		files[name] = file{parts[0], parts[2]}
	}
	return files, nil
}

// checkFiles refuses submodules and filters. A filter is a program that changes files on their way
// into Git, and it could run a script that the agent changed.
func (r *run) checkFiles(found *record, personal []string) error {
	files, err := r.filesOf(found.Common, found.Start)
	if err != nil {
		return err
	}
	var names []string
	var hashes bytes.Buffer
	for name, file := range files {
		if file.mode == submodule {
			return fmt.Errorf("%w. It's at %q", ErrSubmodule, name)
		}
		if strings.EqualFold(path.Base(name), ".gitattributes") {
			names = append(names, name)
			fmt.Fprintln(&hashes, file.hash)
		}
	}
	refuse := func(where string, text []byte) error {
		for _, word := range strings.Fields(string(text)) {
			if filter, is := strings.CutPrefix(word, "filter="); is && filter != "lfs" {
				return fmt.Errorf("the project uses the Git filter %q, in %q. An agent could change what it runs, so only Git LFS is allowed", filter, where)
			}
		}
		return nil
	}
	if len(names) > 0 {
		out, err := r.inRepository(found.Common, hashes.Bytes(), "cat-file", "--batch")
		if err != nil {
			return err
		}
		for _, name := range names {
			head, rest, _ := bytes.Cut(out, []byte("\n")) // hash, kind, size
			parts := strings.Fields(string(head))
			size := -1
			if len(parts) == 3 {
				size, _ = strconv.Atoi(parts[2])
			}
			if size < 0 || size >= len(rest) {
				return fmt.Errorf("Git can't read %q", name)
			}
			if err := refuse(name, rest[:size]); err != nil {
				return err
			}
			out = rest[size+1:]
		}
	}
	for _, name := range personal {
		text, err := os.ReadFile(name)
		if err != nil {
			continue // Git ignores those too
		}
		if err := refuse(name, text); err != nil {
			return err
		}
	}
	return nil
}

// checkCapitals refuses a project with two files such as Readme.md and README.md on a disk that
// can't keep them apart. One would silently replace the other in the commit.
func (r *run) checkCapitals() error {
	out, err := r.inCopy(nil, "ls-files", "-z")
	if err != nil {
		return err
	}
	seen := map[string]string{}
	for _, name := range fields(out) {
		small := strings.ToLower(name)
		other, twice := seen[small]
		seen[small] = name
		if !twice {
			continue
		}
		one, err1 := os.Lstat(filepath.Join(r.Folder, name))
		two, err2 := os.Lstat(filepath.Join(r.Folder, other))
		if err1 == nil && err2 == nil && os.SameFile(one, two) {
			return fmt.Errorf("%q and %q differ only in capital letters, and this disk can't keep them apart", other, name)
		}
	}
	return nil
}

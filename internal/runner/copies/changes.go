package copies

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Change is one file that a run changed. The agent chose the names and the lines, so clean them before
// anyone sees them.
type Change struct {
	Name, OldName  string // OldName only if it was renamed
	Kind           string // added, changed, deleted or renamed
	Added, Removed int    // lines
	Executable     bool   // it can be started as a program now, and couldn't before
	Prepared       bool   // preparation changed this path. The agent may have edited it too

	from, to string // the content in Git. Only zeros if there is none
	module   bool   // another Git project inside this one, so there is no content
}

// Part is one changed place of a file, with the lines around it.
type Part struct {
	OldStart, NewStart int
	Lines              []string // each begins with a space, - or +, or is NoBreak
}

// NoBreak stands after a line without a line break at its end. Without it, a change of only this break would
// look like two equal lines.
const NoBreak = `\ No newline at end of file`

var (
	// ErrNoText means that a file isn't text.
	ErrNoText = errors.New("this file isn't text")
	// ErrLarge means that a file is too large to compare.
	ErrLarge = errors.New("this file is too large to compare")
)

const (
	around     = 10      // lines before and after each changed place
	mostSource = 5 << 20 // bytes of a file that we compare
)

// Changes only reads. It compares a saved run with the commit that it started from, before its first stretch.
// A follow-up run is compared with the commit where the ticket's first run started.
type Changes struct {
	Files []Change // sorted by name
	run   *run
}

// OpenChanges finds out which files a saved run changed. It looks at the commits, and not at the copy's
// folder, where a person may work by now. The run can be an earlier one, whose copy has gone on since.
// Close it afterwards: until then, nobody else can use the copy.
func (c *Copies) OpenChanges(ctx context.Context, saved Copy) (*Changes, error) {
	r, err := c.open(ctx, saved.Name, false)
	if err != nil {
		return nil, err
	}
	all := &Changes{run: r}
	prepared := saved.PreparedPaths
	if saved.RunID == r.RunID {
		prepared = r.PreparedPaths // the caller may still have the Copy from Make
	}
	if r.Stage != Saved {
		err = ErrNotSaved
	} else {
		began, end := cmp.Or(saved.Began, saved.Start), cmp.Or(saved.Result.Commit, saved.Start) // the last stretch may have changed nothing
		if began != end {
			all.Files, err = r.changedFiles(began, end)
		}
		if err != nil && began != saved.Start && saved.Result.Commit != "" { // a person removed the first one
			all.Files, err = r.changedFiles(saved.Start, saved.Result.Commit)
			prepared = nil // the narrower comparison starts after preparation
		}
	}
	if err != nil {
		r.close()
		return nil, explain(err)
	}
	if len(prepared) != 0 {
		for i := range all.Files {
			file := &all.Files[i]
			file.Prepared = prepared[pathMark(file.Name)] || file.OldName != "" && prepared[pathMark(file.OldName)]
		}
	}
	return all, nil
}

func (c *Changes) Close() { c.run.close() }

// compare runs Git without the copy's folder and without its index. In both, Git would look for a
// .gitattributes, with which an agent could hide a file from the people who read the changes.
func (r *run) compare(in []byte, args ...string) ([]byte, error) {
	return r.start(r.shadow(), append(r.quietEnv(), "GIT_DIR="+r.shadow(), "GIT_INDEX_FILE="+filepath.Join(r.shadow(), "no-index"), "GIT_OBJECT_DIRECTORY="+filepath.Join(r.Common, "objects")), in, args...)
}

func (r *run) changedFiles(start, end string) (all []Change, err error) {
	out, err := r.compare(nil, "diff-tree", "-r", "-z", "-M", "--raw", "--numstat", "--no-abbrev", "--no-ext-diff", "--no-textconv", start, end)
	if err != nil {
		return nil, err
	}
	odd := errors.New("Git's list of the changes can't be read")
	parts := fields(out)
	next := func() string {
		if len(parts) == 0 {
			err = odd
			return ""
		}
		part := parts[0]
		parts = parts[1:]
		return part
	}
	numbered := 0
	for len(parts) > 0 && err == nil {
		part := next()
		if about, ok := strings.CutPrefix(part, ":"); ok { // old mode, new mode, old hash, new hash, kind
			words := strings.Fields(about)
			if len(words) != 5 {
				return nil, odd
			}
			one := Change{Name: next(), Kind: "changed", from: words[2], to: words[3]}
			one.module = words[0] == "160000" || words[1] == "160000"
			one.Executable = words[1] == "100755" && words[0] != "100755"
			switch words[4][0] {
			case 'A':
				one.Kind = "added"
			case 'D':
				one.Kind = "deleted"
			case 'R':
				one.Kind, one.OldName, one.Name = "renamed", one.Name, next()
			}
			all = append(all, one)
			continue
		}
		// Then the numbers, in the same order. A renamed file has its two names in parts of their own.
		words := strings.SplitN(part, "\t", 3)
		if len(words) != 3 || numbered == len(all) {
			return nil, odd
		}
		if words[2] == "" {
			next()
			next()
		}
		all[numbered].Added, _ = strconv.Atoi(words[0]) // "-" if it isn't text
		all[numbered].Removed, _ = strconv.Atoi(words[1])
		numbered++
	}
	if err != nil || numbered != len(all) {
		return nil, odd
	}
	slices.SortFunc(all, func(a, b Change) int { return strings.Compare(a.Name, b.Name) })
	return all, nil
}

var partHead = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// Parts returns the changed places of one file. It gives Git the two contents and no name: a name also
// means everything in a folder with that name, so the lines of another file could come along.
func (c *Changes) Parts(one Change) ([]Part, error) {
	r := c.run
	if one.module {
		return nil, ErrNoText
	}
	sizes, err := r.compare([]byte(one.from+"\n"+one.to+"\n"), "cat-file", "--batch-check=%(objectsize)")
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(string(sizes)) {
		if size, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && size > mostSource { // a side that isn't there has no size
			return nil, ErrLarge
		}
	}
	var out []byte
	none := func(hash string) bool { return strings.Trim(hash, "0") == "" }
	if none(one.from) || none(one.to) { // every line of the only content
		content, sign := one.to, "+"
		if none(content) {
			content, sign = one.from, "-"
		}
		if out, err = r.compare(nil, "cat-file", "blob", content); err != nil {
			return nil, err
		}
		if bytes.IndexByte(out, 0) >= 0 {
			return nil, ErrNoText
		}
		return everyLine(string(out), sign), nil
	}
	out, err = r.compare(nil, "diff", "--text", "--no-color", "--no-ext-diff", "--no-textconv", "-U"+strconv.Itoa(around), one.from, one.to)
	if err != nil {
		return nil, err
	}
	if bytes.IndexByte(out, 0) >= 0 {
		return nil, ErrNoText
	}
	return readParts(string(out))
}

// everyLine is what a new or a deleted file looks like.
func everyLine(text, sign string) []Part {
	if text == "" {
		return nil
	}
	part := Part{OldStart: 0, NewStart: 1}
	if sign == "-" {
		part = Part{OldStart: 1, NewStart: 0}
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(text, "\n"), "\n") {
		part.Lines = append(part.Lines, sign+strings.TrimSuffix(line, "\r"))
	}
	if !strings.HasSuffix(text, "\n") {
		part.Lines = append(part.Lines, NoBreak)
	}
	return []Part{part}
}

// readParts trusts only the numbers in each part's head, because a line can look like anything.
func readParts(text string) (parts []Part, err error) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	number := func(text string) int {
		if text == "" {
			return 1 // Git leaves out a 1
		}
		n, _ := strconv.Atoi(text)
		return n
	}
	for len(lines) > 0 {
		head := partHead.FindStringSubmatch(lines[0])
		lines = lines[1:]
		if head == nil {
			continue
		}
		part := Part{OldStart: number(head[1]), NewStart: number(head[3])}
		for old, now := number(head[2]), number(head[4]); old > 0 || now > 0 || len(lines) > 0 && strings.HasPrefix(lines[0], `\`); lines = lines[1:] {
			if len(lines) == 0 || lines[0] == "" {
				return nil, errors.New("Git's comparison ends too early")
			}
			switch lines[0][0] {
			case ' ':
				old, now = old-1, now-1
			case '-':
				old--
			case '+':
				now--
			default:
				part.Lines = append(part.Lines, NoBreak)
				continue
			}
			part.Lines = append(part.Lines, strings.TrimSuffix(lines[0], "\r"))
		}
		parts = append(parts, part)
	}
	return parts, nil
}

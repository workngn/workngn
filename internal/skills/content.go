package skills

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"workbench/internal/names"
)

const (
	nameLimit        = 64  // characters
	descriptionLimit = 300 // characters. An agent gets this sentence with every task
	sourceLimit      = 300 // characters
	fileLimit        = 200_000
	versionLimit     = 1_000_000 // bytes, for all texts together
	mostFiles        = 50
	pathLimit        = 200
)

// Content is what an edit changes, all at once.
type Content struct {
	Description  string // one sentence that says when to use the skill
	Instructions string
	Files        []File // sorted by path
}

// File is a text that belongs to a skill.
type File struct{ Path, Text string }

func (c Content) equal(other Content) bool {
	return c.Description == other.Description && c.Instructions == other.Instructions && slices.Equal(c.Files, other.Files)
}

var (
	goodName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	// A name of a file or folder that means the same on every system. It can't be hidden, and it can't
	// be "..". Letters with accents are left out, because a Mac takes two different spellings for one file.
	goodPart = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9 ._+@()-]*[A-Za-z0-9_+@()-])?$`)
)

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !goodName.MatchString(name) || len(name) > nameLimit {
		return "", ErrInvalidName
	}
	return name, nil
}

// cleanLine is for a text of one line. It may be empty.
func cleanLine(text string, limit int) (string, bool) {
	text = strings.TrimSpace(text)
	return text, utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, unicode.IsControl)
}

func goodText(text string) bool {
	return utf8.ValidString(text) && !strings.Contains(text, "\x00") && len(text) <= fileLimit
}

// clean checks everything that people typed or imported. The runner writes these files on somebody's
// computer later, and checks the paths once more.
func (c Content) clean() (Content, error) {
	var ok bool
	if c.Description, ok = cleanLine(c.Description, descriptionLimit); !ok || !names.Visible(c.Description) {
		return Content{}, ErrInvalidDescription
	}
	c.Instructions = strings.ReplaceAll(strings.TrimSpace(c.Instructions), "\r\n", "\n")
	if !goodText(c.Instructions) || !names.Visible(c.Instructions) {
		return Content{}, ErrInvalidInstructions
	}
	if len(c.Files) > mostFiles {
		return Content{}, ErrTooManyFiles
	}
	size, files := len(c.Description)+len(c.Instructions), []File{}
	taken := map[string]bool{"skill.md": true} // the runner writes this one from the instructions
	folders := map[string]string{}             // in small letters, and how the first file wrote it
	for _, file := range c.Files {
		if len(file.Path) > pathLimit || slices.ContainsFunc(strings.Split(file.Path, "/"), func(part string) bool { return !goodPart.MatchString(part) }) {
			return Content{}, FileError{file.Path, ErrInvalidPath}
		}
		// It stays as it is, also its line ends: a table or a script can depend on them.
		if !goodText(file.Text) {
			return Content{}, FileError{file.Path, ErrInvalidFile}
		}
		// Many computers take "Notes.md" and "notes.md" for the same file.
		small := strings.ToLower(file.Path)
		if taken[small] || folders[small] != "" {
			return Content{}, FileError{file.Path, ErrPathTaken}
		}
		taken[small] = true
		for at, letter := range small {
			if letter != '/' {
				continue
			}
			// "Forms/a.txt" and "forms/b.txt" would be in one folder on a Mac, and in two on Linux.
			folder := folders[small[:at]]
			if taken[small[:at]] || folder != "" && folder != file.Path[:at] {
				return Content{}, FileError{file.Path, ErrPathTaken}
			}
			folders[small[:at]] = file.Path[:at]
		}
		size += len(file.Path) + len(file.Text)
		files = append(files, file)
	}
	if size > versionLimit {
		return Content{}, ErrTooLarge
	}
	slices.SortFunc(files, func(a, b File) int { return cmp.Compare(a.Path, b.Path) })
	c.Files = files
	return c, nil
}

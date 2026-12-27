package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"golang.org/x/text/unicode/bidi"
	"golang.org/x/text/width"

	"workbench/internal/api"
	"workbench/internal/visible"
)

// inTerminal is an error with a next step for a terminal. The app has buttons, so it shows only the error.
type inTerminal struct {
	error
	next string
}

func (e inTerminal) Unwrap() error { return e.error }

// TerminalProblem keeps details of files and server requests out of the terminal.
func TerminalProblem(err error) string {
	var path *fs.PathError
	var link *os.LinkError
	var syntax *json.SyntaxError
	var value *json.UnmarshalTypeError
	var end ending
	var more inTerminal
	switch {
	case errors.Is(err, syscall.ENOSPC):
		return "The disk of this computer is full. Free some space and try again."
	case errors.As(err, &path) && !inSettings(path.Path):
		name := strings.ReplaceAll(visible.FileName(path.Path), "'", `'\''`)
		return fmt.Sprintf("The runner can't use '%s'. Check that you can read and write there.", name)
	case errors.As(err, &path) || errors.As(err, &link):
		return "The runner can't use its settings folder. Check that you can read and write there."
	case errors.As(err, &syntax) || errors.As(err, &value):
		return "The runner can't read its saved settings. Check the settings folder and restore the damaged file from a backup."
	case err == errOtherWindow:
		return "This computer was disconnected in another window. Check the saved connection with " + ProgramName() + " status."
	case refusedWith(err, api.ComputerDisconnected):
		return fmt.Sprintf("This computer was disconnected. Run %s disconnect to clear the saved connection, then %s connect <address>.", ProgramName(), ProgramName())
	case refusedWith(err, api.UnknownKey):
		return TerminalProblem(unknownComputer())
	case refusedWith(err, api.InvalidRequest):
		return "The server couldn't read the request. Check that the runner and server versions match."
	case err == errRefused:
		return "Nothing was connected. Run " + ProgramName() + " connect <address> for a new code."
	case errors.As(err, &end) && end.reason == "codeExpired":
		return "This code no longer works. Run " + ProgramName() + " connect <address> for a new one."
	}
	if errors.As(err, &more) {
		return Sentence(err) + " " + more.next
	}
	return Sentence(err)
}

func inSettings(path string) bool {
	folder, err := os.UserConfigDir()
	if err != nil || strings.HasPrefix(path, filepath.Join(folder, settingsFolder())) {
		return true
	}
	real, err := filepath.EvalSymlinks(folder) // the home folder can be a link
	return err == nil && strings.HasPrefix(path, filepath.Join(real, settingsFolder()))
}

// warn leaves the requested list or confirmation on the normal output.
func (r *Runner) warn(format string, args ...any) {
	if r.Diagnostics == nil {
		r.say(format, args...)
		return
	}
	fmt.Fprint(r.Diagnostics, displayed(r.Diagnostics, fmt.Sprintf(format, args...)))
}

func screenWidth(out io.Writer) int {
	if file, ok := out.(*os.File); ok {
		return columns(file)
	}
	return 0
}

func displayed(out io.Writer, text string) string {
	if cols := screenWidth(out); cols > 0 {
		text, _ = onScreen(text, cols)
	}
	return text
}

// onScreen keeps the original spacing except where a line breaks. A single
// long word (often a path) stays whole for the terminal to scroll or wrap.
// What goes on in the next line is indented a little more. So a name from someone
// else can't look like the beginning of one of our lines.
func onScreen(text string, cols int) (string, int) {
	var shown strings.Builder
	used, indent := 0, 0
	for len(text) > 0 {
		if text[0] == '\n' {
			shown.WriteByte('\n')
			used = 0
			text = text[1:]
			continue
		}
		rest := strings.TrimLeft(text, " ")
		gap := len(text) - len(rest)
		end := strings.IndexAny(rest, " \n")
		if end < 0 {
			end = len(rest)
		}
		word := rest[:end]
		cells := 0
		for _, r := range word {
			if unicode.IsMark(r) {
				continue
			}
			cells++
			switch width.LookupRune(r).Kind() {
			case width.EastAsianWide, width.EastAsianFullwidth:
				cells++
			}
		}
		if used > 0 && used+gap+cells > cols {
			shown.WriteString("\n" + strings.Repeat(" ", indent))
			used = indent
		} else {
			if used == 0 {
				indent = gap + 2
			}
			shown.WriteString(text[:gap])
			used += gap
		}
		shown.WriteString(ordered(word))
		used += cells
		text = rest[end:]
	}
	return shown.String(), used
}

// Keep right-to-left text inside its word and its path component. Only
// terminals get direction isolates. A pipe or file gets the original path.
func ordered(word string) string {
	var shown strings.Builder
	rtl := false
	for _, r := range word {
		p, _ := bidi.LookupRune(r)
		next := p.Class() == bidi.R || p.Class() == bidi.AL || p.Class() == bidi.AN || rtl && unicode.IsMark(r)
		if next != rtl {
			if next {
				shown.WriteRune('\u2068')
			} else {
				shown.WriteRune('\u2069')
			}
			rtl = next
		}
		shown.WriteRune(r)
	}
	if rtl {
		shown.WriteRune('\u2069')
	}
	return shown.String()
}

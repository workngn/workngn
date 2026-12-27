package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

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
	fmt.Fprintf(r.Diagnostics, format, args...)
}

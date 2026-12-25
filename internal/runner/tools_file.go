package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"workbench/internal/api"
	"workbench/internal/runner/localtools"
)

// The list of programs that agents can use as tools. The server only has their names. It can't add one, and
// neither can the app or anyone on the page.

func (s store) toolsPath() string { return filepath.Join(s.folder, "tools.json") }

// toolFile belongs to one connection, like folderFile.
type toolFile struct {
	Connection string               `json:"connection"`
	Programs   []localtools.Program `json:"programs"`
}

func (s store) loadTools(computer saved) ([]localtools.Program, error) {
	text, err := os.ReadFile(s.toolsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file toolFile
	if json.Unmarshal(text, &file) != nil {
		return nil, fmt.Errorf("the file %s is damaged. Delete it, and add your programs again", s.toolsPath())
	}
	if file.Connection != connectionOf(computer) {
		return nil, nil
	}
	return file.Programs, nil
}

// changeTools changes the list while no other window can.
func (r *Runner) changeTools(ctx context.Context, computer saved, change func([]localtools.Program) ([]localtools.Program, error)) error {
	unlock, err := r.store.lockFolders(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if r.goneFromFile(computer) {
		return errOtherWindow
	}
	list, err := r.store.loadTools(computer)
	if err != nil {
		return err
	}
	if list, err = change(list); err != nil {
		return err
	}
	text, err := json.MarshalIndent(toolFile{connectionOf(computer), list}, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(r.store.toolsPath(), text)
}

// syncPrograms sends the names to the server. It holds the lock, so that an older list never arrives later.
func (r *Runner) syncPrograms(ctx context.Context, computer saved) error {
	unlock, err := r.store.lockFolders(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	list, err := r.store.loadTools(computer)
	if err != nil {
		return err
	}
	body := api.RunnerProgramList{Programs: []api.RunnerProgram{}}
	for _, one := range list {
		body.Programs = append(body.Programs, api.RunnerProgram{Id: one.ID, Name: one.Name})
	}
	return r.serverAt(computer.Server, computer.Key).ask(ctx, "PUT", "/api/v1/runner/programs", body, http.StatusNoContent, nil)
}

// program returns one of the list by its ID, as it is now.
func (r *Runner) program(id string) (localtools.Program, bool) {
	computer, err := r.connectedComputer()
	if err != nil {
		return localtools.Program{}, false
	}
	list, _ := r.store.loadTools(*computer) // what can't be read allows nothing
	at := slices.IndexFunc(list, func(one localtools.Program) bool { return one.ID == id })
	if at < 0 {
		return localtools.Program{}, false
	}
	return list[at], true
}

func named(list []localtools.Program, name string) int {
	return slices.IndexFunc(list, func(one localtools.Program) bool { return strings.EqualFold(one.Name, strings.TrimSpace(name)) })
}

package runner

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// suggest looks at a project's files and at the installed tools, and starts nothing. A suggestion is
// only shown. It counts after a yes.
func (r *Runner) suggest(project string) *rules {
	all := &rules{}
	head, _ := os.ReadFile(filepath.Join(project, ".git", "HEAD"))
	if branch, ok := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/"); ok && goodBranch(project, branch) == nil {
		all.From = branch
	}
	there := func(path ...string) bool {
		_, err := os.Stat(filepath.Join(path...))
		return err == nil
	}
	read := func(folder string) {
		if real, err := r.mayRead(folder, project); err == nil {
			all.Read = append(all.Read, real)
		}
	}
	// Tools in the home folder are closed to an agent, like everything there. mark is something that
	// only the tool's own folder has, because the folder above "bin" can also be a much larger one.
	tool := func(name, mark string) {
		path, err := r.find(name)
		if err != nil {
			return
		}
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return
		}
		folder := filepath.Dir(filepath.Dir(path))
		if inHome, err := holds(r.home, folder); err == nil && inHome && there(folder, mark) {
			read(folder)
		}
	}
	if there(project, "go.mod") {
		all.Commands = append(all.Commands, "go test *")
		tool("go", "VERSION")
		read(filepath.Join(r.home, "go", "pkg", "mod"))
	}
	if hasTestScript(filepath.Join(project, "package.json")) {
		command := "npm test *"
		switch {
		case there(project, "pnpm-lock.yaml"):
			command, all.Prepare = "pnpm test *", "pnpm install"
		case there(project, "yarn.lock"):
			command, all.Prepare = "yarn test *", "yarn install"
		case there(project, "package-lock.json"):
			all.Prepare = "npm ci"
		}
		all.Commands = append(all.Commands, command)
		tool("node", filepath.Join("include", "node"))
	}
	return all
}

func hasTestScript(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var about struct {
		Scripts map[string]string `json:"scripts"`
	}
	return json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&about) == nil && about.Scripts["test"] != ""
}

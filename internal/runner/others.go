package runner

import (
	"os"
	"path/filepath"
	"runtime"

	"workbench/internal/api"
	"workbench/internal/runner/apikey"
	"workbench/internal/runner/programs"
)

// otherProgram is an AI program on this computer that agents can't use. Only its owner hears of it, here or in the
// app. The server never does, because it says something about the person.
type otherProgram struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// otherPrograms names those that we know. It starts nothing and opens no other program's files.
func (r *Runner) otherPrograms(found api.RunnerTools) (all []otherProgram) {
	add := func(name, text string) { all = append(all, otherProgram{name, text}) }
	missing := map[api.CodingTool]bool{}
	for _, one := range found.Tools {
		missing[one.Tool] = one.State == api.ToolMissing
		if one.Tool != api.ToolClaude && one.State == api.ToolFound {
			name := codingNames[one.Tool]
			text := "Found " + name + ", but agents in Workngn can't use it yet."
			if one.Tool == api.ToolOpenCode && r.openCodeOn {
				text = "Found OpenCode. Choose an AI service for it: " + ProgramName() + " opencode <address> <model>"
				service, _ := r.openCodeAI()
				if company := r.openCode(service).Company(); company != "" {
					who, _, _ := apikey.NameOf(company)
					text = "Found OpenCode. Enter the API key for " + who + ": " + ProgramName() + " opencode key " + string(company)
				}
			}
			add(name, text)
		}
	}
	if _, err := r.find("kimi"); err == nil || programs.Beside(r.home, "kimi") {
		add("Kimi", "Found Kimi, but agents in Workngn can't use it yet.")
	}
	for _, chat := range []struct {
		app, name, instead string
		advise             bool
	}{
		{"ChatGPT.app", "ChatGPT", "Codex", r.codexOn && missing[api.ToolCodex]},
		{"Claude.app", "Claude", "Claude Code", missing[api.ToolClaude]},
	} {
		if !r.hasApp(chat.app) {
			continue
		}
		text := "Found the app " + chat.name + ". It's for chats, so agents can't use it."
		if chat.advise {
			text += " For agents, install " + chat.instead + "."
		}
		add(chat.name, text)
	}
	return all
}

var codingNames = map[api.CodingTool]string{api.ToolCodex: "Codex", api.ToolOpenCode: "OpenCode"}

func (r *Runner) hasApp(name string) bool {
	for _, folder := range r.apps {
		if at, err := os.Stat(filepath.Join(folder, name)); err == nil && at.IsDir() {
			return true
		}
	}
	return false
}

// appFolders are where a Mac keeps its apps. We know no such place on Linux.
func appFolders(home string) []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return []string{"/Applications", filepath.Join(home, "Applications")}
}

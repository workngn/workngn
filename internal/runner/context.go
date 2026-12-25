package runner

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/tool"
)

const (
	mostProjectText = 40_000 // characters. The server takes a little more, for the line about the rest
	restLeftOut     = "\n\n[The rest is left out, because the file is too long.]"
)

// savesProject returns what saves the project's file on the server, where everyone can see it who sees the ticket.
func savesProject(server server) func(ctx context.Context, run, name, text string) error {
	return func(ctx context.Context, run, name, text string) (err error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		for wait := time.Second; ; wait *= 2 {
			err = server.ask(ctx, "POST", "/api/v1/runner/runs/"+run+"/project", api.RunProjectFile{Name: name, Text: text}, http.StatusNoContent, nil)
			if err == nil || !isLost(err) {
				return err
			}
			select {
			case <-ctx.Done():
				return err
			case <-time.After(wait):
			}
		}
	}
}

// addProjectFile adds the project's own file with rules to what the agent gets, such as CLAUDE.md. People must be
// able to see everything that it got. So the text is saved first, and if that fails, the agent starts without it.
func (d desk) addProjectFile(ctx context.Context, copy copies.Copy, run *api.RunForRunner, names []string, hide *tool.Hider, tell func(tool.Event)) {
	if d.saveProject == nil || run.Stretch != nil && run.Stretch.Number > 1 { // then the server has it from the first start
		return
	}
	note := func(text string) { tell(tool.Event{Kind: tool.Note, Text: text}) }
	name, content, err := d.copies.ProjectFile(ctx, copy.Name, names)
	if err != nil {
		d.say("Couldn't read the project's own rules: %s.\n", line(err.Error()))
		note("The project's own rules couldn't be read, so the agent doesn't have them.")
		return
	}
	text := hide.Clean(string(content))
	if strings.TrimSpace(text) == "" {
		return
	}
	if letters := []rune(text); len(letters) > mostProjectText {
		text = string(letters[:mostProjectText]) + restLeftOut
	}
	if err := d.saveProject(ctx, run.Id, name, text); err != nil {
		note("The server couldn't save the project's " + name + ", so the agent doesn't have it.")
		return
	}
	run.Text.Parts = append(slices.Clone(run.Text.Parts), api.AgentTextPart{Kind: api.AgentTextPartKindProject, File: &name, Text: text})
	note("The agent also gets the project's " + name + ".")
}

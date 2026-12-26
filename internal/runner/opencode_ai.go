package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"workbench/internal/runner/apikey"
	"workbench/internal/runner/opencode"
)

// aiService is who answers OpenCode, and with which model. The owner of the computer chooses both here. The server
// never gets the address, and hears the name of the model only from a run that used it.
type aiService struct {
	Address string `json:"address"`
	Model   string `json:"model"`
}

func (r *Runner) openCodeAIPath() string { return filepath.Join(r.store.folder, "opencode.json") }

// openCodeAI returns what the owner chose, or nothing. It's read anew each time, because another window can change it
// while this computer is online. It's also checked anew, because somebody could have changed the file by hand.
func (r *Runner) openCodeAI() (aiService, error) {
	text, err := os.ReadFile(r.openCodeAIPath())
	if errors.Is(err, fs.ErrNotExist) {
		return aiService{}, nil
	}
	var now aiService
	if err == nil {
		err = json.Unmarshal(text, &now)
	}
	if err == nil {
		var choice opencode.Choice
		choice, err = r.openCode(now).Check()
		now.Address = choice.Address
	}
	if err != nil {
		return aiService{}, fmt.Errorf("the AI service for OpenCode can't be read: %w. Choose it again with: workbench-runner opencode <address> <model>", err)
	}
	return now, nil
}

// ShowOpenCodeAI says who answers OpenCode on this computer.
func (r *Runner) ShowOpenCodeAI(ctx context.Context) error {
	now, err := r.openCodeAI()
	if err != nil {
		return err
	}
	if now == (aiService{}) {
		r.say("No AI service is chosen for OpenCode, so agents can't work with it here.\n\n" +
			"To choose one that runs on this computer, name its address and a model:\nworkbench-runner opencode http://127.0.0.1:11434/v1 <model>\n\n" +
			"For a model of OpenAI or Google, first enter your own key: workbench-runner opencode key openai, or google\n")
		return nil
	}
	r.say("OpenCode asks the model %s at %s.\n", now.Model, now.Address)
	if company := r.openCode(now).Company(); company != "" {
		if _, err := r.keyOf(ctx, company); err != nil {
			r.say("%s.\n", Sentence(err))
		}
	}
	return nil
}

// ChooseOpenCodeAI saves who answers OpenCode, after a yes.
func (r *Runner) ChooseOpenCodeAI(ctx context.Context, address, model string) error {
	choice, err := r.openCode(aiService{address, model}).Check()
	if err != nil {
		return err
	}
	address = choice.Address
	about := "- Everything that an agent with OpenCode reads goes to this program. It can pass it on, so choose only one that you trust.\n" +
		"- It gets no key from us, and we count its answers as free.\n"
	if choice.Company != "" {
		if _, err := r.keyOf(ctx, choice.Company); err != nil {
			return err
		}
		name, _, _ := apikey.NameOf(choice.Company)
		const million = 1_000_000 // tokens
		about = fmt.Sprintf("- Everything that an agent with OpenCode reads goes to %s.\n"+
			"- Every run costs money on your key of %s. By our list, a million tokens cost US%s to read and US%s to write.\n- %s\n",
			name, name, (choice.Price.Input * million).Down(), (choice.Price.Output * million).Down(), openCodeCostRisk)
	}
	r.say("Address  %s\nModel    %s\n\n%s- It counts for all projects where you allow OpenCode, from the next run on.\n\n", address, model, about)
	if !openWindow(r.in, r.out).isYes(ctx, "Use this AI service for OpenCode?") {
		r.say("\n")
		return errors.New("nothing was changed")
	}
	text, err := json.Marshal(aiService{address, model})
	if err != nil {
		return err
	}
	unlock, err := r.store.lockFolders(ctx) // also makes the folder
	if err != nil {
		return err
	}
	defer unlock()
	if err := replaceFile(r.openCodeAIPath(), text); err != nil {
		return err
	}
	r.say("\nSaved. For each project, allow OpenCode with: workbench-runner rules <project> --change\n" +
		"If this computer is online, click Check again on the Computers page, so that your workspace knows it.\n")
	return nil
}

// openCodeAsks is the company that gets what an agent with OpenCode reads, or nothing.
func (r *Runner) openCodeAsks() string {
	now, err := r.openCodeAI()
	if err != nil {
		return ""
	}
	name, _, _ := apikey.NameOf(r.openCode(now).Company())
	return name
}

// ForgetOpenCodeAI takes the choice back.
func (r *Runner) ForgetOpenCodeAI(ctx context.Context) error {
	unlock, err := r.store.lockFolders(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.Remove(r.openCodeAIPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	r.say("Agents can't start with OpenCode on this computer any more. A run that already works goes on.\n")
	return nil
}

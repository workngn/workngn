package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"workbench/internal/prices"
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
	if err != nil {
		return aiService{}, err
	}
	var now aiService
	err = json.Unmarshal(text, &now)
	if err == nil {
		var choice opencode.Choice
		choice, err = r.openCode(now).Check()
		now.Address = choice.Address
	}
	if err != nil {
		return aiService{}, fmt.Errorf("the AI service for OpenCode can't be read. Choose it again with: %s opencode <address> <model>", ProgramName())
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
		r.say("No AI service is chosen for OpenCode, so agents can't work with it here.\n\n"+
			"To choose one that runs on this computer, name its address and a model:\n%s opencode http://127.0.0.1:11434/v1 <model>\n\n"+
			"For a model of OpenAI or Google, first enter your own key: %s opencode key openai, or google\n", ProgramName(), ProgramName())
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

// checkOpenCodeAI says how an AI service would be saved, and what a yes to it means. The terminal and the app both use
// it. A company counts only if its key is on this computer.
func (r *Runner) checkOpenCodeAI(ctx context.Context, wish aiService) (chosen aiService, company prices.Company, risks []string, err error) {
	choice, err := r.openCode(wish).Check()
	if err != nil {
		return aiService{}, "", nil, err
	}
	risks = []string{
		"Everything that an agent with OpenCode reads goes to this program. It can pass it on, so choose only one that you trust.",
		"It gets no key from us, and we count its answers as free.",
	}
	if choice.Company != "" {
		if _, err := r.keyOf(ctx, choice.Company); err != nil {
			return aiService{}, "", nil, err
		}
		name, _, _ := apikey.NameOf(choice.Company)
		const million = 1_000_000 // tokens
		risks = []string{
			fmt.Sprintf("Everything that an agent with OpenCode reads goes to %s.", name),
			fmt.Sprintf("Every run costs money on your key of %s. By our list, a million tokens cost US%s to read and US%s to write.",
				name, (choice.Price.Input * million).Down(), (choice.Price.Output * million).Down()),
			openCodeCostRisk,
		}
	}
	risks = append(risks, "It counts for all projects where you allow OpenCode, from the next run on.")
	return aiService{choice.Address, wish.Model}, choice.Company, risks, nil
}

// answers says if a program listens at the address. Nothing is sent to it. Only for a program on this
// computer, whose checked address always has a port. A company is never tried.
func (service aiService) answers(ctx context.Context) bool {
	at, err := url.Parse(service.Address)
	if err != nil {
		return false
	}
	conn, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp", at.Host)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// ChooseOpenCodeAI saves who answers OpenCode, after a yes.
func (r *Runner) ChooseOpenCodeAI(ctx context.Context, address, model string) error {
	chosen, company, risks, err := r.checkOpenCodeAI(ctx, aiService{address, model})
	if err != nil {
		return err
	}
	r.say("Address  %s\nModel    %s\n\n- %s\n\n", chosen.Address, chosen.Model, strings.Join(risks, "\n- "))
	if company == "" && !chosen.answers(ctx) {
		r.say("Nothing answers at this address right now. You can still save it, and start the program later.\n\n")
	}
	w := openWindow(r.in, r.out)
	if !w.isYes(ctx, "Use this AI service for OpenCode?") {
		r.say("\n")
		return w.cancelled(errors.New("nothing was changed"))
	}
	if err := r.saveOpenCodeAI(ctx, chosen); err != nil {
		return err
	}
	r.say("\nSaved. For each project, allow OpenCode with: %s rules <project> --change\n", ProgramName())
	return nil
}

func (r *Runner) saveOpenCodeAI(ctx context.Context, chosen aiService) error {
	text, err := json.Marshal(chosen)
	if err != nil {
		return err
	}
	unlock, err := r.store.lockFolders(ctx) // also makes the folder
	if err != nil {
		return err
	}
	defer unlock()
	return replaceFile(r.openCodeAIPath(), text)
}

// openCodeAIForApp lets the person choose in the app. It checks what they typed as the terminal does, and saves it
// only after a yes to the question, which shows the checked address and the risks.
func (r *Runner) openCodeAIForApp(ctx context.Context) error {
	now, _ := r.openCodeAI() // one that can't be read is chosen anew
	kind, message := "service", fields{"address": now.Address, "model": now.Model}
	for {
		r.app.askingService <- struct{}{}
		r.tell(kind, message)
		var wish aiService
		select {
		case <-ctx.Done():
			return ending{"refused", "nothing was changed"}
		case wish = <-r.app.service:
		}
		chosen, company, risks, err := r.checkOpenCodeAI(ctx, aiService{strings.TrimSpace(wish.Address), strings.TrimSpace(wish.Model)})
		if err != nil {
			kind, message = "serviceAgain", fields{"text": Sentence(err)}
			var missing noCompanyKey
			if errors.As(err, &missing) && r.otherKeys != nil {
				name, _, _ := apikey.NameOf(missing.of)
				message = fields{"text": "There is no API key of " + name + " on this computer yet. Add it first. What you typed here stays.", "company": missing.of}
			}
			continue
		}
		question := fields{"address": chosen.Address, "model": chosen.Model, "risks": risks}
		if company == "" {
			question["answers"] = chosen.answers(ctx)
		}
		if r.askApp(ctx, "serviceQuestion", question) {
			if err := r.saveOpenCodeAI(ctx, chosen); err != nil {
				return err
			}
			r.app.but = "Allow OpenCode in the rules of each project where agents may use it."
			return nil
		}
		if ctx.Err() != nil {
			return ending{"refused", "nothing was changed"}
		}
		kind, message = "serviceAgain", fields{"text": ""}
	}
}

// openCodeForApp is what the app shows about the choice.
func (r *Runner) openCodeForApp(ctx context.Context) fields {
	now, err := r.openCodeAI()
	state := "chosen"
	if err != nil {
		state = "unreadable"
	} else if now == (aiService{}) {
		state = "none"
	} else if !r.hasKeyFor(ctx, now) {
		state = "noKey"
	}
	return fields{"state": state, "address": now.Address, "model": now.Model}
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
	const after = "Agents can't start with OpenCode on this computer any more. A run that already works goes on."
	r.say("%s\n", after)
	if r.app != nil {
		r.app.but = after
	}
	return nil
}

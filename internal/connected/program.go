package connected

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"workbench/internal/known"
	"workbench/internal/secrets"
)

// Program is how a service knows us, if somebody registered us there by hand. Its secret counts as a key: it goes
// only to the service that the owner entered it for, also if the tool names another one later.
type Program struct {
	Service string // as the service calls itself, such as https://sign-in.example.com
	ID      string
	Secret  secrets.Text // empty if the service gave none

	ReturnTo string // where the service sends people back to. Whoever registers us there enters it
}

var (
	ErrInvalidProgram = errors.New("the client ID or its secret is too short or too long, or has spaces")
	ErrProgramShown   = errors.New("the secret is also in something that people see")
)

// sealedProgram is what we encrypt. Program itself never writes its secret.
type sealedProgram struct{ Service, ID, Secret string }

func placeOfProgram(workspaceID string, tool Tool) secrets.Place {
	return secrets.At("program at a connected tool", workspaceID, tool.ID, tool.Address)
}

func (s *Service) sealProgram(workspaceID string, tool Tool, program Program) ([]byte, error) {
	text, err := json.Marshal(sealedProgram{program.Service, program.ID, program.Secret.Reveal()})
	if err != nil {
		return nil, err
	}
	return s.box.Seal(placeOfProgram(workspaceID, tool), secrets.NewText(string(text)))
}

// openProgram returns nil if there is none, or if SECRETS_KEY has changed. Then somebody enters it again.
func (s *Service) openProgram(workspaceID string, tool Tool, sealed []byte) *Program {
	if sealed == nil {
		return nil
	}
	text, err := s.box.Open(placeOfProgram(workspaceID, tool), sealed)
	if err != nil {
		return nil
	}
	var got sealedProgram
	if json.Unmarshal([]byte(text.Reveal()), &got) != nil {
		return nil
	}
	return &Program{got.Service, got.ID, secrets.NewText(got.Secret), s.ReturnTo()}
}

// cleanProgram checks what an owner entered. The secret must not be in anything that people see.
func cleanProgram(entered Program, tool Tool) (Program, error) {
	entered.ID = strings.TrimSpace(entered.ID)
	secret := strings.TrimSpace(entered.Secret.Reveal())
	entered.Secret = secrets.NewText(secret)
	// The hider can't find a shorter secret.
	if !isVisible(entered.ID, 1, 2000) || secret != "" && !isVisible(secret, 8, 2000) {
		return Program{}, ErrInvalidProgram
	}
	if secret != "" {
		for _, text := range []string{entered.ID, entered.Service, tool.Name, tool.Address} {
			if found, _ := known.New(secret).In(strings.NewReader(text)); found {
				return Program{}, ErrProgramShown
			}
		}
	}
	return entered, nil
}

// methodOf chooses how to show a secret to a service.
func methodOf(secret string, at service) string {
	switch {
	case secret == "":
		return "none"
	case len(at.Methods) == 0 || slices.Contains(at.Methods, "client_secret_basic") || !slices.Contains(at.Methods, "client_secret_post"):
		return "client_secret_basic" // the usual one
	}
	return "client_secret_post"
}

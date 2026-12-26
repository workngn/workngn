package ai

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

// Kind is one kind of help. Each has its own switch, service and model, and is off until an owner
// turns it on.
type Kind string

const (
	Summaries Kind = "summaries"
	Drafts    Kind = "drafts"
)

// ErrOff means that no owner turned this kind of help on.
var ErrOff = errors.New("this kind of AI help is off")

// One names one answer, for the people who wait for it.
func (k Kind) One() string {
	if k == Drafts {
		return "draft"
	}
	return "summary"
}

// many names the help itself, inside a sentence.
func (k Kind) many() string {
	if k == Drafts {
		return "ticket drafts"
	}
	return "summaries"
}

// notice says in #general what can now be sent, and to whom.
func (k Kind) notice(service string) string {
	if k == Drafts {
		return "ticket drafts. When someone asks for a draft from a thread in a public channel, the thread's text, the names of its writers and of attached files, and the names of the project's labels now go to " + service + "."
	}
	return "summaries. When someone asks for a summary of a thread or of new messages in a public channel, their text and the names of their writers and of attached files now go to " + service + "."
}

// noticeHere says the same in a private channel, to the people in it.
func (k Kind) noticeHere(service string) string {
	if k == Drafts {
		return "When someone here asks for a ticket draft, the thread's text, the names of its writers and of attached files, and the names of the project's labels go to " + service + "."
	}
	return "When someone here asks for a summary, the text of a thread or of new messages, and the names of their writers and of attached files go to " + service + "."
}

// Chosen is the service and the model that owners chose for a kind of help.
type Chosen struct {
	Service Service
	Model   string
}

// Chosen returns nil if this kind of help is off. Every member may know, because their text can be sent there.
func (s *Services) Chosen(ctx context.Context, workspace workspaces.Workspace, kind Kind) (use *Chosen, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		found, model, err := s.chosen(ctx, tx, workspace.ID, kind)
		if errors.Is(err, ErrOff) {
			return nil
		}
		use = &Chosen{Service: found.Service, Model: model}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the service for AI %s: %w", kind, err)
	}
	return use, nil
}

// chosen reads the service first and the model after it. If someone changes both in between,
// they don't belong together any more, and then this kind of help counts as off for this moment.
func (s *Services) chosen(ctx context.Context, tx pgx.Tx, workspaceID string, kind Kind) (service stored, model string, err error) {
	rows, _ := tx.Query(ctx, selectServices+" AND s.id = (SELECT service_id FROM ai_uses WHERE workspace_id = $1 AND kind = $2)", workspaceID, kind) // CollectExactlyOneRow reports the error
	service, err = pgx.CollectExactlyOneRow(rows, s.scan(workspaceID))
	if err == nil {
		err = tx.QueryRow(ctx, "SELECT model FROM ai_uses WHERE workspace_id = $1 AND kind = $2 AND service_id = $3", workspaceID, kind, service.ID).Scan(&model)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return stored{}, "", ErrOff
	}
	return service, model, err
}

// TurnOn lets everyone in the workspace ask for this kind of help, or changes the service or the
// model. A notice in #general says which company can now get text, because it concerns everyone who
// writes, not only those who ask.
func (s *Services) TurnOn(ctx context.Context, workspace workspaces.Workspace, userID string, kind Kind, serviceID, model string) error {
	if !modelName.MatchString(model) {
		return ErrInvalidModel
	}
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		general, err := channels.General(ctx, tx, workspace.ID)
		if err != nil {
			return err
		}
		place, err := messages.LockPlace(ctx, tx, workspace.ID, general, userID, "") // before the services
		if err != nil {
			return err
		}
		if err := lock(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		service, err := s.find(ctx, tx, workspace.ID, serviceID)
		if err != nil {
			return err
		}
		key, err := s.settings.Secrets.Open(placeOf(workspace.ID, service.Service), service.sealed)
		if err != nil {
			return err
		}
		if repeatsKey(key, secretPiece)(model) { // it would be stored and shown
			return ErrInvalidModel
		}
		if _, err := s.priceOf(ctx, tx, service.Service, model, s.settings.Now()); err != nil {
			return err
		}
		before, oldModel, err := s.chosen(ctx, tx, workspace.ID, kind)
		wasOff := errors.Is(err, ErrOff)
		if err != nil && !wasOff {
			return err
		}
		if before.ID == service.ID && oldModel == model {
			return nil
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ai_uses (workspace_id, kind, service_id, model) VALUES ($1, $2, $3, $4)
			ON CONFLICT (workspace_id, kind) DO UPDATE SET service_id = $3, model = $4`, workspace.ID, kind, service.ID, model); err != nil {
			return err
		}
		if before.ID != service.ID {
			// Nobody there agreed to this service.
			if err := endInChannels(ctx, tx, workspace.ID, userID, ending{kind: kind}, func(person, help string) string {
				return person + " chose another AI service for " + help + ". So they are off in this private channel until someone here turns them on again."
			}); err != nil {
				return err
			}
			person, err := nameOf(ctx, tx, userID)
			if err != nil {
				return err
			}
			did := "turned on"
			if !wasOff {
				did = "changed the service for"
			}
			if _, err := place.PostNotice(ctx, fmt.Sprintf("%s %s AI %s", person, did, kind.notice(service.Name()))); err != nil {
				return err
			}
		}
		return record(ctx, tx, workspace.ID)
	})
	if err != nil {
		return fmt.Errorf("turn on AI %s: %w", kind, err)
	}
	return nil
}

// generalPlace is where everyone hears that AI help went off. Get it before endInChannels, which posts
// notices of its own. Unlike in TurnOn, it doesn't wait for a text from #general that is about to go out:
// turning off comes first.
func generalPlace(ctx context.Context, tx pgx.Tx, workspaceID, userID string) (messages.Place, error) {
	general, err := channels.General(ctx, tx, workspaceID)
	if err != nil {
		return messages.Place{}, err
	}
	place, _, err := messages.LockHidden(ctx, tx, workspaceID, general, userID) // it's never archived
	return place, err
}

// endUses turns off every kind of help that uses a service, and returns those that were on.
func endUses(ctx context.Context, tx pgx.Tx, serviceID string) ([]Kind, error) {
	rows, _ := tx.Query(ctx, "DELETE FROM ai_uses WHERE service_id = $1 RETURNING kind", serviceID) // CollectRows reports the error
	return pgx.CollectRows(rows, pgx.RowTo[Kind])
}

// sayOff tells everyone in #general that AI help went off, because the last notice there still says that
// text goes to a company. did is what the owner did, without their name. If nothing was on, nobody needs
// to hear it.
func sayOff(ctx context.Context, tx pgx.Tx, general messages.Place, userID, did string, ended []Kind) error {
	var help []string
	for _, kind := range kinds {
		if slices.Contains(ended, kind) {
			help = append(help, kind.many())
		}
	}
	if len(help) == 0 {
		return nil
	}
	person, err := nameOf(ctx, tx, userID)
	if err != nil {
		return err
	}
	_, err = general.PostNotice(ctx, fmt.Sprintf("%s %s Nothing more is sent to an AI service for %s.", person, did, strings.Join(help, " or ")))
	return err
}

// TurnOff also succeeds if it was already off.
func (s *Services) TurnOff(ctx context.Context, workspace workspaces.Workspace, userID string, kind Kind) error {
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		done, err := tx.Exec(ctx, "DELETE FROM ai_uses WHERE workspace_id = $1 AND kind = $2", workspace.ID, kind)
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		general, err := generalPlace(ctx, tx, workspace.ID, userID)
		if err != nil {
			return err
		}
		if err := endInChannels(ctx, tx, workspace.ID, userID, ending{kind: kind}, func(person, help string) string {
			return person + " turned off AI " + help + " in the whole workspace, so also in this private channel."
		}); err != nil {
			return err
		}
		if err := sayOff(ctx, tx, general, userID, "turned off AI "+kind.many()+".", []Kind{kind}); err != nil {
			return err
		}
		return record(ctx, tx, workspace.ID)
	})
	if err != nil {
		return fmt.Errorf("turn off AI %s: %w", kind, err)
	}
	return nil
}

package connected

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"workbench/internal/secrets"
	"workbench/internal/workspaces"
)

// Who begins a sign-in in the desktop app signs in at the service with their own browser. That browser proves nothing:
// somebody could have sent the address to another person, whose account would then be connected. So it only gets a
// word for the app on its own computer. The app finishes the sign-in with this word, its session and its cookie. On
// another person's computer, the word reaches an app that didn't begin anything, or none.

// Apps are the first parts of the links that open the desktop app.
var Apps = []string{"workngn", "workngn-beta", "workngn-canary"}

var ErrUnknownApp = errors.New("no app has such links")

// Handover is what a browser gives to the app on its computer.
type Handover struct{ App, WorkspaceID, ToolID, Word string }

func (Handover) String() string { return "[hidden]" }

// answered is what a service said. Return itself also has what only the browser knows.
type answered struct {
	Code    string
	Issuer  *string
	Refused bool
}

func placeOfAnswer(workspaceID, toolID, userID string) secrets.Place {
	return secrets.At("answer for a sign-in at a connected tool", workspaceID, toolID, userID)
}

// KeepForApp keeps the answer that a browser brings for the app, once. ok is false if the sign-in began in a browser,
// or isn't known. With ErrSignInUnknown, it began in the app, but isn't open any more.
func (s *Service) KeepForApp(ctx context.Context, back Return) (to Handover, ok bool, err error) {
	var userID string
	var open bool
	err = s.db.QueryRow(ctx, `
		SELECT app, workspace_id::text, tool_id::text, user_id::text, expires_at > now() AND handover_hash IS NULL
		FROM tool_sign_ins WHERE state_hash = $1 AND app <> ''`, hashOf(back.State)).
		Scan(&to.App, &to.WorkspaceID, &to.ToolID, &userID, &open)
	if errors.Is(err, pgx.ErrNoRows) {
		return Handover{}, false, nil
	}
	if err != nil {
		return Handover{}, false, fmt.Errorf("keep an answer for the app: %w", err)
	}
	if !open {
		return Handover{}, true, ErrSignInUnknown
	}
	if len(back.Code) > maxCode {
		back.Code = "" // fails later, like none
	}
	text, err := json.Marshal(answered{back.Code, back.Issuer, back.Refused})
	if err != nil {
		return Handover{}, true, err
	}
	sealed, err := s.box.Seal(placeOfAnswer(to.WorkspaceID, to.ToolID, userID), secrets.NewText(string(text)))
	if err != nil {
		return Handover{}, true, err
	}
	to.Word = rand.Text() + rand.Text()
	saved, err := s.db.Exec(ctx, `
		UPDATE tool_sign_ins SET handover_hash = $2, answer = $3
		WHERE state_hash = $1 AND app <> '' AND handover_hash IS NULL AND expires_at > now()`, hashOf(back.State), hashOf(to.Word), sealed)
	if err != nil {
		return Handover{}, true, fmt.Errorf("keep an answer for the app: %w", err)
	}
	if saved.RowsAffected() == 0 { // the same address was opened twice at once
		return Handover{}, true, ErrSignInUnknown
	}
	return to, true, nil
}

// FinishInApp is for the app that began a sign-in, with the word that the browser gave it. Whoever has a wrong word
// ends nothing, because any website can open the app with one.
func (s *Service) FinishInApp(ctx context.Context, workspace workspaces.Workspace, userID, toolID, word, browser string) (Outcome, error) {
	if workspace.Role != workspaces.Owner {
		return "", workspaces.ErrOwnersOnly
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		_, err := s.find(ctx, tx, workspace.ID, toolID)
		return err
	})
	if err != nil {
		return "", fmt.Errorf("finish a sign-in in the app: %w", err)
	}
	var kept keptSignIn
	var sealed []byte
	err = s.db.QueryRow(ctx, `
		DELETE FROM tool_sign_ins WHERE handover_hash = $1 AND workspace_id = $2 AND tool_id = $3
		RETURNING `+keptColumns+`, answer`, hashOf(word), workspace.ID, toolID).Scan(append(kept.fields(), &sealed)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrSignInUnknown
	}
	if err != nil {
		return "", fmt.Errorf("finish a sign-in in the app: %w", err)
	}
	if !kept.belongsTo(userID, browser) {
		return "", ErrSignInUnknown
	}
	text, err := s.box.Open(placeOfAnswer(workspace.ID, toolID, userID), sealed)
	if err != nil {
		return "", fmt.Errorf("finish a sign-in in the app: %w", err)
	}
	var said answered
	if json.Unmarshal([]byte(text.Reveal()), &said) != nil {
		return "", errors.New("finish a sign-in in the app: the answer can't be read")
	}
	return s.finish(ctx, userID, kept, Return{Code: said.Code, Issuer: said.Issuer, Refused: said.Refused})
}

func knownApp(app string) bool { return app == "" || slices.Contains(Apps, app) }

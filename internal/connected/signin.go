package connected

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/secrets"
	"workbench/internal/workspaces"
)

var (
	ErrOtherAddress  = errors.New("a service can only send people back to the address in PUBLIC_URL")
	ErrNotEncrypted  = errors.New("a service only sends people back over HTTPS")
	ErrSignInUnknown = errors.New("this sign-in isn't open, or belongs to someone else")
)

const (
	signInTime = 10 * time.Minute // to sign in at the service
	renewLimit = 8 * time.Second  // for one renewal. A server that stops waits 10 seconds for it
	renewLease = 30 * time.Second // after that, whoever renews an access is gone
	renewWait  = 20 * time.Second // for someone else who renews it
	maxCode    = 8000
	earlier    = time.Minute // so long before its end, an access is renewed
)

// SignInError says why nobody can sign in at a tool now.
type SignInError struct {
	Problem Problem
	Tool    string
}

func (e SignInError) Error() string { return "sign in at a tool: " + string(e.Problem) }

// SetUpSignIn says where people open the page. Services send them back there.
func (s *Service) SetUpSignIn(address string) { s.home = homeAt(address) }

// ReturnTo is where a service sends people back to.
func (s *Service) ReturnTo() string { return s.home.address + callbackPath }

// Home is that address.
func (s *Service) Home() string { return s.home.address }

// Describe returns what services may read about us, and whether they can.
func (s *Service) Describe() (Description, bool) {
	us := s.home.describe()
	us.ID = s.home.address + documentPath
	return us, s.home.public
}

func (t *talk) offersSignIn(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, t.limit)
	defer cancel()
	_, problem := t.describe(ctx)
	return problem == Works
}

// begun is what we need when a person comes back.
type begun struct {
	Grant   grant // without an access
	Issuer  string
	SaysWho bool   // the service always says who it is
	Proof   string // only whoever has it can use the service's answer
}

// Begun is a sign-in that has just begun.
type Begun struct {
	Address string // where the person signs in
	State   string // the service sends it back
	Browser string // only the browser that began it has this one
	Length  time.Duration

	// Set instead of all others if this service only lets in programs that somebody registered there.
	Unknown string
}

func (Begun) String() string { return "[hidden]" }

func placeOfSignIn(workspaceID, toolID, userID string) secrets.Place {
	return secrets.At("begun sign-in at a connected tool", workspaceID, toolID, userID)
}

func hashOf(text string) []byte {
	hash := sha256.Sum256([]byte(text))
	return hash[:]
}

// StartSignIn finds out where to sign in at a tool. from is the address at which the person has the page open. At
// another one, their browser wouldn't be recognized when it comes back. entered is how the service knows us, or nil
// for what we have already. app says which desktop app the person has open, or is empty in a browser.
func (s *Service) StartSignIn(ctx context.Context, workspace workspaces.Workspace, userID, toolID, from, app string, entered *Program) (Begun, error) {
	if workspace.Role != workspaces.Owner {
		return Begun{}, workspaces.ErrOwnersOnly
	}
	if err := s.SecretsProblem(); err != nil {
		return Begun{}, err
	}
	done, err := s.checks.Take(workspace.ID, userID)
	if err != nil {
		return Begun{}, err
	}
	defer done()
	var before stored
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) (err error) {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		before, err = s.find(ctx, tx, workspace.ID, toolID)
		return err
	})
	if err != nil {
		return Begun{}, fmt.Errorf("begin a sign-in: %w", err)
	}
	if from != s.home.address {
		return Begun{}, ErrOtherAddress
	}
	if !s.home.safe {
		return Begun{}, ErrNotEncrypted
	}
	if !knownApp(app) {
		return Begun{}, ErrUnknownApp
	}
	program := before.Program
	if entered != nil {
		clean, err := cleanProgram(*entered, before.Tool)
		if err != nil {
			return Begun{}, err
		}
		program = &clean
	}
	asking, cancel := context.WithTimeout(ctx, s.client.limit)
	defer cancel()
	defer context.AfterFunc(s.running, cancel)()
	open, now, problem := s.client.begin(asking, target{address: before.Address}, s.home, program, entered != nil)
	if s.running.Err() != nil {
		return Begun{}, ErrStopping
	}
	if err := ctx.Err(); err != nil {
		return Begun{}, err
	}
	if problem == NotKnownThere {
		return now, nil // nothing was saved or sent there
	}
	if problem != Works {
		return Begun{}, SignInError{problem, before.Name}
	}
	var sealedProgram []byte
	if entered != nil {
		if sealedProgram, err = s.sealProgram(workspace.ID, before.Tool, *program); err != nil {
			return Begun{}, err
		}
	}
	text, err := json.Marshal(open)
	if err != nil {
		return Begun{}, err
	}
	sealed, err := s.box.Seal(placeOfSignIn(workspace.ID, before.ID, userID), secrets.NewText(string(text)))
	if err != nil {
		return Begun{}, err
	}
	err = s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		if _, err := s.find(ctx, tx, workspace.ID, before.ID); err != nil {
			return err
		}
		if entered != nil {
			saved, err := tx.Exec(ctx, "UPDATE connected_tools SET sealed_program = $1 WHERE id = $2 AND key_id = $3", sealedProgram, before.ID, before.keyID)
			if err != nil {
				return err
			}
			if saved.RowsAffected() == 0 { // somebody entered a key meanwhile, and that deletes the program
				return ErrKeyChanged
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO tool_sign_ins (state_hash, browser_hash, workspace_id, tool_id, user_id, key_id, sealed, expires_at, app)
			VALUES ($1, $2, $3, $4, $5, $6, $7, now() + make_interval(secs => $8), $9)
			ON CONFLICT (tool_id, user_id) DO UPDATE SET state_hash = excluded.state_hash, browser_hash = excluded.browser_hash,
				key_id = excluded.key_id, sealed = excluded.sealed, expires_at = excluded.expires_at,
				app = excluded.app, handover_hash = NULL, answer = NULL`,
			hashOf(now.State), hashOf(now.Browser), workspace.ID, before.ID, userID, before.keyID, sealed, signInTime.Seconds(), app)
		if err != nil || entered == nil {
			return err
		}
		return record(ctx, tx, workspace.ID) // other pages show it too
	})
	if err != nil {
		return Begun{}, fmt.Errorf("begin a sign-in: %w", err)
	}
	return now, nil
}

// begin asks the tool and its service everything that a sign-in needs. fresh says that somebody has just entered the
// program. If the tool names another service by now, the program doesn't go there, and the person has to look again.
func (c client) begin(ctx context.Context, tool target, h home, program *Program, fresh bool) (open begun, now Begun, problem Problem) {
	t := c.talkTo(tool)
	// Without a key. The tool refuses that, and says what it wants. Some show their actions to everybody.
	if _, _, problem := t.list(ctx); problem != KeyRefused && !t.reached.IsValid() {
		return begun{}, Begun{}, problem
	}
	about, problem := t.describe(ctx)
	if problem != Works {
		return begun{}, Begun{}, problem
	}
	at, problem := c.serviceAt(ctx, about.Services[0], t.local())
	if problem != Works {
		return begun{}, Begun{}, problem
	}
	if fresh && program.Service != at.Issuer {
		return begun{}, Begun{Unknown: at.Issuer}, NotKnownThere
	}
	open = begun{Issuer: at.Issuer, SaysWho: at.SaysWho, Proof: rand.Text() + rand.Text()}
	open.Grant = grant{TokenAt: at.Token, RevokeAt: at.Revoke, Resource: about.Name, Local: t.local()}
	if open.Grant.Client, open.Grant.Secret, open.Grant.SecretIn, problem = c.introduce(ctx, at, h, t.local(), program); problem != Works {
		return begun{}, Begun{Unknown: at.Issuer}, problem
	}
	now = Begun{State: rand.Text() + rand.Text(), Browser: rand.Text() + rand.Text(), Length: signInTime}
	address, _ := c.good(at.Authorize, t.local()) // serviceAt has checked it
	ask := address.Query()
	for name, value := range map[string]string{
		"response_type": "code", "client_id": open.Grant.Client, "redirect_uri": h.address + callbackPath, "state": now.State,
		"code_challenge": base64.RawURLEncoding.EncodeToString(hashOf(open.Proof)), "code_challenge_method": "S256", "resource": about.Name,
	} {
		ask.Set(name, value)
	}
	if scope := scopesFor(t.challenged("scope"), about, at); scope != "" {
		ask.Set("scope", scope)
	}
	address.RawQuery = ask.Encode()
	now.Address = address.String()
	return open, now, Works
}

// Return is what a browser brings back from a service.
type Return struct {
	State, Code string
	Issuer      *string // nil if the service didn't say who it is
	Refused     bool    // there is an error instead of a code
	Browser     string  // from the cookie
}

// Outcome says how a sign-in ended, for the page.
type Outcome string

const (
	OutcomeDone    Outcome = "done"
	OutcomeRefused Outcome = "refused" // the person or the service said no
	OutcomeFailed  Outcome = "failed"
	OutcomeChanged Outcome = "changed" // someone else changed or removed the tool meanwhile
)

// FinishSignIn is for a person who comes back from a service. Whatever happens, that sign-in is over then. With
// ErrSignInUnknown, nothing can be said about it, not even in which workspace it was.
func (s *Service) FinishSignIn(ctx context.Context, userID string, back Return) (workspaceID, toolID string, outcome Outcome, err error) {
	var kept keptSignIn
	err = s.db.QueryRow(ctx, "DELETE FROM tool_sign_ins WHERE state_hash = $1 AND app = '' RETURNING "+keptColumns, hashOf(back.State)).Scan(kept.fields()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", ErrSignInUnknown
	}
	if err != nil {
		return "", "", "", fmt.Errorf("finish a sign-in: %w", err)
	}
	if !kept.belongsTo(userID, back.Browser) {
		return "", "", "", ErrSignInUnknown
	}
	outcome, err = s.finish(ctx, userID, kept, back)
	if err != nil {
		return "", "", "", err
	}
	return kept.workspaceID, kept.toolID, outcome, nil
}

// keptSignIn is a line of a sign-in that was taken out to finish it.
type keptSignIn struct {
	browser, sealed                   []byte
	workspaceID, toolID, owner, keyID string
	fresh                             bool
}

const keptColumns = "browser_hash, workspace_id::text, tool_id::text, user_id::text, key_id::text, sealed, expires_at > now()"

func (k *keptSignIn) fields() []any {
	return []any{&k.browser, &k.workspaceID, &k.toolID, &k.owner, &k.keyID, &k.sealed, &k.fresh}
}

// belongsTo says whether this person began it here, a short time ago.
func (k *keptSignIn) belongsTo(userID, browser string) bool {
	return k.fresh && k.owner == userID && subtle.ConstantTimeCompare(k.browser, hashOf(browser)) == 1
}

// finish exchanges what the service said for an access. The caller has made sure that the person began this.
func (s *Service) finish(ctx context.Context, userID string, kept keptSignIn, back Return) (Outcome, error) {
	workspaceID, toolID := kept.workspaceID, kept.toolID
	text, err := s.box.Open(placeOfSignIn(workspaceID, toolID, userID), kept.sealed)
	if err != nil {
		return "", fmt.Errorf("finish a sign-in: %w", err)
	}
	var open begun
	if err := json.Unmarshal([]byte(text.Reveal()), &open); err != nil {
		return "", errors.New("finish a sign-in: what was kept for it can't be read")
	}
	switch {
	// An answer from another service. Not even its error counts.
	case back.Issuer != nil && *back.Issuer != open.Issuer, back.Issuer == nil && open.SaysWho:
		return OutcomeFailed, nil
	case back.Refused:
		return OutcomeRefused, nil
	case back.Code == "" || len(back.Code) > maxCode:
		return OutcomeFailed, nil
	}
	// The browser may hang up, but then an access would be lost that nobody can end.
	working, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.client.limit)
	defer cancel()
	got, problem := s.client.tokens(working, open.Grant, url.Values{
		"grant_type": {"authorization_code"}, "code": {back.Code}, "redirect_uri": {s.home.address + callbackPath}, "code_verifier": {open.Proof},
	})
	if problem != Works {
		return OutcomeFailed, nil
	}
	var before stored
	_, err = s.change(working, workspaceID, userID, func(tx pgx.Tx) (string, error) {
		now, err := s.find(working, tx, workspaceID, toolID)
		if err != nil {
			return "", err
		}
		if now.keyID != kept.keyID {
			return "", ErrKeyChanged
		}
		before = now
		now.SignedIn = true
		sealed, err := s.seal(workspaceID, now, got)
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(working, `
			UPDATE connected_tools SET header = '', has_key = true, signs_in = true, sealed_key = $1, key_id = uuidv7(), added_by = $2, added_at = now(),
				checked_at = NULL, problem = '', renewing = NULL, renewing_until = NULL
			WHERE id = $3`, sealed, userID, now.ID)
		return now.ID, err
	})
	if err != nil {
		s.background(func(ctx context.Context) { s.client.revoke(ctx, got) })
		if errors.Is(err, ErrKeyChanged) || errors.Is(err, ErrNotFound) {
			return OutcomeChanged, nil
		}
		if errors.Is(err, workspaces.ErrOwnersOnly) || errors.Is(err, workspaces.ErrNotFound) { // not an owner any more
			return "", ErrSignInUnknown
		}
		return "", fmt.Errorf("save a sign-in: %w", err)
	}
	// Some services end everything that one program has of a person. If it's the same one, that would end the new access.
	if old, err := s.open(workspaceID, before); err == nil && old.Client != got.Client {
		s.giveBack(workspaceID, before)
	}
	return OutcomeDone, nil
}

func (s *Service) seal(workspaceID string, tool stored, now grant) ([]byte, error) {
	text, err := json.Marshal(now)
	if err != nil {
		return nil, err
	}
	return s.box.Seal(placeOf(workspaceID, tool.Tool), secrets.NewText(string(text)))
}

var errNoGrant = errors.New("this tool has no sign-in")

func (s *Service) open(workspaceID string, tool stored) (now grant, err error) {
	if !tool.SignedIn {
		return grant{}, errNoGrant
	}
	text, err := s.box.Open(placeOf(workspaceID, tool.Tool), tool.sealed)
	if err != nil {
		return grant{}, err
	}
	if json.Unmarshal([]byte(text.Reveal()), &now) != nil {
		return grant{}, secrets.ErrCannotOpen // without the reason, which could hold a part of it
	}
	return now, nil
}

// giveBack ends the access of a sign-in at its service. The caller has deleted it here. Nobody waits for it, and if
// the service can't be reached, the person can still end it there.
func (s *Service) giveBack(workspaceID string, tool stored) {
	if old, err := s.open(workspaceID, tool); err == nil {
		s.background(func(ctx context.Context) { s.client.revoke(ctx, old) })
	}
}

func (s *Service) background(do func(ctx context.Context)) {
	ctx, cancel := context.WithTimeout(s.running, 20*time.Second)
	go func() {
		defer cancel()
		do(ctx)
	}()
}

// read returns a tool as it is now, also one that was removed while a run uses it.
func (s *Service) read(ctx context.Context, workspaceID, toolID string) (stored, error) {
	rows, _ := s.db.Query(ctx, selectTools+" AND t.id = $2", workspaceID, toolID) // CollectExactlyOneRow reports the error
	one, err := pgx.CollectExactlyOneRow(rows, s.scan(workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return stored{}, ErrNotFound
	}
	return one, err
}

// keyOf returns what a tool wants to see. For a sign-in that is the access, which this renews if it's about to end,
// or if the tool refused it: that one is given then.
func (s *Service) keyOf(ctx context.Context, workspaceID string, tool stored, refused string) (secrets.Text, Problem, error) {
	if !tool.SignedIn {
		key, err := s.box.Open(placeOf(workspaceID, tool.Tool), tool.sealed)
		return key, Works, err
	}
	for start := time.Now(); ; {
		if tool.Problem == SignInEnded {
			return secrets.Text{}, SignInEnded, nil
		}
		now, err := s.open(workspaceID, tool)
		if err != nil {
			return secrets.Text{}, "", err
		}
		left := time.Until(now.Expires)
		if now.Access != refused && (now.Expires.IsZero() || left > earlier || left > 0 && now.Renewal == "") {
			return secrets.NewText(now.Access), Works, nil
		}
		if now.Renewal == "" {
			return secrets.Text{}, SignInEnded, s.endSignIn(ctx, workspaceID, tool)
		}
		// Many services end the whole sign-in if the same renewal comes twice. So only one renews at a time, and only
		// what is in the table now. Everybody else waits for the result.
		var mine string
		err = s.db.QueryRow(ctx, `
			UPDATE connected_tools SET renewing = uuidv7(), renewing_until = clock_timestamp() + make_interval(secs => $4)
			WHERE id = $1 AND key_id = $2 AND sealed_key = $3 AND (renewing_until IS NULL OR renewing_until < clock_timestamp()) RETURNING renewing::text`,
			tool.ID, tool.keyID, tool.sealed, renewLease.Seconds()).Scan(&mine)
		if err == nil {
			return s.renew(ctx, workspaceID, tool, now, mine, now.Access != refused && left > 0)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return secrets.Text{}, "", fmt.Errorf("begin to renew an access: %w", err)
		}
		if time.Since(start) > renewWait {
			return secrets.Text{}, Busy, nil
		}
		select {
		case <-ctx.Done():
			return secrets.Text{}, "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		if tool, err = s.read(ctx, workspaceID, tool.ID); err != nil {
			return secrets.Text{}, "", err
		}
		if !tool.SignedIn {
			return secrets.Text{}, "", ErrKeyChanged
		}
	}
}

// renew asks the service for a new access and saves it. From the question on, only its answer may still work, so
// nothing that ends the caller's work ends this. usable says that the old access still works for a moment.
func (s *Service) renew(ctx context.Context, workspaceID string, tool stored, old grant, mine string, usable bool) (secrets.Text, Problem, error) {
	ctx = context.WithoutCancel(ctx)
	asking, cancel := context.WithTimeout(ctx, renewLimit)
	defer cancel()
	now, problem := s.client.renew(asking, old)
	if problem == SignInEnded {
		return secrets.Text{}, SignInEnded, s.endSignIn(ctx, workspaceID, tool)
	}
	saving, cancel := context.WithTimeout(ctx, renewLimit)
	defer cancel()
	if problem != Works {
		if _, err := s.db.Exec(saving, "UPDATE connected_tools SET renewing_until = NULL WHERE id = $1 AND renewing = $2", tool.ID, mine); err != nil {
			return secrets.Text{}, "", fmt.Errorf("end a renewal: %w", err)
		}
		if usable {
			return secrets.NewText(old.Access), Works, nil
		}
		return secrets.Text{}, problem, nil
	}
	sealed, err := s.seal(workspaceID, tool, now)
	if err != nil {
		return secrets.Text{}, "", err
	}
	var saved pgconn.CommandTag
	for range 3 { // without it, a person has to sign in again
		if saved, err = s.db.Exec(saving, "UPDATE connected_tools SET sealed_key = $3, renewing = NULL, renewing_until = NULL WHERE id = $1 AND renewing = $2",
			tool.ID, mine, sealed); err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		return secrets.Text{}, "", fmt.Errorf("save a renewed access: %w", err)
	}
	if saved.RowsAffected() == 0 { // the tool was removed, or has another key now
		s.background(func(ctx context.Context) { s.client.revoke(ctx, now) })
		return secrets.Text{}, "", ErrKeyChanged
	}
	return secrets.NewText(now.Access), Works, nil
}

// endSignIn notes that a sign-in doesn't work any more, unless there is a new one. Owners see it at once.
func (s *Service) endSignIn(ctx context.Context, workspaceID string, tool stored) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE connected_tools SET checked_at = now(), problem = $3, renewing = NULL, renewing_until = NULL WHERE id = $1 AND key_id = $2",
			tool.ID, tool.keyID, SignInEnded); err != nil {
			return err
		}
		return record(ctx, tx, workspaceID)
	})
	if err != nil {
		return fmt.Errorf("end a sign-in: %w", err)
	}
	return nil
}

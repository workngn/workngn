package httpapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/answers"
	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/files"
	"workbench/internal/messages"
	"workbench/internal/secrets"
	"workbench/internal/skills"
	"workbench/internal/workspaces"
)

const (
	// accountHeader says whose page a request comes from. See signedIn.
	accountHeader = "Workbench-Account"
	bodyLimit     = 64 * 1024 // bytes
)

// SignUp creates an account and signs the browser in.
func (s server) SignUp(w http.ResponseWriter, r *http.Request) {
	var body api.SignUpRequest
	if !readJSON(w, r, &body) {
		return
	}
	var account accounts.Account
	var code string
	var err error
	if invitation := body.Invitation; invitation != nil && *invitation != "" {
		account, code, err = s.signUpInvited(r.Context(), body, *invitation)
	} else {
		var setupCode string
		if body.SetupCode != nil {
			setupCode = *body.SetupCode
		}
		account, code, err = s.accounts.SignUpFirst(r.Context(), body.Name, body.Email, body.Password, setupCode)
	}
	if err != nil {
		writeProblem(w, err)
		return
	}
	if s.startSession(w, r, code) {
		writeAccount(w, http.StatusCreated, account)
	}
}

func (s server) signUpInvited(ctx context.Context, body api.SignUpRequest, invitation string) (accounts.Account, string, error) {
	// Refuse a bad link before the slow password hashing. Joining checks it again.
	if _, err := s.workspaces.LookUp(ctx, invitation); err != nil {
		return accounts.Account{}, "", err
	}
	var account accounts.Account
	var code string
	err := s.workspaces.JoinDuring(invitation, func(join workspaces.JoinFunc) (err error) {
		account, code, err = s.accounts.SignUpInvited(ctx, body.Name, body.Email, body.Password, join)
		return err
	})
	return account, code, err
}

// SignIn checks the password and signs the browser in.
func (s server) SignIn(w http.ResponseWriter, r *http.Request) {
	var body api.SignInRequest
	if !readJSON(w, r, &body) {
		return
	}
	account, code, err := s.accounts.SignIn(r.Context(), body.Email, body.Password, s.visitor(r))
	if err != nil {
		writeProblem(w, err)
		return
	}
	if s.startSession(w, r, code) {
		writeAccount(w, http.StatusOK, account)
	}
}

// SignOut ends the browser's session and removes its cookie. The page of someone who was signed in
// before can't sign out the person who is now. If nobody is signed in, there is nothing to protect.
func (s server) SignOut(w http.ResponseWriter, r *http.Request) {
	account, _, err := s.accounts.SignedIn(r.Context(), sessionCode(r))
	if err != nil && !errors.Is(err, accounts.ErrNotSignedIn) {
		writeProblem(w, err)
		return
	}
	if err == nil && !isPageOf(account, r.Header.Get(accountHeader)) {
		writeProblem(w, accounts.ErrNotSignedIn)
		return
	}
	if s.endSessions(w, r) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// ChangeName takes the person from the session alone.
func (s server) ChangeName(w http.ResponseWriter, r *http.Request) {
	account, ok := s.signedIn(w, r)
	var body api.ChangeNameRequest
	if !ok || !readJSON(w, r, &body) {
		return
	}
	saved, err := s.accounts.ChangeName(r.Context(), account, body.Name, s.events)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeAccount(w, http.StatusOK, saved)
}

// GetMe says who is signed in.
func (s server) GetMe(w http.ResponseWriter, r *http.Request) {
	if err := s.accounts.CheckAnyAccount(r.Context()); err != nil {
		writeProblem(w, err)
		return
	}
	account, err := s.whoAsks(w, r)
	if errors.Is(err, accounts.ErrNotSignedIn) {
		err = cmp.Or(s.accounts.CheckByHand(r.Context()), err)
	}
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeAccount(w, http.StatusOK, account)
}

// signedIn returns who sent the request. If nobody is signed in, it answers the request itself.
// The tabs of a browser share one cookie. So when someone else signs in in one tab, another tab can still
// show the person before. What that page sends must not count as the new person's, so it says who it is from.
func (s server) signedIn(w http.ResponseWriter, r *http.Request) (accounts.Account, bool) {
	account, err := s.whoAsks(w, r)
	if err != nil {
		writeProblem(w, err)
		return accounts.Account{}, false
	}
	return account, true
}

// whoAsks is signedIn for whoever answers the request themselves if nobody is signed in.
func (s server) whoAsks(w http.ResponseWriter, r *http.Request) (accounts.Account, error) {
	code := sessionCode(r)
	account, renewed, err := s.accounts.SignedIn(r.Context(), code)
	if err != nil {
		return accounts.Account{}, err
	}
	if !isPageOf(account, r.Header.Get(accountHeader)) {
		return accounts.Account{}, accounts.ErrNotSignedIn
	}
	if renewed {
		keepSession(w, r, code)
	}
	return account, nil
}

// isPageOf says whether a request comes from this person's page. "from" is the account ID that the page gave.
// It isn't a secret, and it opens nothing: the cookie does. A program that isn't a page can leave it out.
func isPageOf(account accounts.Account, from string) bool {
	return from == "" || from == account.ID
}

func writeAccount(w http.ResponseWriter, status int, account accounts.Account) {
	writeJSON(w, status, api.Account{Id: account.ID, Name: account.Name, Email: account.Email})
}

// readJSON reads the request into body. If it can't, it answers the request itself.
func readJSON(w http.ResponseWriter, r *http.Request, body any) bool {
	return readJSONUpTo(w, r, bodyLimit, body)
}

func readJSONUpTo(w http.ResponseWriter, r *http.Request, limit int64, body any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	// Reading "null" clears body itself. Read into what body points to, it would count as a request with
	// nothing in it, and some of those turn a setting off.
	if err := decoder.Decode(&body); err != nil || body == nil || decoder.Decode(&struct{}{}) != io.EOF {
		writeProblem(w, accounts.InvalidError{Message: "The request can't be read."})
		return false
	}
	return true
}

type routePattern string

func requestRoute(w http.ResponseWriter) (string, routePattern) {
	method, pattern := "unknown", "/"
	if reply, ok := w.(requestWriter); ok {
		switch reply.request.Method {
		case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			method = reply.request.Method
		}
		// Only API patterns have a method prefix. A redirect can return the actual path.
		_, route := reply.mux.Handler(reply.request)
		if prefix, path, found := strings.Cut(route, " "); found && !strings.HasPrefix(prefix, "/") {
			pattern = path
		}
	}
	return method, routePattern(pattern)
}

func logRequestFailure(w http.ResponseWriter, err error) {
	if reply, ok := w.(requestWriter); ok {
		// One warning a minute is enough, even when many people try again.
		if reply.lastFull != nil && diskIsFull(err) {
			now, last := time.Now().Unix(), reply.lastFull.Load()
			if now-last < 60 || !reply.lastFull.CompareAndSwap(last, now) {
				return
			}
		}
	}
	method, pattern := requestRoute(w)
	slog.Error("request failed", "method", method, "pattern", pattern, "cause", requestCause{err})
}

type requestCause struct{ err error }

func (c requestCause) LogValue() slog.Value { return slog.StringValue(causeOf(c.err)) }

// causeOf says why something failed, without the text of the error. That can hold what people wrote, such as
// a value that the database refused, or a path. The names of constraints are our own.
func causeOf(err error) string {
	var refused *pgconn.PgError
	var system syscall.Errno
	switch {
	case diskIsFull(err):
		return "server disk is full: no space left on device"
	case errors.As(err, &refused):
		return strings.TrimSpace("database error " + refused.Code + " " + refused.ConstraintName)
	case errors.Is(err, context.DeadlineExceeded):
		return "it took too long"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &system):
		return system.Error()
	}
	for inner := err; inner != nil; inner = errors.Unwrap(inner) {
		err = inner
	}
	return fmt.Sprintf("unexpected %T", err)
}

const (
	databaseMessage = "The server can't reach its database. Try again in a moment."
	unsureMessage   = "The server had a problem. Your change may not be saved. Check it, then try again."
)

// writeProblem turns an error into a reply. Unexpected errors go to the log, never to the browser.
func writeProblem(w http.ResponseWriter, err error) {
	reply := func(status int, code api.ProblemCode, message string) {
		if out, ok := w.(requestWriter); ok && exportProblem(out, status, message, err) {
			return
		}
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	var invalid accounts.InvalidError
	var tooMany accounts.TooManyAttemptsError
	var onlyOwner workspaces.OnlyOwnerError
	switch {
	case diskIsFull(err):
		logRequestFailure(w, err)
		reply(http.StatusInternalServerError, api.ServerError, "The server's disk is full, so nothing can be saved. Make space on it, or ask its administrator, then try again.")
	case database.Unavailable(err):
		if out, ok := w.(requestWriter); ok && out.change && database.Broke(err) {
			reply(http.StatusInternalServerError, api.ServerError, unsureMessage) // it can be saved all the same
			return
		}
		reply(http.StatusServiceUnavailable, api.ServerError, databaseMessage)
	case errors.As(err, &invalid):
		reply(http.StatusBadRequest, api.InvalidRequest, invalid.Message)
	case errors.As(err, &tooMany):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(tooMany.Wait.Seconds()))))
		reply(http.StatusTooManyRequests, api.TooManyAttempts, "Too many attempts. Wait a little, then try again.")
	case errors.Is(err, accounts.ErrSignUpClosed):
		reply(http.StatusForbidden, api.SignUpClosed, "You need an invitation to create an account.")
	case errors.Is(err, accounts.ErrEmailTaken):
		reply(http.StatusConflict, api.EmailTaken, "That email already has an account.")
	case errors.Is(err, accounts.ErrEmailRefused): // it doesn't say why
		reply(http.StatusConflict, api.EmailRefused, "You can't use this email address here. Try another one.")
	case errors.Is(err, accounts.ErrNoPassword):
		reply(http.StatusConflict, api.NoPassword, "Your account has only a name. Add an email address and a password first.")
	case errors.Is(err, accounts.ErrWrongCredentials):
		reply(http.StatusUnauthorized, api.WrongCredentials, "The email or password is wrong.")
	case errors.Is(err, accounts.ErrWrongPassword): // not 401, because they are still signed in
		reply(http.StatusForbidden, api.WrongCredentials, "That isn't your password.")
	case errors.Is(err, accounts.ErrWrongPasswordHere):
		reply(http.StatusForbidden, api.WrongCredentials, "That isn't your password. If you forgot it, choose “Forgot Your Password…” in the menu of the Workngn app.")
	case errors.Is(err, accounts.ErrMailNotSetUp):
		slog.Info("email unavailable")
		reply(http.StatusConflict, api.MailNotSetUp, "This server can't send email. Whoever runs it can make a link for you with the command reset-link.")
	case errors.Is(err, accounts.ErrAskApp):
		reply(http.StatusConflict, api.MailNotSetUp, "Workngn sends no email from this computer. In the menu of the Workngn app, choose “Forgot Your Password…”.")
	case errors.Is(err, accounts.ErrResetLinkEnded):
		reply(http.StatusNotFound, api.ResetLinkEnded, "This reset link doesn't work any more. Ask for a new one.")
	case errors.Is(err, accounts.ErrNotSignedIn):
		reply(http.StatusUnauthorized, api.NotSignedIn, "You were signed out.")
	case errors.Is(err, accounts.ErrEmailLinkEnded):
		reply(http.StatusNotFound, api.EmailLinkEnded, "This link doesn't work for your account. It may be old, already used, or meant for another account.")
	case errors.Is(err, accounts.ErrNothingWaits):
		reply(http.StatusNotFound, api.NotFound, "No new email address is waiting any more. Reload the page.")
	case errors.Is(err, accounts.ErrNotHere):
		reply(http.StatusNotFound, api.NotFound, noAddress)
	case errors.Is(err, accounts.ErrOneTimeCodeEnded):
		reply(http.StatusNotFound, api.CodeEnded, "This sign-in doesn't work any more. Quit the Workngn app and open it again.")
	case errors.Is(err, accounts.ErrOpensInApp):
		reply(http.StatusUnauthorized, api.OpensInApp, "The Workngn app on this computer opens this account.")
	case errors.Is(err, accounts.ErrHasPassword):
		reply(http.StatusConflict, api.HasPassword, "This account has an email address and a password already. Reload the page.")
	case errors.Is(err, accounts.ErrNoAccountYet):
		reply(http.StatusUnauthorized, api.NoAccountYet, "Nobody has an account here yet.")
	case errors.Is(err, accounts.ErrSetupCodeNeeded):
		reply(http.StatusUnauthorized, api.SetupCodeNeeded, "Nobody has an account here yet. The first person needs the setup code.")
	case errors.Is(err, accounts.ErrWrongSetupCode):
		reply(http.StatusForbidden, api.WrongSetupCode, "That isn't the setup code. Each start of the server makes a new link and a new code. The last ones in its log count.")
	case errors.Is(err, workspaces.ErrInvalidName):
		reply(http.StatusBadRequest, api.InvalidRequest, "The name needs a visible character, and at most 80 in all.")
	case errors.Is(err, workspaces.ErrInvalidWelcome):
		reply(http.StatusBadRequest, api.InvalidRequest, "Write one line with at most 200 characters for the people you invite, or nothing.")
	case errors.Is(err, workspaces.ErrWrongName):
		reply(http.StatusConflict, api.ChangedMeanwhile, "That isn't the name of this workspace. Someone may have renamed it. Load the page again.")
	case errors.Is(err, accounts.ErrWrongName):
		reply(http.StatusBadRequest, api.InvalidRequest, "That isn't your name. Type it as it's shown.")
	case errors.As(err, &onlyOwner):
		reply(http.StatusConflict, api.LastOwner, "You're the only owner of "+strings.Join(onlyOwner.Names, ", ")+". Make someone else an owner there first, or delete the workspace.")
	case errors.Is(err, workspaces.ErrOthersNow):
		reply(http.StatusConflict, api.ChangedMeanwhile, "Someone joined or left one of your workspaces meanwhile. Look again at what will be deleted.")
	case errors.Is(err, workspaces.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This workspace doesn't exist, or you don't belong to it.")
	case errors.Is(err, workspaces.ErrInvitationEnded):
		slog.Info("invitation ended")
		reply(http.StatusNotFound, api.InvitationEnded, "This invite link doesn't work any more. Ask for a new one.")
	case errors.Is(err, workspaces.ErrOwnersOnly), errors.Is(err, channels.ErrOwnersOnly):
		reply(http.StatusForbidden, api.OwnersOnly, "Only an owner can do this.")
	case errors.Is(err, workspaces.ErrInvalidRole):
		reply(http.StatusBadRequest, api.InvalidRequest, "The role must be owner or member.")
	case errors.Is(err, workspaces.ErrNoSuchMember), errors.Is(err, channels.ErrNoSuchPerson), errors.Is(err, agents.ErrNoSuchPerson):
		reply(http.StatusNotFound, api.NotFound, "This person doesn't belong to the workspace.")
	case errors.Is(err, workspaces.ErrLastOwner):
		reply(http.StatusConflict, api.LastOwner, "A workspace needs an owner. Make someone else an owner first.")
	case errors.Is(err, channels.ErrInvalidName):
		reply(http.StatusBadRequest, api.InvalidRequest, "Use up to 80 letters, numbers, - or _ for the name.")
	case errors.Is(err, channels.ErrInvalidNotify):
		reply(http.StatusBadRequest, api.InvalidRequest, "Choose all messages, mentions only or muted.")
	case errors.Is(err, workspaces.ErrChangedMeanwhile):
		reply(http.StatusConflict, api.ChangedMeanwhile, "Someone else renamed the workspace in the meantime.")
	case errors.Is(err, channels.ErrChangedMeanwhile):
		reply(http.StatusConflict, api.ChangedMeanwhile, "Someone else renamed the channel in the meantime.")
	case errors.Is(err, messages.ErrChangedMeanwhile):
		reply(http.StatusConflict, api.ChangedMeanwhile, "You changed this message in another tab in the meantime.")
	case errors.Is(err, channels.ErrNameTaken):
		reply(http.StatusConflict, api.NameTaken, "Another channel has that name. It may be archived.")
	case errors.Is(err, channels.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This channel doesn't exist.")
	case errors.Is(err, channels.ErrArchived):
		reply(http.StatusConflict, api.ChannelArchived, "This channel is archived. Anyone who can see it can restore it.")
	case errors.Is(err, channels.ErrGeneral):
		reply(http.StatusConflict, api.GeneralChannel, "#general can't be renamed, left, archived or made private.")
	case errors.Is(err, channels.ErrDirect):
		reply(http.StatusConflict, api.DirectMessage, "Only a channel can do this. This is a direct message.")
	case errors.Is(err, channels.ErrClosed):
		reply(http.StatusConflict, api.ConversationClosed, "Someone here was removed from the workspace, so nobody can write until they return. You can start another conversation with the others.")
	case errors.Is(err, channels.ErrGroupSize):
		reply(http.StatusBadRequest, api.InvalidRequest, "Choose 1 to 7 other people.")
	case errors.Is(err, channels.ErrNotJoined):
		reply(http.StatusConflict, api.NotJoined, "Only people in this channel can do this.")
	case errors.Is(err, channels.ErrLastPerson):
		reply(http.StatusConflict, api.LastPerson, "You're the last person in this private channel. Add someone first, or archive it.")
	case errors.Is(err, messages.ErrInvalidText):
		reply(http.StatusBadRequest, api.InvalidRequest, "A message must have 1 to 10,000 characters, or files.")
	case errors.Is(err, messages.ErrLongSearch):
		reply(http.StatusBadRequest, api.InvalidRequest, "Search for at most 200 characters.")
	case errors.Is(err, channels.ErrInvalidID), errors.Is(err, messages.ErrInvalidID), errors.Is(err, messages.ErrInvalidNumber):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	case errors.Is(err, messages.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This message doesn't exist, or it was deleted.")
	case errors.Is(err, messages.ErrNoItem):
		reply(http.StatusNotFound, api.NotFound, "This isn't in your inbox any more.")
	case errors.Is(err, messages.ErrNotJoined):
		reply(http.StatusConflict, api.NotJoined, "Join this channel to write in it.")
	case errors.Is(err, messages.ErrNotYours):
		reply(http.StatusForbidden, api.NotYours, "Someone else wrote this message.")
	case errors.Is(err, messages.ErrIsNotice):
		reply(http.StatusForbidden, api.NotYours, "Nobody can edit or delete this line.")
	case errors.Is(err, messages.ErrIDTaken):
		reply(http.StatusConflict, api.IdTaken, "This message can't be sent. Copy its text and write it again.")
	case errors.Is(err, messages.ErrNotAnEmoji):
		reply(http.StatusBadRequest, api.InvalidRequest, "Use one standard emoji. A very new one may not work yet.")
	case errors.Is(err, messages.ErrTooManyEmoji):
		reply(http.StatusConflict, api.TooManyReactions, "This message already has 20 different emoji. You can still choose one of those.")
	case errors.Is(err, answers.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This question doesn't exist.")
	case errors.Is(err, answers.ErrInvalidResult), errors.Is(err, answers.ErrNotNamed):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	case errors.As(err, new(answers.Problem)):
		reply(http.StatusConflict, api.AgentCannotAnswer, "The agent can't answer here any more, so nothing was sent.")
	case errors.Is(err, files.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This file doesn't exist, or it was deleted.")
	case errors.Is(err, files.ErrTooLarge):
		reply(http.StatusRequestEntityTooLarge, api.FileTooLarge, "A file can have at most 25 MB.")
	case errors.Is(err, files.ErrTooMany):
		reply(http.StatusBadRequest, api.InvalidRequest, "A message can have at most 10 files.")
	case errors.Is(err, files.ErrGone):
		reply(http.StatusConflict, api.FileGone, "A file isn't there any more. Choose it again.")
	case errors.Is(err, files.ErrUnsent):
		reply(http.StatusConflict, api.TooManyUnsentFiles, "You uploaded 20 files that you didn't send yet. Send or remove some of them first.")
	case errors.Is(err, files.ErrBadName):
		reply(http.StatusBadRequest, api.InvalidRequest, "This file's name is too long. Use at most 255 characters.")
	case errors.Is(err, files.ErrIncomplete):
		slog.Info("upload incomplete")
		reply(http.StatusBadRequest, api.InvalidRequest, "The file didn't arrive completely. Try again.")
	case errors.Is(err, files.ErrTooManyNotes):
		reply(http.StatusBadRequest, api.InvalidRequest, "This picture holds too many notes to remove its place. Save it anew without them, and try again.")
	case errors.Is(err, files.ErrFull):
		slog.Info("upload storage full")
		reply(http.StatusConflict, api.FilesFull, "This server has no space left for files. Ask its administrator for more.")
	case errors.Is(err, files.ErrNotSetUp):
		slog.Info("upload storage unavailable")
		reply(http.StatusConflict, api.FilesNotSetUp, "This server has no place for files. Ask its administrator to set one up.")
	case errors.Is(err, messages.ErrIsReply):
		reply(http.StatusBadRequest, api.InvalidRequest, "You can't reply to a reply.")
	case errors.Is(err, computers.ErrCodeEnded):
		reply(http.StatusNotFound, api.CodeEnded, "This code doesn't work. Check it, or get a new one on the computer.")
	case errors.Is(err, computers.ErrUnknownKey):
		reply(http.StatusUnauthorized, api.UnknownKey, "This server doesn't know this computer.")
	case errors.Is(err, computers.ErrKeyUsed):
		reply(http.StatusConflict, api.KeyUsed, "This key was used before. Ask for a code with a new one.")
	case errors.Is(err, computers.ErrNotMember):
		reply(http.StatusForbidden, api.ComputerDisconnected, notMember)
	case errors.Is(err, computers.ErrDisconnected):
		reply(http.StatusForbidden, api.ComputerDisconnected, "This computer was disconnected. Connect it again with a new code.")
	case errors.Is(err, computers.ErrNoProject):
		reply(http.StatusNotFound, api.NotFound, "This project doesn't exist.")
	case errors.Is(err, computers.ErrNotYourFolder):
		reply(http.StatusForbidden, api.NotYours, "This folder is on someone else's computer. Only they can remove it.")
	case errors.Is(err, computers.ErrBadFolders):
		reply(http.StatusBadRequest, api.InvalidRequest, "This list of folders can't be read.")
	case errors.Is(err, computers.ErrBadPrograms):
		reply(http.StatusBadRequest, api.InvalidRequest, "This list of programs can't be read.")
	case errors.Is(err, computers.ErrBadTools):
		reply(http.StatusBadRequest, api.InvalidRequest, "This answer about programs can't be read.")
	case errors.Is(err, computers.ErrOffline):
		slog.Info("computer offline")
		reply(http.StatusConflict, api.ComputerOffline, "This computer is offline.")
	case errors.Is(err, computers.ErrNotYourCheck):
		reply(http.StatusForbidden, api.NotYours, "This is someone else's computer. Only they can check it again.")
	case errors.Is(err, computers.ErrNotYours):
		reply(http.StatusForbidden, api.NotYours, "This is someone else's computer. Only they and the workspace's owners can disconnect it.")
	case errors.Is(err, computers.ErrNoComputer):
		reply(http.StatusNotFound, api.NotFound, "This computer doesn't exist.")
	case errors.Is(err, computers.ErrBadDetails):
		reply(http.StatusBadRequest, api.InvalidRequest, "The computer's name, system and version must have 1 to 80 visible characters.")
	case errors.Is(err, agents.ErrInvalidID):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	case errors.Is(err, agents.ErrIDTaken):
		reply(http.StatusConflict, api.IdTaken, "This agent can't be created. Reload the page, then try again.")
	case errors.Is(err, agents.ErrChangedMeanwhile):
		reply(http.StatusConflict, api.ChangedMeanwhile, "This was changed on another page meanwhile. Nothing was saved.")
	case errors.Is(err, agents.ErrInvalidName):
		reply(http.StatusBadRequest, api.InvalidRequest, "The name must have 1 to 80 visible characters.")
	case errors.Is(err, agents.ErrInvalidInstructions):
		reply(http.StatusBadRequest, api.InvalidRequest, "Instructions can have up to 10,000 characters.")
	case errors.Is(err, agents.ErrNameTaken):
		reply(http.StatusConflict, api.NameTaken, "You already have an agent with that name. It may be archived.")
	case errors.Is(err, agents.ErrInvalidModel):
		reply(http.StatusBadRequest, api.InvalidRequest, "This coding tool has no model with this name. For Claude Code, a full name begins with claude-, such as claude-opus-5-6.")
	case errors.Is(err, agents.ErrInvalidLevel):
		reply(http.StatusBadRequest, api.InvalidRequest, "This coding tool has no such thinking level.")
	case errors.Is(err, agents.ErrToolNotYet):
		reply(http.StatusBadRequest, api.InvalidRequest, "Agents can't use this coding tool on this computer. Choose Claude Code.")
	case errors.Is(err, agents.ErrNotConnected):
		reply(http.StatusBadRequest, api.InvalidRequest, "This coding tool isn't connected on this computer. Its owner can connect it there.")
	case errors.Is(err, agents.ErrCantUse):
		reply(http.StatusForbidden, api.NotYours, "You can't use this agent. Ask its owner to share it with you.")
	case errors.Is(err, agents.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This agent doesn't exist.")
	case errors.Is(err, agents.ErrNotYours):
		reply(http.StatusForbidden, api.NotYours, "This is someone else's agent. Only they can change it.")
	case errors.Is(err, agents.ErrNotYourComputer):
		reply(http.StatusForbidden, api.NotYours, "An agent can only be on one of your own computers.")
	case errors.Is(err, agents.ErrArchived):
		reply(http.StatusConflict, api.AgentArchived, "This agent is archived. Its owner can restore it.")
	case errors.Is(err, agents.ErrNoSecrets):
		reply(http.StatusNotFound, api.NotFound, "This address doesn't exist.")
	case errors.Is(err, agents.ErrInvalidSecretName):
		reply(http.StatusBadRequest, api.InvalidRequest, "A name can have up to 100 capital letters, digits and underscores, such as NPM_TOKEN. It can't begin with a digit.")
	case errors.Is(err, agents.ErrInvalidWebsite):
		reply(http.StatusBadRequest, api.InvalidRequest, "Write only the name of one website, such as registry.npmjs.org.")
	case errors.Is(err, agents.ErrInvalidSecret):
		reply(http.StatusBadRequest, api.InvalidRequest, "A secret must be one line with 8 to 4,000 characters, and at least 6 of them can't be spaces.")
	case errors.Is(err, agents.ErrSecretTaken):
		reply(http.StatusConflict, api.NameTaken, "This agent already has a secret with that name. Replace it instead.")
	case errors.Is(err, agents.ErrNoSuchSecret):
		reply(http.StatusNotFound, api.NotFound, "This secret is gone. Add it again.")
	case errors.Is(err, agents.ErrTooManySecrets):
		reply(http.StatusConflict, api.TooManySecrets, "An agent can have 20 secrets. Delete one first.")
	case errors.Is(err, secrets.ErrNoKey):
		reply(http.StatusConflict, api.SecretsKeyProblem, "This server can't keep keys yet. Ask its administrator to set SECRETS_KEY.")
	case errors.Is(err, secrets.ErrBrokenKey):
		reply(http.StatusConflict, api.SecretsKeyProblem, "The server's SECRETS_KEY isn't a real key. Ask its administrator to correct it.")
	case errors.Is(err, secrets.ErrCannotOpen):
		reply(http.StatusConflict, api.SecretsKeyProblem, "The server's SECRETS_KEY has changed, so it can't read this key any more. Enter the key again.")
	case errors.Is(err, skills.ErrInvalidID):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	case errors.Is(err, skills.ErrIDTaken):
		reply(http.StatusConflict, api.IdTaken, "This skill can't be created. Reload the page, then try again.")
	case errors.Is(err, skills.ErrInvalidName):
		reply(http.StatusBadRequest, api.InvalidRequest, "Use up to 64 small letters, digits and single hyphens for the name, such as database-changes.")
	case errors.Is(err, skills.ErrNameTaken):
		reply(http.StatusConflict, api.NameTaken, "Another skill has that name. It may be archived.")
	case errors.Is(err, skills.ErrInvalidDescription):
		reply(http.StatusBadRequest, api.InvalidRequest, "Say in one line of up to 300 characters when to use this skill.")
	case errors.Is(err, skills.ErrInvalidInstructions):
		reply(http.StatusBadRequest, api.InvalidRequest, "A skill needs instructions, and they can have up to 200 KB.")
	case errors.Is(err, skills.ErrInvalidSource):
		reply(http.StatusBadRequest, api.InvalidRequest, "Give the source of the skill in one line of up to 300 characters.")
	case errors.Is(err, skills.ErrTooManyFiles):
		reply(http.StatusBadRequest, api.InvalidRequest, "A skill can have up to 50 files.")
	case errors.Is(err, skills.ErrTooLarge):
		reply(http.StatusBadRequest, api.InvalidRequest, "A skill can have up to 1 MB in all.")
	case errors.Is(err, skills.ErrInvalidPath):
		reply(http.StatusBadRequest, api.InvalidRequest, "The file"+fileOf(err)+" needs another name. Use only letters without accents, digits, spaces and . _ - + @ ( ), and don't begin with a dot.")
	case errors.Is(err, skills.ErrInvalidFile):
		reply(http.StatusBadRequest, api.InvalidRequest, "The file"+fileOf(err)+" isn't text, or it has more than 200 KB.")
	case errors.Is(err, skills.ErrPathTaken):
		reply(http.StatusBadRequest, api.InvalidRequest, "The file"+fileOf(err)+" has the same name as another one.")
	case errors.Is(err, skills.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This skill doesn't exist.")
	case errors.Is(err, skills.ErrNoVersion):
		reply(http.StatusNotFound, api.NotFound, "This skill has no such version.")
	case errors.Is(err, skills.ErrChangedMeanwhile):
		reply(http.StatusConflict, api.ChangedMeanwhile, "Somebody saved a newer version meanwhile. Nothing of yours was saved.")
	case errors.Is(err, skills.ErrArchived):
		reply(http.StatusConflict, api.SkillArchived, "This skill is archived. Any workspace member can restore it.")
	case errors.Is(err, skills.ErrGitHubAddress):
		reply(http.StatusBadRequest, api.InvalidRequest, "Use the address of a folder on GitHub, such as https://github.com/owner/project/tree/main/skills/name.")
	case errors.Is(err, skills.ErrNoSkillThere):
		reply(http.StatusBadRequest, api.InvalidRequest, "We couldn't find a usable SKILL.md in this folder on GitHub. Choose the folder that contains the file.")
	case errors.Is(err, skills.ErrProjectTooLarge):
		reply(http.StatusBadRequest, api.InvalidRequest, "This project is too large to import from GitHub. Download it, and import the skill from the folder.")
	case errors.Is(err, skills.ErrGitHubNotFound):
		reply(http.StatusNotFound, api.NotFound, "GitHub shows nothing public at this address. The project may be private or renamed. A branch with a slash in its name doesn't work either.")
	case errors.Is(err, skills.ErrImportRuns):
		reply(http.StatusTooManyRequests, api.TooManyAttempts, "You already import something. Wait until it ends, then try again.")
	case errors.Is(err, skills.ErrTooManyImports):
		reply(http.StatusTooManyRequests, api.TooManyAttempts, "You can import 10 times an hour from GitHub. Try again later, or import from a folder.")
	case errors.Is(err, skills.ErrGitHubLimit):
		reply(http.StatusTooManyRequests, api.TooManyAttempts, "GitHub accepts no more requests from this server for now. Try again in an hour, or import from a folder.")
	case errors.Is(err, skills.ErrGitHubFailed):
		reply(http.StatusBadGateway, api.ServerError, "GitHub can't be reached, or it answered too slowly. Try again later, or import from a folder.")
	case errors.Is(err, skills.ErrTooManyGiven):
		reply(http.StatusConflict, api.TooManySkills, "An agent can have 10 skills. Take one away first.")
	default:
		logRequestFailure(w, err)
		message := "The server had a problem. Try again."
		if out, ok := w.(requestWriter); ok && out.change {
			message = unsureMessage
		}
		reply(http.StatusInternalServerError, api.ServerError, message)
	}
}

// diskIsFull also knows how Postgres says it. What is saved can still be read then.
func diskIsFull(err error) bool {
	refused, ok := errors.AsType[*pgconn.PgError](err)
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) || ok && refused.Code == "53100"
}

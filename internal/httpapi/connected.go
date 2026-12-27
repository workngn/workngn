package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"

	"workbench/internal/accounts"
	"workbench/internal/addresses"
	"workbench/internal/api"
	"workbench/internal/connected"
	"workbench/internal/secrets"
)

// The tools that owners connect for the whole workspace. Everything here runs after the access check, and
// only owners get further than that. No answer holds a key, and none is ever logged.

func (s server) ListConnectedTools(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.connected.List(r.Context(), workspaceOf(r))
	if err != nil {
		writeToolProblem(w, err)
		return
	}
	reply := api.ConnectedToolList{SecretsKey: api.Usable, Tools: []api.ConnectedTool{}} // an empty list, never null
	switch problem := s.connected.SecretsProblem(); {
	case errors.Is(problem, secrets.ErrNoKey):
		reply.SecretsKey = api.Missing
	case problem != nil:
		reply.SecretsKey = api.Broken
	}
	for _, tool := range list {
		reply.Tools = append(reply.Tools, toolToAPI(tool))
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) AddConnectedTool(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NewConnectedTool
	if !readJSON(w, r, &body) {
		return
	}
	tool, err := s.connected.Add(r.Context(), workspaceOf(r), accountOf(r).ID, connected.NewTool{Name: body.Name, Address: body.Address, Key: toolKey(body.Header, body.Key)})
	writeTool(w, http.StatusCreated, tool, err)
}

func (s server) ReplaceConnectedToolKey(w http.ResponseWriter, r *http.Request, _, toolID string) {
	var body api.ConnectedToolKey
	if !readJSON(w, r, &body) {
		return
	}
	tool, err := s.connected.ReplaceKey(r.Context(), workspaceOf(r), accountOf(r).ID, toolID, toolKey(body.Header, body.Key))
	writeTool(w, http.StatusOK, tool, err)
}

func (s server) RemoveConnectedTool(w http.ResponseWriter, r *http.Request, _, toolID string, params api.RemoveConnectedToolParams) {
	if err := s.connected.Remove(r.Context(), workspaceOf(r), accountOf(r).ID, toolID, params.Now != nil && *params.Now == "true"); err != nil {
		writeToolProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CheckConnectedTool asks the tool. If it refuses, the reply is still good: it says what went wrong.
func (s server) CheckConnectedTool(w http.ResponseWriter, r *http.Request, _, toolID string) {
	tool, err := s.connected.Check(r.Context(), workspaceOf(r), accountOf(r).ID, toolID)
	writeTool(w, http.StatusOK, tool, err)
}

func (s server) SetConnectedToolLevel(w http.ResponseWriter, r *http.Request, _, toolID string) {
	var body api.NewActionLevel
	if !readJSON(w, r, &body) {
		return
	}
	tool, err := s.connected.SetLevel(r.Context(), workspaceOf(r), accountOf(r).ID, toolID, body.Action, body.Print, connected.Level(body.Level))
	writeTool(w, http.StatusOK, tool, err)
}

// StartConnectedToolSignIn gives the browser a cookie, so that nobody else can finish this sign-in.
func (s server) StartConnectedToolSignIn(w http.ResponseWriter, r *http.Request, _, toolID string) {
	var body api.NewToolSignIn
	if !readJSON(w, r, &body) {
		return
	}
	var program *connected.Program
	if body.Program != nil {
		program = &connected.Program{Service: body.Program.Service, ID: body.Program.Id, Secret: secrets.NewText(text(body.Program.Secret))}
	}
	app := ""
	if body.App != nil {
		app = string(*body.App)
	}
	begun, err := s.connected.StartSignIn(r.Context(), workspaceOf(r), accountOf(r).ID, toolID, body.Page, app, program)
	if errors.Is(err, connected.ErrOtherAddress) {
		writeJSON(w, http.StatusConflict, api.Problem{Code: api.ToolSignInFailed, Message: "A sign-in at a tool only works if you open Workngn at " + s.connected.Home() + ". If that address is wrong, the server's administrator can correct PUBLIC_URL."})
		return
	}
	if err != nil {
		writeToolProblem(w, err)
		return
	}
	if begun.Unknown != "" {
		writeJSON(w, http.StatusOK, api.ToolSignIn{Unknown: &api.UnknownProgram{Service: begun.Unknown, ReturnTo: s.connected.ReturnTo()}})
		return
	}
	if app != "" { // the app doesn't learn the state, and a tool has only one sign-in of a person at a time
		setCookieAt(w, r, r.URL.Path, appCookie, begun.Browser, int(begun.Length.Seconds()))
	} else {
		setCookieAt(w, r, signInPath, signInCookie(begun.State), begun.Browser, int(begun.Length.Seconds()))
	}
	writeJSON(w, http.StatusOK, api.ToolSignIn{Address: &begun.Address})
}

// FinishConnectedToolSignInInApp is for the app that began a sign-in, after the person's browser has come back.
func (s server) FinishConnectedToolSignInInApp(w http.ResponseWriter, r *http.Request, _, toolID string) {
	var body api.ToolHandover
	if !readJSON(w, r, &body) {
		return
	}
	browser := ""
	if cookie, err := r.Cookie(appCookie); err == nil {
		browser = cookie.Value
	}
	outcome, err := s.connected.FinishInApp(r.Context(), workspaceOf(r), accountOf(r).ID, toolID, body.Word, browser)
	if errors.Is(err, connected.ErrSignInUnknown) {
		writeJSON(w, http.StatusConflict, api.Problem{Code: api.ToolSignInFailed, Message: "This sign-in isn't open any more, or it didn't begin in this app. Nothing was connected. Begin again."})
		return
	}
	if err != nil {
		writeToolProblem(w, err)
		return
	}
	setCookieAt(w, r, strings.TrimSuffix(r.URL.Path, "/finish"), appCookie, "", -1)
	writeJSON(w, http.StatusOK, api.ToolSignInOutcome{Outcome: api.ToolSignInOutcomeOutcome(outcome)})
}

const (
	signInPath = "/api/v1/tool-sign-in"
	appCookie  = "workngn_tool_sign_in_app"
)

// signInCookie has another name for each sign-in, so two at once don't disturb each other. It doesn't tell the state.
func signInCookie(state string) string {
	hash := sha256.Sum256([]byte("tool sign-in " + state))
	return "workngn_tool_sign_in_" + hex.EncodeToString(hash[:8])
}

// FinishConnectedToolSignIn answers a browser that comes from somebody else's website. So it only believes the cookie
// and the session, and shows nothing of what stands in the address.
func (s server) FinishConnectedToolSignIn(w http.ResponseWriter, r *http.Request, params api.FinishConnectedToolSignInParams) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	back := connected.Return{State: text(params.State), Code: text(params.Code), Issuer: params.Iss, Refused: params.Error != nil}
	// The browser doesn't have to be signed in here for that.
	if to, fromApp, err := s.connected.KeepForApp(r.Context(), back); fromApp {
		s.writeHandover(w, to, err)
		return
	} else if err != nil {
		writeToolProblem(w, err)
		return
	}
	account, err := s.whoAsks(w, r)
	if errors.Is(err, accounts.ErrNotSignedIn) {
		s.writeSignInPage(w, http.StatusUnauthorized, "You were signed out of Workngn in the meantime. Sign in, then begin again at Connected tools.")
		return
	}
	if err != nil {
		writeProblem(w, err)
		return
	}
	name := signInCookie(back.State)
	if cookie, err := r.Cookie(name); err == nil {
		back.Browser = cookie.Value
		setCookieAt(w, r, signInPath, name, "", -1)
	}
	workspaceID, toolID, outcome, err := s.connected.FinishSignIn(r.Context(), account.ID, back)
	switch {
	case errors.Is(err, connected.ErrSignInUnknown):
		s.writeSignInPage(w, http.StatusBadRequest, "This sign-in isn't open any more, or it was begun in another browser or by someone else. Nothing was connected. Begin again at Connected tools.")
	case err != nil:
		writeToolProblem(w, err)
	default:
		http.Redirect(w, r, s.connected.Home()+"/w/"+workspaceID+"/tools#sign-in="+string(outcome)+"."+toolID, http.StatusSeeOther)
	}
}

// writeHandover sends the person from their browser back to the app. Nothing is connected yet.
func (s server) writeHandover(w http.ResponseWriter, to connected.Handover, err error) {
	if errors.Is(err, connected.ErrSignInUnknown) {
		s.writeSignInPage(w, http.StatusBadRequest, "This sign-in isn't open any more. If the app doesn't show the tool as connected, begin again there.")
		return
	}
	if err != nil {
		writeToolProblem(w, err)
		return
	}
	_, host, _ := strings.Cut(s.connected.Home(), "://")
	link := html.EscapeString(to.App + "://" + host + "/w/" + to.WorkspaceID + "/tools#sign-in-app=" + to.ToolID + "." + to.Word)
	writeOwnPage(w, http.StatusOK, `<meta http-equiv="refresh" content="0;url=`+link+`"><p>One step is left: go back to the Workngn app, and it finishes the sign-in.</p><p><a href="`+link+`">Open the Workngn app</a></p><p>Never send this link to anybody. If you didn't begin this in the app on this computer, close this page. Then nothing is connected.</p>`)
}

// writeSignInPage is for a person whose browser isn't on our page. The words are our own, and always the same.
func (s server) writeSignInPage(w http.ResponseWriter, status int, words string) {
	writeOwnPage(w, status, "<p>"+html.EscapeString(words)+`</p><p><a href="`+html.EscapeString(s.connected.Home())+`/">Open Workngn</a></p>`)
}

const ownPageStyle = `:root{color-scheme:light dark}body{max-width:32rem;margin:15vh auto;padding:0 1.5rem;font:1rem/1.5 system-ui,sans-serif}`

var ownPageRules = func() string {
	hash := sha256.Sum256([]byte(ownPageStyle))
	return "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(hash[:]) + "'; frame-ancestors 'none'"
}()

// writeOwnPage writes a small page without scripts. The caller has escaped everything in it.
func writeOwnPage(w http.ResponseWriter, status int, inside string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", ownPageRules)
	w.WriteHeader(status)
	fmt.Fprint(w, `<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>Workngn</title><style>`+ownPageStyle+`</style>`+inside+`</html>`)
}

func text(given *string) string {
	if given == nil {
		return ""
	}
	return *given
}

// DescribeToolClient is for the services of tools. It says nothing about the people here.
func (s server) DescribeToolClient(w http.ResponseWriter, _ *http.Request) {
	us, readable := s.connected.Describe()
	if !readable {
		writeJSON(w, http.StatusNotFound, api.Problem{Code: api.NotFound, Message: noAddress})
		return
	}
	writeJSON(w, http.StatusOK, us)
}

// toolKey hides the key at once, before anything can log it.
func toolKey(header, key *string) (entered connected.Key) {
	if header != nil {
		entered.Header = *header
	}
	if key != nil {
		entered.Text = secrets.NewText(*key)
	}
	return entered
}

func writeTool(w http.ResponseWriter, status int, tool connected.Tool, err error) {
	if err != nil {
		writeToolProblem(w, err)
		return
	}
	writeJSON(w, status, toolToAPI(tool))
}

func toolToAPI(tool connected.Tool) api.ConnectedTool {
	reply := api.ConnectedTool{
		Id: tool.ID, Name: tool.Name, Address: tool.Address, HasKey: tool.HasKey, KeyReadable: tool.Readable,
		KeyAddedBy: tool.AddedBy, KeyAddedAt: tool.AddedAt, CheckedAt: tool.CheckedAt, LeftOut: tool.LeftOut,
	}
	if tool.Header != "" {
		reply.Header = &tool.Header
	}
	if words := tool.Problem.Words(tool.Name); words != "" {
		reply.Problem = &words
	}
	if state := signInOf(tool); state != "" {
		reply.SignIn = &state
	}
	if program := tool.Program; program != nil {
		reply.Program = &api.ToolProgram{Service: program.Service, Id: program.ID, ReturnTo: program.ReturnTo}
	}
	if len(tool.UsedBy) > 0 {
		list := []api.ToolUse{}
		for _, one := range tool.UsedBy {
			use := api.ToolUse{AgentName: one.Agent}
			if one.Ticket != "" {
				use.Ticket = &one.Ticket
			}
			list = append(list, use)
		}
		reply.UsedBy = &list
	}
	reply.Actions = actionsToAPI(tool.Actions)
	return reply
}

func signInOf(tool connected.Tool) api.ConnectedToolSignIn {
	switch {
	case tool.SignedIn && (tool.Problem == connected.SignInEnded || !tool.Readable):
		return api.ConnectedToolSignInEnded
	case tool.SignedIn:
		return api.ConnectedToolSignInDone
	case tool.Problem == connected.SignInNeeded:
		return api.ConnectedToolSignInOffered
	}
	return ""
}

func actionsToAPI(actions []connected.Action) []api.ToolAction {
	reply := []api.ToolAction{} // an empty list, never null
	for _, one := range actions {
		action := api.ToolAction{
			Name: one.Name, Description: one.Description, Print: one.Print, Level: api.ActionLevel(one.Level), Changed: onlyTrue(one.Changed),
			Fields: []api.ToolActionField{},
		}
		if more := one.More(); more != "" {
			action.Definition = &more
		}
		for _, field := range one.Fields {
			shown := api.ToolActionField{Name: field.Name, Required: field.Required}
			if field.Kind != "" {
				shown.Kind = &field.Kind
			}
			if field.Description != "" {
				shown.Description = &field.Description
			}
			action.Fields = append(action.Fields, shown)
		}
		reply = append(reply, action)
	}
	return reply
}

// writeToolProblem turns the errors of this part into replies, and leaves the others to writeProblem.
func writeToolProblem(w http.ResponseWriter, err error) {
	reply := func(status int, code api.ProblemCode, message string) {
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	var signIn connected.SignInError
	switch {
	case errors.As(err, &signIn):
		reply(http.StatusConflict, api.ToolSignInFailed, signIn.Problem.Words(signIn.Tool))
	case errors.Is(err, connected.ErrNotEncrypted):
		reply(http.StatusConflict, api.ToolSignInFailed, "A sign-in at a tool needs a Workngn address that starts with https://. Ask the server's administrator.")
	case errors.Is(err, connected.ErrUnknownApp):
		reply(http.StatusBadRequest, api.InvalidRequest, "This app isn't known here.")
	case errors.Is(err, connected.ErrInvalidName):
		reply(http.StatusBadRequest, api.InvalidRequest, "Give the tool a name with up to 40 characters.")
	case errors.Is(err, connected.ErrInvalidKey):
		reply(http.StatusBadRequest, api.InvalidRequest, "That can't be the key of a tool. It has 8 to 4,000 characters, without spaces or line breaks.")
	case errors.Is(err, connected.ErrInvalidProgram):
		reply(http.StatusBadRequest, api.InvalidRequest, "Check the client ID and the secret. Neither has spaces. The secret has at least 8 characters, and both have at most 2,000.")
	case errors.Is(err, connected.ErrProgramShown):
		reply(http.StatusBadRequest, api.InvalidRequest, "The secret is also in the client ID, the name or the address, where people would see it. Enter it only as the secret.")
	case errors.Is(err, connected.ErrInvalidHeader):
		reply(http.StatusBadRequest, api.InvalidRequest, "The key can't go into this header. The tool's own instructions name the right one, such as X-Api-Key.")
	case errors.Is(err, connected.ErrInvalidLevel):
		reply(http.StatusBadRequest, api.InvalidRequest, "Choose allowed, needs approval or blocked.")
	case errors.Is(err, connected.ErrKeyShown):
		reply(http.StatusBadRequest, api.InvalidRequest, "The key is also in the name, the address or the header, where people would see it. Enter it only as the key.")
	case errors.Is(err, addresses.ErrInvalid):
		reply(http.StatusBadRequest, api.InvalidRequest, "The address must look like https://tool.example.com/mcp, without a password or a question mark in it.")
	case errors.Is(err, addresses.ErrUnsafe):
		reply(http.StatusBadRequest, api.InvalidRequest, "The server may not connect to this address. Use a public address that starts with https://, or ask the server's administrator to allow it with TOOLS_LOCAL_ADDRESSES.")
	case errors.Is(err, connected.ErrNameTaken):
		reply(http.StatusConflict, api.ToolNameTaken, "This workspace already has a tool with that name. Choose another one.")
	case errors.Is(err, connected.ErrTooMany):
		reply(http.StatusConflict, api.TooManyTools, "This workspace has 20 tools, and more aren't possible. Remove one first.")
	case errors.Is(err, connected.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This tool isn't connected any more.")
	case errors.Is(err, connected.ErrNoAction):
		reply(http.StatusConflict, api.ToolChanged, "The tool doesn't have this action any more. Nothing was saved.")
	case errors.Is(err, connected.ErrActionChanged):
		reply(http.StatusConflict, api.ToolChanged, "The tool changed this action in the meantime, so nothing was saved. Look at it again, then choose.")
	case errors.Is(err, connected.ErrKeyChanged):
		reply(http.StatusConflict, api.ToolChanged, "Someone replaced the key during the check. Check the tool again.")
	case errors.Is(err, connected.ErrOneAtATime):
		reply(http.StatusTooManyRequests, api.ToolCheckBusy, "You already check a tool. Wait until that ends, then try again.")
	case errors.Is(err, connected.ErrChecksHere), errors.Is(err, connected.ErrTooManyChecks):
		reply(http.StatusTooManyRequests, api.ToolCheckBusy, "Others are checking tools right now. Try again in a minute.")
	case errors.Is(err, connected.ErrStopping):
		reply(http.StatusServiceUnavailable, api.ServerStopping, "The server is restarting. Try again in a moment.")
	default:
		writeProblem(w, err)
	}
}

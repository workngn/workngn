package httpapi

import (
	"encoding/json"
	"maps"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"workbench/internal/api"
)

// The runner and account requests have their own credentials. The remaining
// exclusions are workspace requests that take passwords, keys or sign-in codes.
func outsideWorkspaceChanges(id string) bool {
	switch id {
	case "signUp", "changeName", "signIn", "signOut", "requestPasswordReset", "resetPassword",
		"useOneTimeCode", "addPassword", "changePassword", "changeEmail", "sendEmailLinkAgain",
		"giveUpEmail", "confirmEmail", "deleteAccount", "deleteWorkspace", "lookUpInvitation", "acceptInvitation":
		return true
	case "lookUpPairing", "claimPairing", "addAgentSecret", "replaceAgentSecret", "deleteAgentSecret",
		"replaceConnectedToolKey", "startConnectedToolSignIn", "finishConnectedToolSignInInApp",
		"connectAIService", "replaceAIKey":
		return true
	}
	return false
}

// Removing something that's already gone succeeds. Clearing the inbox
// uses a cursor, so the item itself need not exist.
var unchangedSuccess = map[string]string{
	"removeConnectedTool {toolId}": "204", "cancelInvitation {invitationId}": "204",
	"removeAIService {serviceId}": "204", "takeSkill {skillId}": "200",
	"unshareAgent {personId}": "200", "removeMember {personId}": "204",
	"deleteFile {fileId}": "204", "clearInbox upTo missing": "200",
	"changeTicket removeLabelIds missing": "200",
}

func workspaceExamples(t *testing.T) (*browser, *strings.Replacer) {
	b, _, ws, general := twoInAcme(t)
	channel := strings.TrimPrefix(general, ws+"/channels/")
	b.expect("POST", general+"/messages", newMessage(1, "Hello"), 201, "")
	project := b.createProject(ws, "APP", channel)
	p := ws + "/projects/" + project
	ticket := b.createTicket(p, `{"id":"`+newID()+`","title":"First"}`)
	other := b.createTicket(p, `{"id":"`+newID()+`","title":"Second"}`)
	computer := b.connected(ws).id
	agent := b.newAgent(ws, "Helper", computer).Id
	person := b.members(ws)["Bo"].Id
	run := b.waitingRun(ticket.Id, agent)
	b.changedFile(run, "app.go")
	comment := newID()
	b.expect("POST", ws+"/runs/"+run+"/comments", `{"id":"`+comment+`","text":"Review"}`, 200, "")
	var suggestion string
	if err := b.pool.QueryRow(t.Context(), `
		INSERT INTO ticket_suggestions (workspace_id, ticket_id, run_id, title, old_title)
		SELECT workspace_id, id, $2, 'New', title FROM tickets WHERE id = $1 RETURNING id::text`, ticket.Id, run).Scan(&suggestion); err != nil {
		t.Fatal(err)
	}
	return b, strings.NewReplacer(
		"{workspaceId}", strings.TrimPrefix(ws, "/api/v1/workspaces/"), "{commentId}", comment, "{suggestionId}", suggestion,
		"{fileId}", newID(), "{invitationId}", newID(), "{itemId}", inboxItem,
		"{personId}", person, "{ana}", person, "{channelId}", channel, "{messageId}", messageID(1), "{emoji}", thumbsUp,
		"{projectId}", project, "{ticketId}", ticket.Id, "{otherId}", other.Id, "{kind}", "blocks", "{labelId}", b.createLabel(p, "Bug"),
		"{agentId}", agent, "{computerId}", computer, "{myComputerId}", computer, "{runId}", run,
		"{skillId}", b.newSkill(ws, "tests").Id, "{number}", "1", "{serviceId}", b.connectAI(ws, "anthropic").Id,
		"{toolId}", b.askTool("POST", ws+"/connected-tools", newTool(b, "Tool"), "201").Id)
}

func TestWrongWorkspaceRequests(t *testing.T) {
	start := time.Now()
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, fill := workspaceExamples(t)
	snapshot := rowVersions(t, b)
	before := snapshot()
	params := regexp.MustCompile(`\{(\w+)\}`)
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			request := method + " " + path
			// fromComputers names the runner routes. onlyReads names searches
			// and lookups that use POST to keep private words out of URLs.
			if method == "GET" || fromComputers[request] || onlyReads[request] != "" || outsideWorkspaceChanges(op.OperationID) {
				continue
			}
			t.Run(op.OperationID, func(t *testing.T) {
				body := fill.Replace(changes[request].body)
				if op.OperationID == "changeTicket" {
					body = "{}" // Change just the field under test.
				}
				if op.OperationID == "createWorkspace" {
					body = `{"name":"New"}`
				}
				check := func(what, address, data string) {
					t.Helper()
					got := b.read(method, address, data)
					if now := snapshot(); now != before {
						t.Errorf("%s changed the database", what)
						before = now
					}
					checkRefusal(t, op.OperationID, what, got)
				}
				address := fill.Replace(path)
				for _, param := range params.FindAllString(path, -1) {
					bad := []string{"bad-id", newID(), "%00"}
					switch param {
					case "{emoji}", "{kind}":
						bad = []string{"unknown", "%00"}
					case "{number}":
						bad = []string{"-1", "999999999999999999999"}
					}
					for _, value := range bad {
						check(param, fill.Replace(strings.Replace(path, param, value, 1)), body)
					}
				}
				// Routes without a JSON body ignore it or accept any bytes as a
				// file. Use a missing resource there so even an empty request is safe.
				// Older pages can also make an invitation without a body.
				target := address
				jsonBody := op.RequestBody != nil && op.RequestBody.Value.Content["application/json"] != nil
				if !jsonBody {
					target = fill.Replace(params.ReplaceAllString(path, newID()))
				}
				empty := target
				if op.OperationID == "createInvitation" {
					empty = strings.Replace(path, "{workspaceId}", newID(), 1)
				}
				check("empty", empty, "")
				check("array", target, "[]")
				check("null", target, "null")
				// Also send fields the operation doesn't know. Below, exercise the
				// real fields and limits wherever the operation has them.
				for reason, data := range map[string]string{
					"unknown choice": `{"choice":"unknown"}`,
					"too long":       `{"longText":"` + strings.Repeat("x", bodyLimit+1) + `"}`,
					"null character": `{"badText":"a\u0000b"}`,
					"bad ID":         `{"otherId":"bad-id"}`,
					"missing ID":     `{"otherId":"` + newID() + `"}`,
					"out of range":   `{"number":999999999999999999999}`,
				} {
					check(reason, target, data)
				}
				if op.OperationID == "uploadFile" {
					b.header.Set("Workbench-File-Name", strings.Repeat("a", 256))
					defer b.header.Del("Workbench-File-Name")
					check("long filename", address, "x")
				}
				if !jsonBody {
					return
				}
				schema := op.RequestBody.Value.Content["application/json"].Schema.Value
				fields := map[string]any{}
				if body != "" {
					if err := json.Unmarshal([]byte(body), &fields); err != nil {
						t.Fatal(err)
					}
				}
				wrongFields(op.OperationID, schema, fields, func(label string, data map[string]any) {
					if op.OperationID == "addConnectedTool" && label == "name null character" {
						return // it's allowed: package visible takes such a character out of the name
					}
					encoded, err := json.Marshal(data)
					if err != nil {
						t.Fatal(err)
					}
					check(label, address, string(encoded))
				})
			})
		}
	}
	if time.Since(start) > 30*time.Second {
		t.Error("took more than 30 seconds")
	}
}

func checkRefusal(t *testing.T, id, what, got string) {
	t.Helper()
	status, reply, _ := strings.Cut(got, " ")
	if want := unchangedSuccess[id+" "+what]; want != "" && status == want {
		return
	}
	var problem api.Problem
	if err := json.Unmarshal([]byte(reply), &problem); err != nil || !problem.Code.Valid() || problem.Code == api.ServerError ||
		len(strings.Fields(problem.Message)) < 3 || !strings.HasSuffix(problem.Message, ".") {
		t.Errorf("%s: %s without a readable problem (%s)", what, status, problem.Code)
		return
	}
	switch status {
	case "400", "404", "409", "413":
		return
	case "403":
		// The run has no computer owner. An unknown agent grants no rights.
		if id == "decideRun" && problem.Code == api.NotYours || id == "changeTicket" && problem.Code == api.AgentNotAllowed {
			return
		}
	}
	t.Errorf("%s: %s %s", what, status, problem.Message)
}

// Each insert or update makes a new row version. Compare those and their
// locations, so we also notice deletes without reading any private columns.
func rowVersions(t *testing.T, b *browser) func() string {
	var query string
	err := b.pool.QueryRow(t.Context(), `
		SELECT string_agg(format('SELECT tableoid, ctid, xmin FROM public.%I', tablename), ' UNION ALL ')
		FROM pg_tables WHERE schemaname = 'public'`).Scan(&query)
	if err != nil {
		t.Fatal(err)
	}
	return func() string {
		var state string
		if err := b.pool.QueryRow(t.Context(), "SELECT string_agg(r::text, ',' ORDER BY r::text) FROM ("+query+") r").Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
}

// Start with a working request and change one field. A new ID supplied by
// the caller is valid on creation, so only try missing IDs for references.
func wrongFields(id string, schema *openapi3.Schema, fields map[string]any, send func(string, map[string]any)) {
	for name, ref := range schema.Properties {
		try := func(reason string, value any) {
			data := maps.Clone(fields)
			data[name] = value
			if name == "descriptionVersion" {
				data["description"] = "New"
			}
			if name == "titleFrom" {
				data["title"] = "New"
			}
			send(name+" "+reason, data)
		}
		s := ref.Value
		if len(s.AllOf) == 1 {
			s = s.AllOf[0].Value
		}
		if len(s.Enum) > 0 {
			try("choice", "unknown")
		}
		if s.Type.Is("integer") {
			try("negative", -1)
			try("overflow", json.Number("999999999999999999999"))
		}
		if name == "people" || name == "files" || strings.HasSuffix(name, "Ids") {
			try("malformed", []string{"bad-id"})
			try("missing", []string{newID()})
		}
		if s.Type.Is("string") {
			if name == "id" || strings.HasSuffix(name, "Id") || name == "upTo" {
				try("malformed", "bad-id")
				if name != "id" && name != "requestId" && name != "messageId" {
					try("missing", newID())
				}
			}
			// A stop confirmation is ignored if no running agent would be stopped.
			if name != "stop" {
				try("null character", "a\x00b")
			}
			if n := textLimit(id, name); n > 0 {
				try("too long", strings.Repeat("a", n+1))
			}
		}
		if name == "content" {
			for _, description := range []string{"a\x00b", strings.Repeat("a", 301)} {
				try("description", map[string]any{"description": description, "instructions": "Read", "files": []string{}})
			}
		}
		if id == "changeAgent" && name == "computerId" {
			for _, to := range []string{"bad-id", newID()} {
				try("to", map[string]string{"from": "", "to": to})
			}
		}
		if id == "changeAgent" && (name == "name" || name == "instructions") {
			from := ""
			if name == "name" {
				from = "Helper"
			}
			for _, to := range []string{"a\x00b", strings.Repeat("a", textLimit(id, name)+1)} {
				try("to", map[string]string{"from": from, "to": to})
			}
		}
		if name == "price" {
			try("negative", map[string]int{"input": -1, "output": 1})
		}
		if name == "kinds" {
			try("choice", []map[string]string{{"kind": "unknown"}})
		}
	}
}

// OpenAPI describes the fields. The limits are in the services.
func textLimit(id, name string) int {
	switch name {
	case "name":
		switch id {
		case "createLabel", "changeLabel":
			return 30
		case "createSkill":
			return 64
		case "addConnectedTool":
			return 40
		}
		return 80
	case "welcome", "title", "model":
		return 200
	case "text", "instructions", "description":
		return 10000
	case "prefix":
		return 6
	case "source":
		return 300
	}
	return 0
}

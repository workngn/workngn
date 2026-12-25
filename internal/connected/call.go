package connected

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"workbench/internal/mcp"

	"github.com/jackc/pgx/v5"

	"workbench/internal/known"
	"workbench/internal/secrets"
)

const (
	callLimit = 60 * time.Second // for one call
)

// Call is one action, with everything that is sent.
type Call struct {
	ToolID, Action string
	Fields         string          // from mcp.CleanFields
	Schema         json.RawMessage // what the action takes, as the run keeps it
	Older          bool            // which version of the protocol the tool spoke when the agent started
}

// End says what became of a call.
type End string

const (
	Done    End = "done"
	Failed  End = "failed"  // surely not done, or the tool says that it didn't work
	Unknown End = "unknown" // it was sent, and there is no clear answer
)

// Call makes one call, and never a second time. The caller has written it down and checked every right. The
// text is for the agent: what the tool said, without the key.
func (s *Service) Call(ctx context.Context, workspaceID string, call Call) (End, string) {
	var tool stored
	var key secrets.Text
	rows, _ := s.db.Query(ctx, selectTools+" AND t.id = $2", workspaceID, call.ToolID) // CollectExactlyOneRow reports the error
	tool, err := pgx.CollectExactlyOneRow(rows, s.scan(workspaceID))
	if err == nil {
		key, err = s.box.Open(placeOf(workspaceID, tool.Tool), tool.sealed)
	}
	if err != nil {
		return Failed, "The tool can't be used any more. Go on without it."
	}
	// If the computer hangs up, we still want to know how it ended.
	asking, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	defer context.AfterFunc(s.running, cancel)()
	return s.client.call(asking, target{address: tool.Address, header: tool.Header, key: key}, call)
}

func (c client) call(ctx context.Context, to target, call Call) (End, string) {
	limit := callLimit
	if c.callLimit > 0 {
		limit = c.callLimit
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	t := &talk{client: c, to: to, left: answerLimit, version: mcp.Newest}
	if call.Older {
		if problem := t.greet(ctx); problem != Works {
			return Failed, notReached
		}
		defer t.leave()
	} else {
		t.extra = headersFor(call)
	}
	got, status, problem := t.ask(ctx, "tools/call", map[string]any{"name": call.Action, "arguments": json.RawMessage(call.Fields)})
	hide := known.New(to.key.Reveal())
	switch {
	case problem == KeyRefused || problem == NotPermitted:
		return Failed, "The tool didn't permit this. Go on without it."
	case problem == Busy:
		return Failed, "The tool is busy. Go on without it."
	case problem == Moved, problem != Works && !t.sent.Load():
		return Failed, notReached
	case problem != Works:
		return Unknown, notKnown
	case got.Error != nil:
		return Failed, "The tool answered with an error: " + mcp.ForAgent(hide, got.Error.Message)
	case status >= 400:
		return Failed, notReached
	}
	text, ok, clear := mcp.Read(hide, got.Result)
	if !clear {
		return Unknown, notKnown
	}
	if !ok {
		return Failed, "The tool says that it didn't work: " + text
	}
	return Done, text
}

const (
	notReached = "The tool can't be reached. Nothing was done. Go on without it."
	notKnown   = "There was no clear answer, so nobody knows if this happened. Don't try it again. Go on with your work."
)

func headersFor(call Call) http.Header {
	header := http.Header{}
	header.Set("Mcp-Name", inHeader(call.Action))
	var schema any
	from := json.NewDecoder(strings.NewReader(call.Fields))
	from.UseNumber()
	var fields any
	if json.Unmarshal(call.Schema, &schema) != nil || from.Decode(&fields) != nil {
		return header
	}
	list, _ := mcp.HeadersIn(schema)
	for _, one := range list {
		value := fields
		for _, step := range one.Path {
			inner, _ := value.(map[string]any)
			value = inner[step]
		}
		switch value.(type) {
		case string, bool, json.Number:
			header.Set("Mcp-Param-"+one.Name, inHeader(fmt.Sprint(value)))
		}
	}
	return header
}

func inHeader(text string) string {
	odd := strings.ContainsFunc(text, func(letter rune) bool { return letter < ' ' || letter > '~' })
	if odd || strings.TrimSpace(text) != text || strings.HasPrefix(text, "=?base64?") && strings.HasSuffix(text, "?=") {
		return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(text)) + "?="
	}
	return text
}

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

	"workbench/internal/known"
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

// SetCallLimitForTest shortens the wait for a pretend tool before a test makes calls.
func (s *Service) SetCallLimitForTest(limit time.Duration) {
	s.client.callLimit = limit
}

// Call makes one call, and never a second time. The caller has written it down and checked every right. The
// text is for the agent: what the tool said, without the key.
func (s *Service) Call(ctx context.Context, workspaceID string, call Call) (End, string) {
	// If the computer hangs up, we still want to know how it ended.
	asking, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	defer context.AfterFunc(s.running, cancel)()
	tool, err := s.read(asking, workspaceID, call.ToolID)
	if err != nil {
		return Failed, notUsable
	}
	key, problem, err := s.keyOf(asking, workspaceID, tool, "")
	if err != nil {
		return Failed, notUsable
	}
	if problem != Works {
		return Failed, withoutKey(problem)
	}
	to := target{address: tool.Address, header: tool.Header, key: key}
	if tool.Program != nil {
		to.hide = tool.Program.Secret
	}
	end, text, refused := s.client.call(asking, to, call)
	if !refused || !tool.SignedIn {
		return end, text
	}
	// The tool refused the access before it looked at the call, so nothing was done. This is the only case in which
	// a call goes out again: once, with a new access.
	key, problem, err = s.keyOf(asking, workspaceID, tool, key.Reveal())
	if err != nil {
		return Failed, notUsable
	}
	if problem == Works {
		to.key = key
		if end, text, refused = s.client.call(asking, to, call); !refused {
			return end, text
		}
		problem = SignInEnded
		if err := s.endSignIn(asking, workspaceID, tool); err != nil {
			return Failed, notUsable
		}
	}
	return Failed, withoutKey(problem)
}

func withoutKey(problem Problem) string {
	if problem == SignInEnded {
		return "An owner of the workspace has to sign in to this tool again. Nothing was done. Go on without it."
	}
	return notReached
}

// call also says whether the tool refused the key.
func (c client) call(ctx context.Context, to target, call Call) (end End, text string, refused bool) {
	limit := callLimit
	if c.callLimit > 0 {
		limit = c.callLimit
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	t := c.talkTo(to)
	if call.Older {
		if problem := t.greet(ctx); problem != Works {
			return Failed, notReached, problem == KeyRefused
		}
		defer t.leave()
	} else {
		t.extra = headersFor(call)
	}
	got, status, problem := t.ask(ctx, "tools/call", map[string]any{"name": call.Action, "arguments": json.RawMessage(call.Fields)})
	hide := known.New(to.key.Reveal(), to.hide.Reveal())
	switch {
	case problem == KeyRefused || problem == NotPermitted:
		return Failed, "The tool didn't permit this. Go on without it.", problem == KeyRefused
	case problem == Busy:
		return Failed, "The tool is busy. Go on without it.", false
	case problem == Moved, problem != Works && !t.sent.Load():
		return Failed, notReached, false
	case problem != Works:
		return Unknown, notKnown, false
	case got.Error != nil:
		return Failed, "The tool answered with an error: " + mcp.ForAgent(hide, got.Error.Message), false
	case status >= 400:
		return Failed, notReached, false
	}
	text, ok, clear := mcp.Read(hide, got.Result)
	if !clear {
		return Unknown, notKnown, false
	}
	if !ok {
		return Failed, "The tool says that it didn't work: " + text, false
	}
	return Done, text, false
}

const (
	notUsable  = "The tool can't be used any more. Go on without it."
	notReached = "The tool can't be reached. Nothing was done. Go on without it."
	notKnown   = "There was no clear answer, so nobody knows if this happened. Check before you try it again. If you can't check, go on without trying again."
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

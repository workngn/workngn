package workspace

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"workbench/internal/api"
)

func wholeTaskDesk(answer api.WorkspaceAnswer) *Desk {
	return &Desk{clean: strings.TrimSpace, ask: func(context.Context, api.NewWorkspaceRequest) (api.WorkspaceAnswer, error) {
		return answer, nil
	}}
}

func TestWholeTaskLength(t *testing.T) {
	for _, c := range []struct {
		name, field string
		limit       int
	}{
		{"comment", "text", 4000}, {"create_ticket", "title", 200}, {"create_ticket", "description", 10000},
		{"suggest_change", "ticket", 200}, {"suggest_change", "title", 200}, {"suggest_change", "description", 10000},
		{"suggest_change", "add_label", 30}, {"suggest_change", "remove_label", 30},
		{"search_messages", "words", 200}, {"search_tickets", "words", 200}, {"read_ticket", "name", 200}, {"read_thread", "message", 200},
	} {
		d := wholeTaskDesk(api.WorkspaceAnswer{State: api.WorkspaceAnswerStateDone})
		args := object{"title": "Next", "ticket": "APP-1"}
		args[c.field] = strings.Repeat("界", c.limit)
		raw, _ := json.Marshal(args)
		if text, ok := d.use(t.Context(), c.name, raw); !ok {
			t.Errorf("%s at limit: %s", c.field, text)
		}
		d.ask = func(context.Context, api.NewWorkspaceRequest) (api.WorkspaceAnswer, error) {
			t.Errorf("%s.%s reached server", c.name, c.field)
			return api.WorkspaceAnswer{}, ErrWrong
		}
		args[c.field] = strings.Repeat("界", c.limit+300)
		raw, _ = json.Marshal(args)
		text, ok := d.use(t.Context(), c.name, raw)
		if ok || !strings.Contains(text, c.field) || !strings.Contains(text, fmt.Sprint(c.limit+300)) || !strings.Contains(text, fmt.Sprint(c.limit)) {
			t.Errorf("%s.%s: %s", c.name, c.field, text)
		}
	}
}

func TestWholeTaskSearch(t *testing.T) {
	for _, name := range []string{"search_messages", "search_tickets"} {
		args := json.RawMessage(`{"words":"blue door"}`)
		answer := api.WorkspaceAnswer{State: api.WorkspaceAnswerStateDone, Messages: []api.MessageForAgent{}, Tickets: []api.TicketForAgent{}}
		text, ok := wholeTaskDesk(answer).use(t.Context(), name, args)
		if !ok || !strings.Contains(text, "blue door") || !strings.Contains(text, "None of the "+strings.TrimPrefix(name, "search_")) {
			t.Errorf("%s: %s", name, text)
		}
		answer.More = true
		count := 20
		if name == "search_messages" {
			answer.Messages = make([]api.MessageForAgent, count)
		} else {
			count = 10
			answer.Tickets = make([]api.TicketForAgent, count)
		}
		text, ok = wholeTaskDesk(answer).use(t.Context(), name, args)
		if !ok || !strings.Contains(text, fmt.Sprintf("first %d", count)) || !strings.Contains(text, `"thereIsMore": true`) || !strings.Contains(text, fromPeople) {
			t.Errorf("%s did not explain partial results", name)
		}
	}
}

func TestWholeTaskLimits(t *testing.T) {
	d := wholeTaskDesk(api.WorkspaceAnswer{State: api.WorkspaceAnswerStateLimit})
	for name, want := range map[string]string{
		"search_messages": "100 lookups", "search_tickets": "100 lookups",
		"read_ticket": "100 lookups", "read_thread": "100 lookups",
		"comment": "5 comments", "create_ticket": "10 tickets", "suggest_change": "10 suggestions",
	} {
		text, ok := d.use(t.Context(), name, json.RawMessage(`{"words":"pay","name":"APP-1","message":"id","text":"Hi","title":"Next","ticket":"APP-2"}`))
		if ok || !strings.Contains(text, want) || !strings.Contains(text, "again won't help") || !strings.Contains(text, "without it") {
			t.Errorf("%s: %s", name, text)
		}
	}
}

// The agent hears what it can correct, and when another try can help.
func TestWholeTaskRefusals(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"suggest_change", ErrWrong, "status and priority"},
		{"read_ticket", context.DeadlineExceeded, "try once more later"},
		{"comment", context.DeadlineExceeded, "Don't try it again"},
	} {
		d := &Desk{clean: strings.TrimSpace, ask: func(context.Context, api.NewWorkspaceRequest) (api.WorkspaceAnswer, error) {
			return api.WorkspaceAnswer{}, c.err
		}}
		text, ok := d.use(t.Context(), c.name, json.RawMessage(`{"ticket":"APP-2","status":"open","name":"APP-2","text":"Hi"}`))
		if ok || !strings.Contains(text, c.want) {
			t.Errorf("%s: %s", c.name, text)
		}
	}
}

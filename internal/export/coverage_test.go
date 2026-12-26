package export

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestExportCoverage(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	shapes := map[string]any{
		"Message": message{}, "Ticket": ticket{}, "Person": member{}, "Channel": channel{}, "Project": project{},
		"Label": label{}, "AskedAgent": asked{}, "AnswerBase": answer{},
		"File": attached{}, "Reaction": reaction{}, "Author": person{}, "Assignee": assignee{}, "TicketLink": link{},
	}
	omitted := map[string]string{
		"Channel.joined":            "Personal membership",
		"Channel.notify":            "Personal preferences",
		"Channel.private":           "Always false",
		"Message.number":            "Gaps can reveal private activity. Messages are in order.",
		"Message.unreached":         "Only for the sender",
		"Message.replyCount":        "Count replies",
		"Message.lastReplyAt":       "Read the last reply",
		"Message.run":               "Run details can identify a private ticket",
		"Project.homeChannelId":     "homeChannel is unique",
		"Ticket.projectId":          "The file holds one project",
		"Ticket.channelId":          "channel is unique",
		"Ticket.number":             "In the name, such as APP-12",
		"Ticket.labelIds":           "In labelDetails",
		"Ticket.version":            "Edit counter",
		"Ticket.descriptionVersion": "Edit counter",
		"Ticket.blocked":            "Can reveal a private blocker",
		"Ticket.awaitingDecision":   "Live run state",
		"Ticket.needsAttention":     "Live run state",
	}
	for schema, shape := range shapes {
		fields := map[string]bool{}
		for _, f := range reflect.VisibleFields(reflect.TypeOf(shape)) {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if f.IsExported() && name != "" && name != "-" {
				fields[name] = true
			}
		}
		for name := range doc.Components.Schemas[schema].Value.Properties {
			key := schema + "." + name
			if key == "Message.byAgent" {
				name = "agent"
			}
			reason, excluded := omitted[key]
			if excluded {
				delete(omitted, key)
			}
			if fields[name] && excluded {
				t.Errorf("%s is both included and excluded", key)
			}
			if !fields[name] && strings.TrimSpace(reason) == "" {
				t.Errorf("%s has no export field or reason for leaving it out", key)
			}
		}
	}
	for key := range omitted {
		t.Errorf("obsolete omission %s", key)
	}
}

func TestPortableNames(t *testing.T) {
	for _, name := range []string{"con.json", "NUL .txt", "CONOUT$.txt", "CONIN$", "COM¹.log", "LPT9", "...", "x\x01y", strings.Repeat("計", 100) + ".png"} {
		got := safeName(name)
		if got == name || got == "" || len(got) > 180 || strings.ContainsRune(got, '\x01') || strings.TrimRight(got, ". ") != got {
			t.Errorf("%q became %q", name, got)
		}
	}
}

func TestChannelPaths(t *testing.T) {
	used := map[string]bool{}
	paths := map[string]bool{}
	for i, name := range []string{"con", "_con", "A", "a", "ς", "σ", strings.Repeat("計", 80), strings.Repeat("計", 79) + "画"} {
		file := channelFile(name, fmt.Sprint(i), used)
		key := strings.ToUpper(file)
		if paths[key] || len(file) > 255 || !utf8.ValidString(file) || key == "CON.JSON" {
			t.Errorf("unsafe or duplicate name %q", file)
		}
		paths[key] = true
	}
}

// The file explains itself, and the guide says the same before somebody downloads it.
func TestExportGuide(t *testing.T) {
	guide, err := os.ReadFile("../../docs/guides/export.md")
	if err != nil {
		t.Fatal(err)
	}
	for where, text := range map[string]string{"README.txt": readme + leftOut, "the guide": string(guide)} {
		text = strings.ToLower(text)
		for _, part := range []string{
			"workspace.json", "channels/", "tickets/", "files/", "deleted person", "original", "mentions", "<@person:id>", "<@agent:id>",
			"private channels and direct messages", "tickets of private channels", "history of tickets", "skills", "email addresses", "passwords", "based on",
		} {
			if !strings.Contains(text, part) {
				t.Errorf("%s doesn't mention %q", where, part)
			}
		}
	}
}

func TestPublicMentions(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000001"
	token := "<@agent:" + id + ">"
	names := directory{token: {ID: id, Name: "Helper"}, "<@person:10000000-0000-0000-0000-000000000002>": {Name: "Other"}}
	got := names.mentions(token + " " + token + " <@person:" + id + ">")
	if len(got) != 1 || got[0] != names[token] {
		t.Fatal(got)
	}
}

func TestShorteningKeepsUsableNames(t *testing.T) {
	for _, name := range []string{strings.Repeat(".", 181) + "x", strings.Repeat(" ", 181) + "x", "CON" + strings.Repeat(" ", 180) + "x.txt"} {
		if got := safeName(name); got == "" || got == "CON.txt" {
			t.Errorf("%q shortened to %q", name, got)
		}
	}
}

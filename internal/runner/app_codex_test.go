//go:build darwin || linux

package runner

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"workbench/internal/api"
)

func appCodex(t *testing.T) *session {
	w := connected(t)
	w.runner.real, w.runner.codexOn, w.runner.home = true, true, t.TempDir()
	w.connects(api.ToolCodex)
	return w
}

func TestAppCodexConsent(t *testing.T) {
	for _, reply := range []string{"no", "stop", "stale", "plain", "changed", "yes"} {
		t.Run(reply, func(t *testing.T) {
			w := appCodex(t)
			_, connection, err := w.runner.codexIDs("APP-1")
			if err != nil {
				t.Fatal(err)
			}
			file := rememberedProfile(t, w.runner, connection)
			w.startApp(t, "codex-forget")
			w.waitFor(`"kind":"codexQuestion"`)
			m := w.lines()[0]
			challenge, _ := m["challenge"].(string)
			if m["action"] != "forget" || m["ticket"] != "" || len(challenge) != 64 || !strings.Contains(fmt.Sprint(m["risks"]), "Acme") {
				t.Fatal("missing revocation details")
			}
			switch reply {
			case "stop":
				w.typeLine(`{"kind":"stop"}`)
			case "plain":
				w.typeLine(saysYes)
			default:
				if reply == "changed" {
					w.save(t, false)
				}
				if reply == "stale" {
					challenge = strings.Repeat("0", 64)
				}
				w.typeLine(fmt.Sprintf(`{"kind":"answer","yes":%t,"challenge":%q}`, reply != "no", challenge))
			}
			err = w.end()
			_, statErr := os.Stat(file)
			if reply == "yes" {
				if err != nil || !os.IsNotExist(statErr) {
					t.Fatal("forget failed", err, statErr)
				}
			} else if statErr != nil {
				t.Fatal("lost the owner's profile", reply)
			}
		})
	}
}

func TestAppCodexTicket(t *testing.T) {
	w := appCodex(t)
	w.startApp(t, "codex-approve", "APP-1")
	w.waitFor(`"kind":"codexQuestion"`)
	m := w.lines()[0]
	if m["ticket"] != "APP-1" || m["tool"] != "codex" || m["action"] != "approve" {
		t.Fatal("wrong approval")
	}
	for _, want := range []string{"Acme", w.server.address, "30 minutes", "credits", "Feedback", "OpenAI", "one run"} {
		if !strings.Contains(fmt.Sprint(m["risks"]), want) {
			t.Error("missing", want)
		}
	}
	w.typeLine(saysYes)
	if w.end() == nil || !strings.Contains(w.text(), `"reason":"refused"`) {
		t.Fatal("accepted a plain answer")
	}
}

func TestAppCodexDisabled(t *testing.T) {
	for _, mode := range []string{"off", "pretend", "disconnected", "extra", "bad", "absent"} {
		t.Run(mode, func(t *testing.T) {
			w := appCodex(t)
			args := []string{"APP-1"}
			switch mode {
			case "off":
				w.runner.codexOn = false
			case "pretend":
				w.runner.real = false
			case "disconnected":
				w.connects(api.ToolClaude)
			case "extra":
				args = append(args, "--cancel")
			case "bad":
				args = []string{"APP-1\n"}
			case "absent":
				args = nil
			}
			w.startApp(t, "codex-approve", args...)
			if w.end() == nil || strings.Contains(w.text(), "codexQuestion") {
				t.Fatal("unexpected approval")
			}
		})
	}
}

//go:build darwin || linux

package codex

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/runner/tool"
)

func reserve(t *testing.T, c *Tool, folder string) {
	t.Helper()
	c.ChatGPT = true
	c.LoginID = strings.Repeat("a", 64)
	if folder == "" {
		folder = filepath.Join("pending", c.LoginID)
	}
	writeFile(t, filepath.Join(c.Home, folder, "ticket"), c.LoginID)
	writeFile(t, filepath.Join(c.Home, folder, "account"), accountMark(c.LoginID, "ana@example.test"))
	writeFile(t, filepath.Join(c.Home, folder, "auth.json"), "{}")
}

func TestChatGPTAccount(t *testing.T) {
	t.Parallel()
	for _, resume := range []bool{false, true} {
		t.Run(fmt.Sprintf("resume=%t", resume), func(t *testing.T) {
			t.Parallel()
			codex, job := aJob(t, "says Hello.")
			job.APIKey = nil
			folder := ""
			if resume {
				job.Session, job.SessionOf, job.GoesOn = "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d", tool.Codex, true
				aSession(t, codex.Home, job.Session)
				folder = "earlier"
			}
			reserve(t, &codex, folder)
			if folder == "" {
				folder = job.Run
			}
			file := filepath.Join(codex.Home, folder, "auth.json")
			changes(t, codex.Home, "account/request", object{"method": "account/updated", "params": object{"authMode": "chatgpt"}})
			_, end := run(t, codex, job)
			if end.State != tool.Finished || end.Message != "Hello." {
				t.Errorf("managed sign-in failed: %s", end.Reason)
			}
			if _, err := os.Stat(file); err != nil {
				t.Error("the managed sign-in was removed")
			}
			if _, err := os.Stat(filepath.Join(codex.Home, "signed-in")); !errors.Is(err, fs.ErrNotExist) {
				t.Error("asked Codex to sign in with a key")
			}
		})
	}
}

func TestChatGPTRefusesOtherAccounts(t *testing.T) {
	t.Parallel()
	const private = "private account details"
	for name, change := range map[string]struct {
		where  string
		fields object
	}{
		"no account":            {"account/read", object{"account": nil}},
		"different email":       {"account/read", object{"account": object{"type": "chatgpt", "email": "someone-else@example.test"}}},
		"missing email":         {"account/read", object{"account": object{"type": "chatgpt"}}},
		"new ChatGPT sign-in":   {"account/updated", object{"authMode": "chatgpt"}},
		"key":                   {"account/read", object{"account": object{"type": "apiKey"}}},
		"outside sign-in":       {"account/read", object{"account": object{"type": "chatgptAuthTokens"}}},
		"unknown":               {"account/read", object{"account": object{"type": private}}},
		"unreadable":            {"account/read", object{"account": private}},
		"does not need sign-in": {"account/read", object{"requiresOpenaiAuth": false}},
		"error":                 {"account/error", object{"message": private}},
		"changed to external":   {"account/updated", object{"authMode": "chatgptAuthTokens"}},
		"changed to key":        {"account/updated", object{"authMode": "apikey"}},
		"missing requirement":   {"account/read", object{"requiresOpenaiAuth": nil}},
		"unreadable change":     {"account/updated", object{"authMode": 17}},
		"external refresh":      {"account/request", object{"id": 1, "method": "account/chatgptAuthTokens/refresh", "params": object{"reason": private}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			codex, job := aJob(t, "never")
			job.APIKey = nil
			reserve(t, &codex, "")
			changes(t, codex.Home, change.where, change.fields)
			events, end := run(t, codex, job)
			if end.State != tool.Failed || end.Reason != tool.SignedOut || end.Cost != 0 || !end.Known() {
				t.Errorf("expected a refusal before any cost, got %s", end.Reason)
			}
			if output := fmt.Sprint(events, end); strings.Contains(output, private) || strings.Contains(output, "@example.test") {
				t.Error("disclosed account details")
			}
			for _, file := range []string{filepath.Join(codex.Home, "signed-in"), filepath.Join(job.Copy, "acted")} {
				if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
					t.Error("tried a key or sent the task")
				}
			}
			if _, err := os.Stat(filepath.Join(codex.Home, "opened")); change.where != "account/updated" && !errors.Is(err, fs.ErrNotExist) {
				t.Error("sent instructions before checking the account")
			}
		})
	}
}

func TestChatGPTWithAPIKey(t *testing.T) {
	t.Parallel()
	codex, job := aJob(t, "never")
	codex.ChatGPT = true
	job.APIKey = func() string { t.Fatal("read a key instead of checking the account"); return "" }
	if !refuses(codex, job) {
		t.Error("allowed a key together with ChatGPT")
	}
}

func TestChatGPTChecksBeforeInstructions(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]struct {
		where  string
		fields object
	}{
		"early answer":       {"early account", object{"requiresOpenaiAuth": true, "account": object{"type": "chatgpt"}}},
		"redirected account": {"config", object{"chatgpt_base_url": "https://example.org/"}},
		"wrong method":       {"config", object{"forced_login_method": "api"}},
		"wrong store":        {"config", object{"cli_auth_credentials_store": "ephemeral"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			codex, job := aJob(t, "never")
			job.APIKey = nil
			reserve(t, &codex, "")
			changes(t, codex.Home, change.where, change.fields)
			_, end := run(t, codex, job)
			if end.State != tool.Failed || end.Reason != tool.WrongStart || end.Cost != 0 || !end.Known() {
				t.Errorf("expected startup to stop before any cost, got %s", end.Reason)
			}
			if _, err := os.Stat(filepath.Join(codex.Home, "opened")); !errors.Is(err, fs.ErrNotExist) {
				t.Error("sent instructions before the checks passed")
			}
		})
	}
}

func TestChatGPTWrongTicket(t *testing.T) {
	c, j := aJob(t, "never")
	j.APIKey = nil
	j.Session, j.SessionOf, j.GoesOn = "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d", tool.Codex, true
	aSession(t, c.Home, j.Session)
	reserve(t, &c, "earlier")
	c.LoginID = strings.Repeat("b", 64)
	if !refuses(c, j) {
		t.Fatal("opened a different ticket's session")
	}
}

func TestOnlyChatGPT(t *testing.T) {
	for input, want := range map[string]bool{
		`{"allowedLoginMethods":["chatgpt"],"allowLocal":true,"network":null}`: true,
		`{"allowedLoginMethods":["chatgpt","apiKey"],"allowLocal":true}`:       false,
		`{"allowedLoginMethods":["chatgpt"],"allowLocal":false}`:               false,
		`{"allowedLoginMethods":["chatgpt"],"allowLocal":true,"hooks":{}}`:     false,
		`{}`:   false,
		`null`: false,
	} {
		if onlyChatGPT([]byte(input)) != want {
			t.Errorf("wrong decision for %s", input)
		}
	}
}

func TestChatGPTDiagnostics(t *testing.T) {
	t.Parallel()
	const marker = "private-provider-marker"
	problem := func(method string) object { return object{"method": method, "message": marker} }
	failure := func(code string) object {
		return object{"turn": object{"id": "turn-1", "status": "failed", "error": object{"message": marker, "codexErrorInfo": code}}}
	}
	for name, test := range map[string]struct {
		task, where string
		fields      object
		reason      tool.Reason
	}{
		"startup":  {"never", "rpc/error", problem("initialize"), tool.WrongStart},
		"config":   {"never", "rpc/error", problem("config/read"), tool.WrongStart},
		"warning":  {"never", "account/request", object{"method": "configWarning", "params": object{"summary": marker}}, tool.WrongStart},
		"thread":   {"never", "rpc/error", problem("thread/start"), tool.WrongStart},
		"model":    {"never", "thread/start", object{"model": marker}, tool.WrongStart},
		"turn":     {"never", "rpc/error", problem("turn/start"), tool.WithError},
		"stderr":   {"no-result " + marker, "", nil, tool.NoResult},
		"provider": {"says Working.", "turn/completed", failure("other"), tool.WithError},
		"expired":  {"says Working.", "turn/completed", failure("unauthorized"), tool.SignedOut},
		"limit":    {"says Working.", "turn/completed", failure("usageLimitExceeded"), tool.UsageLimit},
		"request":  {"asks " + marker, "", nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, j := aJob(t, test.task)
			j.APIKey = nil
			reserve(t, &c, "")
			if test.where != "" {
				changes(t, c.Home, test.where, test.fields)
			}
			events, end := run(t, c, j)
			if end.Reason != test.reason || test.reason != "" && (end.State != tool.Failed || end.Detail == "") {
				t.Errorf("unexpected result %s %s", end.State, end.Reason)
			}
			if strings.Contains(fmt.Sprint(events, end), marker) {
				t.Error("disclosed private diagnostic text")
			}
			if test.reason == tool.SignedOut && end.Detail != "Ask the computer’s owner to sign in for this ticket again. Choose Retry to start from the beginning. A new sign-in cannot resume earlier work." {
				t.Error("didn't explain that a new sign-in must start fresh")
			}
			if (test.where == "turn/completed" || test.reason == tool.NoResult) && end.Message != "Working." {
				t.Error("lost the agent's task output")
			}
		})
	}
}

func TestChatGPTAccountChangeDuringTask(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"chatgpt", "apikey", "chatgptAuthTokens", ""} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			c, j := aJob(t, "account-change "+mode)
			j.APIKey = nil
			reserve(t, &c, "")
			events, end := run(t, c, j)
			if end.State != tool.Failed || end.Reason != tool.SignedOut {
				t.Errorf("continued after a sign-in change: %s %s", end.State, end.Reason)
			}
			if end.Known() || end.Spent != -1 || end.Cost != j.Budget || end.Tokens != nil {
				t.Error("reported complete usage after losing the sign-in")
			}
			if end.Message != "Working." || strings.Contains(fmt.Sprint(events), "After the change.") {
				t.Error("accepted output after losing the sign-in")
			}
		})
	}
}

func TestChatGPTLostFrame(t *testing.T) {
	t.Parallel()
	for name, frame := range map[string]string{
		"oversized":      "oversized",
		"truncated":      `{"method":"account/updated","params":{"authMode":"private-marker"`,
		"empty object":   `{}`,
		"null":           `null`,
		"broken turn":    `{"method":"turn/completed","params":{"turn":"private-marker"}}`,
		"invalid method": `{"method":12,"params":{"data":"private-marker"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, j := aJob(t, "lost-frame "+frame)
			j.APIKey = nil
			reserve(t, &c, "")
			events, end := run(t, c, j)
			if end.State != tool.Failed || end.Reason != tool.WrongStart || end.Detail == "" {
				t.Errorf("continued with an unreadable message: %s %s", end.State, end.Reason)
			}
			if end.Known() || end.Spent != -1 || end.Cost != j.Budget || end.Tokens != nil {
				t.Error("reported complete usage after losing a message")
			}
			output := fmt.Sprint(events, end)
			if end.Message != "Working." || strings.Contains(output, "After the lost frame.") || strings.Contains(output, "private-marker") {
				t.Error("showed private details or accepted later output")
			}
		})
	}
}

func TestChatGPTExtraNotifications(t *testing.T) {
	t.Parallel()
	// "good" includes a new notification where "item" isn't a work item.
	c, j := aJob(t, "good")
	j.APIKey = nil
	reserve(t, &c, "")
	_, end := run(t, c, j)
	if end.State != tool.Finished || end.Message != "All done." || !end.Known() {
		t.Errorf("stopped on a valid notification: %s %s", end.State, end.Reason)
	}
}

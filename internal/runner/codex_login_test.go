package runner

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/codex"
)

func TestChatGPTReservation(t *testing.T) {
	r := &Runner{store: store{t.TempDir()}}
	if _, err := r.loginFor("APP-1"); err == nil {
		t.Fatal("allowed when disconnected")
	}
	c := saved{Server: "https://example.org", Key: newKey()}
	if err := r.store.save(c); err != nil {
		t.Fatal(err)
	}
	first, profile, err := r.codexIDs("APP-1")
	if err != nil || first == "" || profile != fmt.Sprintf("%x", sha256.Sum256([]byte("codex-profile\x00"+c.Key.reveal()))) {
		t.Fatal("wrong profile for the connection")
	}
	if again, err := r.loginFor("APP-1"); err != nil || first != again {
		t.Fatal("reservation lost")
	}
	if next, same, err := r.codexIDs("APP-2"); err != nil || first == next || profile != same {
		t.Fatal("another ticket can use this reservation")
	}
	for _, id := range []string{"APP-0", "../APP-1", "APP-2\n", "-1", "APP-1;echo"} {
		if _, err := r.loginFor(id); err == nil {
			t.Fatal("accepted invalid ticket")
		}
	}
	c.Key = newKey()
	if err := r.store.save(c); err != nil {
		t.Fatal(err)
	}
	if next, other, err := r.codexIDs("APP-1"); err != nil || first == next || profile == other {
		t.Fatal("another connection can use this reservation")
	}
	if key, err := r.keyFor(context.Background(), codex.Tool{ChatGPT: true}); err != nil || key != nil {
		t.Fatal("expected no API key")
	}
}

func TestCodexLoginNeedsTerminal(t *testing.T) {
	r := &Runner{codexOn: true, real: true, home: t.TempDir(), store: store{t.TempDir()}}
	if err := r.CodexLogin(t.Context(), "APP-1", false); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatal("accepted redirected input")
	}
	if err := r.CodexApprove(t.Context(), "APP-1"); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatal("accepted redirected approval")
	}
	if err := r.CodexForget(t.Context()); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatal("accepted redirected removal")
	}
}

func TestCodexReuseNeedsRealCodex(t *testing.T) {
	for _, r := range []*Runner{{real: true}, {codexOn: true}} {
		if err := r.CodexApprove(t.Context(), "APP-1"); err == nil || !strings.Contains(err.Error(), "can't run Codex") {
			t.Error("approval available without real Codex")
		}
		if err := r.CodexForget(t.Context()); err == nil || !strings.Contains(err.Error(), "can't run Codex") {
			t.Error("forget available without real Codex")
		}
	}
}

func TestCodexPlanConsent(t *testing.T) {
	r := &Runner{codexOn: true, real: true, store: store{t.TempDir()}}
	text := strings.Join(r.limitRisks(), " ")
	if !strings.Contains(text, "plan allowance") || !strings.Contains(text, "API prices") {
		t.Fatal("subscription missing from estimate explanation")
	}
	risks, err := r.connectRisks(t.Context(), api.ToolCodex)
	if err != nil {
		t.Fatal(err)
	}
	text = strings.Join(risks, " ")
	for _, words := range []string{"codex-sign-in APP-1", "codex-approve APP-1", "codex-forget", "may use credits", "one run at a time"} {
		if !strings.Contains(text, words) {
			t.Errorf("missing %q from consent", words)
		}
	}
}

func testCodexRunner(t *testing.T) *Runner {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{codexOn: true, real: true, store: store{home}}
}

func profileMarker(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func rememberedProfile(t *testing.T, r *Runner, connection string) string {
	t.Helper()
	profiles := filepath.Join(r.codexFolder(), "profiles")
	generation := strings.Repeat("a", 64)
	profileMarker(t, filepath.Join(profiles, generation, "connection"), connection)
	current := filepath.Join(profiles, "current")
	profileMarker(t, current, generation)
	return current
}

func TestCodexApprovalAcrossReconnect(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		r := testCodexRunner(t)
		connect := func() (string, string) {
			if err := r.store.save(saved{Server: "https://example.org", Key: newKey()}); err != nil {
				t.Fatal(err)
			}
			id, connection, err := r.codexIDs("APP-1")
			if err != nil {
				t.Fatal(err)
			}
			return id, connection
		}
		id, connection := connect()
		if err := r.changeConnected(t.Context(), func(now *connectedTools) error {
			now.Tools = []api.CodingTool{api.ToolCodex}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := r.finishCodexApproval("APP-1", id, connection, nil); err != nil {
			t.Fatal(err)
		}
		pending := filepath.Join(r.codexFolder(), "pending", id)
		profileMarker(t, filepath.Join(pending, "ticket"), id)
		profileMarker(t, filepath.Join(pending, "profile"), strings.Repeat("a", 64))
		profileMarker(t, filepath.Join(pending, "account"), strings.Repeat("b", 64))
		_, next := connect()
		owner := connection
		if replaced {
			owner = next
		}
		current := rememberedProfile(t, r, owner)
		if err := r.finishCodexApproval("APP-1", id, connection, nil); err == nil {
			t.Error("approval survived reconnect")
		}
		if _, err := os.Stat(pending); !os.IsNotExist(err) {
			t.Error("unused approval remained after reconnect")
		}
		if _, err := os.Stat(current); replaced && err != nil || !replaced && !os.IsNotExist(err) {
			t.Errorf("wrong profile revoked after reconnect (replaced %v)", replaced)
		}
	}
}

func TestCodexDisconnectStillForgetsWhenPendingCleanupFails(t *testing.T) {
	r := testCodexRunner(t)
	current := rememberedProfile(t, r, strings.Repeat("b", 64))
	if err := r.clearCodexLogins(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(current); err != nil {
		t.Fatal("normal startup forgot the sign-in")
	}
	if err := os.WriteFile(filepath.Join(r.codexFolder(), "pending"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.clearCodexLogins(true); err == nil {
		t.Error("missed pending cleanup failure")
	}
	if _, err := os.Stat(current); !os.IsNotExist(err) {
		t.Error("disconnect kept the sign-in")
	}
}

func TestForgottenCodexFolders(t *testing.T) {
	r := testCodexRunner(t)
	var out strings.Builder
	r.out = &out
	if err := r.reportForgottenCodex(); err != nil || strings.Contains(out.String(), "folders") {
		t.Fatal("offered cleanup with no remaining profile")
	}
	out.Reset()
	path := filepath.Join(r.codexFolder(), "profiles", strings.Repeat("c", 64))
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := r.reportForgottenCodex(); err != nil {
		t.Fatal(err)
	}
	for _, words := range []string{"revoked", "Wait", "restarting", "unsaved sessions", "only the folders", fmt.Sprintf("%q", path)} {
		if !strings.Contains(out.String(), words) {
			t.Errorf("incomplete instructions for remaining profiles")
		}
	}
}

func TestCodexDesktopConsent(t *testing.T) {
	r := testCodexRunner(t)
	r.app = &app{}
	for _, enabled := range []bool{true, false} {
		r.codexOn = enabled
		risks, err := r.connectRisks(t.Context(), api.ToolCodex)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(risks, " ")
		for _, words := range []string{"OpenAI", planRisk, "exceed a limit", "rules of each", "Connecting", "one run at a time"} {
			if !strings.Contains(text, words) {
				t.Errorf("missing %q in desktop consent", words)
			}
		}
		if strings.Contains(text, "codex-") || strings.Contains(text, "terminal") {
			t.Error("sent desktop owners to the terminal")
		}
		for _, words := range []string{"Approve ticket", "Forget Codex sign-in", "browser", "Ticket number"} {
			if strings.Contains(text, words) != enabled {
				t.Errorf("unexpected guidance for %q with approval enabled=%t", words, enabled)
			}
		}
	}
}

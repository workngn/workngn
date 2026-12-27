package runner

import (
	"context"
	"strings"
	"testing"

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
	first, err := r.loginFor("APP-1")
	if err != nil || first == "" {
		t.Fatal(err)
	}
	if again, err := r.loginFor("APP-1"); err != nil || first != again {
		t.Fatal("reservation lost")
	}
	if next, err := r.loginFor("APP-2"); err != nil || first == next {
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
	if next, err := r.loginFor("APP-1"); err != nil || first == next {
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
}

func TestCodexPlanConsent(t *testing.T) {
	r := &Runner{codexOn: true, real: true}
	text := strings.Join(r.limitRisks(), " ")
	if !strings.Contains(text, "plan allowance") || !strings.Contains(text, "API prices") {
		t.Fatal("subscription missing from estimate explanation")
	}
}

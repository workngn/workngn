package runs

import (
	"errors"
	"slices"
	"testing"

	"workbench/internal/agents"
	"workbench/internal/secrets"
)

func (w *world) secret(name, website string) {
	w.t.Helper()
	entered := agents.NewSecret{Name: name, Website: website, Value: secrets.NewText("a-made-up-value")}
	if _, err := w.agents.AddSecret(w.t.Context(), w.acme, w.bo, w.claude, entered); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) noSecret(name string) {
	w.t.Helper()
	if _, err := w.agents.DeleteSecret(w.t.Context(), w.acme, w.bo, w.claude, name); err != nil {
		w.t.Fatal(err)
	}
}

func secretNames(list []Secret) (all []string) {
	for _, one := range list {
		name := one.Name + " at " + one.Website
		if one.TakenAway {
			name += " taken away"
		}
		all = append(all, name)
	}
	return all
}

// The yes to a run is also a yes to the secrets that the question named, and to no others.
func TestARunKeepsTheSecretsOfItsYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.agents.KeepSecrets(secrets.NewBox(secrets.NewKey()))
	w.approve(w.laptop)
	ticket := w.ticket(w.app)
	none := *w.yes(ticket, w.claude, w.bo)
	w.secret("NPM_TOKEN", "registry.npmjs.org")
	w.secret("CRATES_TOKEN", "crates.io")
	both := []string{"CRATES_TOKEN at crates.io", "NPM_TOKEN at registry.npmjs.org"}
	offered, err := w.runs.Preview(t.Context(), w.acme, w.bo, ticket, w.claude, "", nil)
	if err != nil || !slices.Equal(secretNames(offered.Gets.Secrets), both) {
		t.Fatalf("%+v, %v", offered.Gets.Secrets, err)
	}
	if offered.Yes == none {
		t.Error("the yes is the same with secrets")
	}

	// A new value under the same name and website is what the yes was about. Another website isn't.
	if _, err := w.agents.ReplaceSecret(t.Context(), w.acme, w.bo, w.claude, "NPM_TOKEN", secrets.NewText("another-made-up-value")); err != nil {
		t.Fatal(err)
	}
	if *w.yes(ticket, w.claude, w.bo) != offered.Yes {
		t.Error("a new value needs another yes")
	}
	w.noSecret("CRATES_TOKEN")
	w.secret("CRATES_TOKEN", "example.com")
	if *w.yes(ticket, w.claude, w.bo) == offered.Yes {
		t.Error("the yes is the same for another website")
	}
	run, err := w.start(ticket, w.claude, w.bo)
	if err != nil {
		t.Fatal(err)
	}

	// While it waits, Bo sends one of them to another website, and adds a third.
	w.noSecret("CRATES_TOKEN")
	w.secret("CRATES_TOKEN", "crates.io")
	w.secret("LATER", "example.com")
	fetch := func(name string) (string, error) {
		agentID, website, err := w.runs.FetchSecret(t.Context(), w.laptop, run.ID, name)
		if err == nil && agentID != w.claude && agentID != "" {
			t.Errorf("the secret of the agent %s", agentID)
		}
		if agentID == "" {
			website = ""
		}
		return website, err
	}
	if _, err := fetch("NPM_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("before the computer took the run: %v", err)
	}
	if taken, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || taken == nil {
		t.Fatal(taken, err)
	}
	for range 2 { // the second time after a lost answer
		if website, err := fetch("NPM_TOKEN"); err != nil || website != "registry.npmjs.org" {
			t.Errorf("%q, %v", website, err)
		}
	}
	if website, err := fetch("CRATES_TOKEN"); err != nil || website != "" {
		t.Errorf("the same name for another website: %q, %v", website, err)
	}
	if _, err := fetch("LATER"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a secret from after the yes: %v", err)
	}
	if _, _, err := w.runs.FetchSecret(t.Context(), w.computer(w.bo), run.ID, "NPM_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another computer of the same person: %v", err)
	}
	if _, _, err := w.runs.FetchSecret(t.Context(), w.laptop, "x", "NPM_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no run: %v", err)
	}

	// Only Bo sees the names afterwards.
	if sent, err := w.runs.Sent(t.Context(), w.acme, w.bo, run.ID); err != nil || !slices.Equal(secretNames(sent.Secrets), []string{"CRATES_TOKEN at example.com taken away", "NPM_TOKEN at registry.npmjs.org"}) {
		t.Errorf("%q, %v", secretNames(sent.Secrets), err)
	}
	if sent, err := w.runs.Sent(t.Context(), w.acme, w.ana, run.ID); err != nil || len(sent.Secrets) != 0 {
		t.Errorf("Ana sees %q, %v", secretNames(sent.Secrets), err)
	}
	if _, err := w.stop(t.Context(), w.bo, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fetch("NPM_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after someone stopped it: %v", err)
	}
}

// Whoever else may start the agent starts it without its owner's secrets.
func TestOthersStartAnAgentWithoutSecrets(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.agents.KeepSecrets(secrets.NewBox(secrets.NewKey()))
	w.approve(w.laptop)
	ticket := w.ticket(w.app)
	before := *w.yes(ticket, w.claude, w.ana)
	w.secret("NPM_TOKEN", "registry.npmjs.org")
	offered, err := w.runs.Preview(t.Context(), w.acme, w.ana, ticket, w.claude, "", nil)
	if err != nil || len(offered.Gets.Secrets) != 0 || offered.Yes != before {
		t.Errorf("Ana's question changes: %+v, %v", offered.Gets.Secrets, err)
	}
	run, err := w.start(ticket, w.claude, w.ana)
	if err != nil {
		t.Fatal(err)
	}
	if taken, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || taken == nil {
		t.Fatal(taken, err)
	}
	if _, _, err := w.runs.FetchSecret(t.Context(), w.laptop, run.ID, "NPM_TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Ana's run gets Bo's secret: %v", err)
	}
}

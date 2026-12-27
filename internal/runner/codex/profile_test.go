//go:build darwin || linux

package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/process"
	"workbench/internal/runner/tool"
)

func rememberedJob(t *testing.T) (Tool, tool.Job, func(Tool) error, *int) {
	t.Helper()
	c, j := aJob(t, "says Hello.")
	c.ChatGPT, c.LoginID, c.Connection = true, strings.Repeat("a", 64), strings.Repeat("c", 64)
	j.APIKey = nil
	count := 0
	first := func(_ context.Context, _, home string) error {
		count++
		return os.WriteFile(filepath.Join(home, "auth.json"), []byte("{}"), 0600)
	}
	approve := func(c Tool) error { return c.approve(t.Context(), self(t), c.LoginID, c.Connection, first) }
	if err := approve(c); err != nil {
		t.Fatal(err)
	}
	return c, j, approve, &count
}

func TestRememberedCodex(t *testing.T) {
	t.Parallel()
	c, j, approve, count := rememberedJob(t)
	gen, err := profileID(filepath.Join(c.Home, "profiles", "current"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(c.Home, "profiles", gen)
	other := c
	other.Connection = strings.Repeat("d", 64)
	if _, err := other.Start(j); err == nil {
		t.Fatal("foreign connection claimed ticket")
	}
	unlock, err := lockProfile(c.Home, gen)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Start(j); !errors.Is(err, errProfileBusy) {
		t.Fatal("allowed overlapping use", err)
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	_, end := run(t, c, j)
	if end.State != tool.Finished || end.Message != "Hello." || !c.Remembers(end.Session) || !cleanHome(filepath.Join(dir, "home")) {
		t.Fatal("first run", end.Reason, end.Detail)
	}
	other = c
	other.LoginID = strings.Repeat("b", 64)
	_, second := aJob(t, "says Second.")
	second.APIKey = nil
	if _, err := other.Start(second); err == nil {
		t.Fatal("automatic approval")
	}
	if err := approve(other); err != nil {
		t.Fatal(err)
	}
	if err := CancelPending(other.Home, other.LoginID); err != nil {
		t.Fatal(err)
	}
	if err := approve(other); err != nil {
		t.Fatal(err)
	}
	changes(t, dir, "new session", object{"id": "0199a213-81c0-7800-8aa1-bbab2a035a54"})
	_, next := run(t, other, second)
	if next.State != tool.Finished || next.Message != "Second." || next.Session == end.Session || *count != 1 {
		t.Fatal("second run", next.Reason, next.Detail, *count)
	}
	_, feedback := aJob(t, "says Feedback.")
	j.Folder, j.Run = feedback.Folder, feedback.Run
	j.Session, j.SessionOf, j.GoesOn = end.Session, tool.Codex, true
	if _, err := other.Start(j); err == nil {
		t.Fatal("resumed another ticket")
	}
	_, again := run(t, c, j)
	if again.State != tool.Finished || again.Session != end.Session {
		t.Fatal("resume", again.Reason, again.Detail)
	}
	if err := ForgetProfile(c.Home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("retained profile")
	}
	if err := approve(c); err != nil || *count != 2 {
		t.Fatal("new sign-in", err)
	}
	if _, err := c.Start(j); err == nil {
		t.Fatal("reused revoked session")
	}
}

func TestRememberedAccountChange(t *testing.T) {
	t.Parallel()
	c, j, approve, count := rememberedJob(t)
	gen, err := profileID(filepath.Join(c.Home, "profiles", "current"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(c.Home, "profiles", gen)
	changes(t, dir, "account/read", object{"account": object{"type": "chatgpt", "email": "changed@example.test", "planType": "plus"}})
	_, end := run(t, c, j)
	if end.Reason != tool.SignedOut || end.Cost != 0 {
		t.Fatal("changed account", end.Reason)
	}
	if _, err := os.Stat(filepath.Join(dir, "opened")); !os.IsNotExist(err) {
		t.Fatal("sent instructions")
	}
	if approve(c) == nil || *count != 1 {
		t.Fatal("rebound account")
	}
}

func TestUncertainCodexLaunch(t *testing.T) {
	released := false
	for _, problem := range []error{process.ErrHelperLost, process.ErrStartedBefore, os.ErrPermission} {
		_, err := holdProfile(nil, problem, func() error { released = true; return nil })
		if !errors.Is(err, problem) || released == tool.PerhapsStarted(problem) {
			t.Fatal(problem, released)
		}
	}
}

func TestForgetDuringBrowserSignIn(t *testing.T) {
	c, _, _, _ := rememberedJob(t)
	if err := ForgetProfile(c.Home); err != nil {
		t.Fatal(err)
	}
	err := c.approve(t.Context(), self(t), c.LoginID, c.Connection, func(_ context.Context, _, home string) error {
		if err := os.WriteFile(filepath.Join(home, "auth.json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := ForgetConnection(c.Home, strings.Repeat("f", 64)); err != nil {
			t.Fatal(err)
		}
		if paths, err := RemainingProfiles(c.Home); err != nil || len(paths) != 0 {
			t.Fatal("another connection interrupted the sign-in")
		}
		if err := ForgetConnection(c.Home, c.Connection); err != nil {
			t.Fatal(err)
		}
		paths, err := RemainingProfiles(c.Home)
		if err != nil || len(paths) != 1 || paths[0] != filepath.Dir(home) {
			t.Fatal("missing unpublished profile", err)
		}
		return nil
	})
	if err == nil {
		t.Fatal("restored a forgotten sign-in")
	}
	if paths, err := RemainingProfiles(c.Home); err != nil || len(paths) != 0 {
		t.Fatal("left a profile behind", err)
	}
	if _, err := os.Stat(filepath.Join(c.Home, "profiles", "current")); !os.IsNotExist(err) {
		t.Fatal("published after forget")
	}
}

func TestInterruptedForget(t *testing.T) {
	c, j, _, _ := rememberedJob(t)
	current := filepath.Join(c.Home, "profiles", "current")
	gen, err := profileID(current)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(current)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if lockCurrent(f) != nil || os.Mkdir(filepath.Join(filepath.Dir(current), gen, "forgetting"), 0700) != nil {
		t.Fatal("cannot simulate partial revocation")
	}
	if ForgetProfile(c.Home) == nil {
		t.Fatal("competing revocation")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Start(j); err == nil {
		t.Fatal("started during interrupted revocation")
	}
	if err := ForgetProfile(c.Home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(current); !os.IsNotExist(err) {
		t.Fatal("still current")
	}
}

func TestCanceledBrowserApproval(t *testing.T) {
	c, _, _, _ := rememberedJob(t)
	if err := ForgetProfile(c.Home); err != nil {
		t.Fatal(err)
	}
	ctx, closeWindow := context.WithCancel(t.Context())
	defer closeWindow()
	err := c.approve(ctx, self(t), c.LoginID, c.Connection, func(_ context.Context, _, home string) error {
		closeWindow()
		return os.WriteFile(filepath.Join(home, "auth.json"), []byte("{}"), 0600)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("accepted after cancellation", err)
	}
	for _, dir := range []string{"profiles", "pending"} {
		entries, err := os.ReadDir(filepath.Join(c.Home, dir))
		if err != nil || len(entries) != 0 {
			t.Fatal("left files behind", dir, err)
		}
	}
}

func TestApprovalDeadline(t *testing.T) {
	c, _, _, _ := rememberedJob(t)
	dir := filepath.Join(c.Home, "pending", c.LoginID)
	stamp := time.Now().Add(-11 * time.Minute).Truncate(time.Second)
	set := func(at time.Time) {
		if err := os.Chtimes(dir, at, at); err != nil {
			t.Fatal(err)
		}
	}
	set(stamp)
	for range 2 {
		if got := ApprovalDeadline(c.Home, c.LoginID, c.Connection); !got.Equal(stamp.Add(30 * time.Minute)) {
			t.Fatalf("wrong expiry: %v", got)
		}
	}
	if !ApprovalDeadline(c.Home, c.LoginID, strings.Repeat("d", 64)).IsZero() {
		t.Fatal("different connection")
	}
	for _, at := range []time.Time{stamp.Add(-20 * time.Minute), stamp.Add(time.Hour)} {
		set(at)
		if !ApprovalDeadline(c.Home, c.LoginID, c.Connection).IsZero() {
			t.Fatal("invalid time")
		}
	}
	set(stamp)
	bad := filepath.Join(dir, "extra")
	if err := os.WriteFile(bad, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if !ApprovalDeadline(c.Home, c.LoginID, c.Connection).IsZero() {
		t.Fatal("unexpected file")
	}
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	set(stamp)
	if err := claimLogin(c.Home, c.LoginID, "taken"); err != nil {
		t.Fatal(err)
	}
	if !ApprovalDeadline(c.Home, c.LoginID, c.Connection).IsZero() {
		t.Fatal("claimed")
	}
	if err := os.Rename(filepath.Join(c.Home, "taken"), dir); err != nil {
		t.Fatal(err)
	}
	if err := ForgetConnection(c.Home, c.Connection); err != nil {
		t.Fatal(err)
	}
	if !ApprovalDeadline(c.Home, c.LoginID, c.Connection).IsZero() {
		t.Fatal("revoked")
	}
}

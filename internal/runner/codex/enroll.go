package codex

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"workbench/internal/runner/tool"
)

// Program checks the exact executable again before a sign-in or run.
func (t Tool) Program(ctx context.Context) (string, error) {
	if err := checkSystemSettings(t.system); err != nil {
		return "", err
	}
	path, err := t.Find("codex")
	if err != nil || tool.OnlyPretend(path) != nil {
		return "", errors.New("install Codex before connecting it")
	}
	t.Find = func(string) (string, error) { return path, nil }
	switch t.Look(ctx).State {
	case tool.Ready:
		return path, nil
	case tool.TooOld:
		return "", fmt.Errorf("update Codex to %s or newer", OldestVersion)
	default:
		return "", errors.New("check Codex and its sandbox on this computer")
	}
}

var enrollment = regexp.MustCompile("^[a-f0-9]{64}$")

// SignIn lets the official CLI manage its own login. The runner never opens
// the credential file or the person's normal Codex home. One private home
// is reserved for one ticket, including feedback on the same session.
func (t Tool) SignIn(ctx context.Context, id string) error {
	if !enrollment.MatchString(id) || !tool.IsReal() {
		return errors.New("this runner cannot sign in to Codex")
	}
	path, err := t.Program(ctx)
	if err != nil {
		return err
	}
	parent := filepath.Join(t.Home, "pending")
	if err = os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	if err = ClearPending(t.Home, false); err != nil {
		return err
	}
	if _, err = os.Lstat(filepath.Join(parent, id)); !errors.Is(err, os.ErrNotExist) {
		return errors.New("cancel the existing sign-in before preparing another one")
	}
	tmp, err := os.MkdirTemp(parent, "sign-in-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	home, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return err
	}
	// The browser and the CLI handle authorization. No ticket or project settings are loaded.
	if err = os.WriteFile(filepath.Join(home, "config.toml"), []byte(loginSettings), 0600); err != nil {
		return err
	}
	if err := checkSystemSettings(t.system); err != nil {
		return err
	}
	if err = login(ctx, path, home); err != nil {
		return err
	}
	// The browser can stay open for a while. Check again before starting app-server.
	if err := checkSystemSettings(t.system); err != nil {
		return err
	}
	mark := identify(ctx, path, home, id)
	if mark == "" {
		return errors.New("Codex didn't confirm a ChatGPT account for this ticket")
	}
	if err = os.WriteFile(filepath.Join(home, "account"), []byte(mark), 0600); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(home, "ticket"), []byte(id), 0600); err != nil {
		return err
	}
	if err = os.Rename(home, filepath.Join(parent, id)); err != nil {
		return errors.New("couldn't reserve this sign-in, check whether this ticket already has one")
	}
	return nil
}

func privateLogin(home string) bool {
	info, err := os.Lstat(home)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return false
	}
	file, err := os.Lstat(filepath.Join(home, "auth.json"))
	return err == nil && file.Mode().IsRegular() && file.Mode().Perm()&0077 == 0 && file.Size() > 0
}

// claimLogin moves the entire private home on the same disk, without
// copying refresh tokens. Two simultaneous starts cannot share a login.
func claimLogin(root, id, run string) error {
	if !enrollment.MatchString(id) || !filepath.IsLocal(run) || filepath.Base(run) != run || run == "." || strings.EqualFold(run, "pending") || strings.EqualFold(run, "profiles") {
		return errors.New("invalid Codex sign-in request")
	}
	from, to := filepath.Join(root, "pending", id), filepath.Join(root, run)
	if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) {
		return errors.New("there is already a Codex session for this run")
	}
	if !fresh(from) || (!privateLogin(from) && !profileTicket(from, id)) || os.Rename(from, to) != nil {
		return errors.New("sign in to ChatGPT for this ticket on the computer running Codex")
	}
	return nil
}

// Feedback can resume only in the login that was reserved for this ticket.
func checkReservation(home, id string) error {
	if profileTicket(home, id) {
		return nil
	}
	if privateLogin(home) && enrollment.MatchString(id) {
		got, err := os.ReadFile(filepath.Join(home, "ticket"))
		if err == nil && string(got) == id {
			return nil
		}
	}
	return errors.New("this Codex sign-in doesn't belong to this ticket")
}

// accountMark binds the email reported by Codex to one ticket and connection.
// Neither the email nor the account response is kept in the runner's records.
func accountMark(id, email string) string {
	if !enrollment.MatchString(id) || strings.TrimSpace(email) == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(id+"\x00"+email)))
}

func (m message) mark(id string) string {
	var got struct{ Account struct{ Email string } }
	if !m.chatGPTAccount() || json.Unmarshal(m.Result, &got) != nil {
		return ""
	}
	return accountMark(id, got.Account.Email)
}
func (m message) matchesChatGPT(home string) bool {
	id, err := os.ReadFile(filepath.Join(home, "ticket"))
	if err != nil {
		return false
	}
	if gen, e := profileID(filepath.Join(home, "profile")); e == nil {
		id = []byte(gen)
	} else if !errors.Is(e, os.ErrNotExist) {
		return false
	}
	mark := m.mark(string(id))
	prior, err := os.ReadFile(filepath.Join(home, "account"))
	return mark != "" && err == nil && string(prior) == mark
}

// Ask only about the newly signed-in account. No project, thread, prompt
// or credentials are supplied to the process or copied from its output.
func identify(ctx context.Context, path, home, id string) string {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "app-server", "--strict-config")
	cmd.Dir = home
	cmd.Env = environment(os.Getenv, home, os.TempDir())
	in, err := cmd.StdinPipe()
	if err != nil {
		return ""
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return ""
	}
	defer out.Close()
	if cmd.Start() != nil {
		return ""
	}
	defer func() { cancel(); cmd.Wait() }()
	return readAccount(in, out, home, id)
}

func readAccount(in io.Writer, out io.Reader, home, id string) string {
	var err error
	if _, err = in.Write((&language{}).Task("")); err != nil {
		return ""
	}
	first := true
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		var m message
		if json.Unmarshal(lines.Bytes(), &m) != nil || m.Error != nil {
			return ""
		}
		if m.Method != "" {
			continue
		}
		var n int
		if json.Unmarshal(m.ID, &n) != nil {
			return ""
		}
		if !first {
			if n != signIn {
				return ""
			}
			return m.mark(id)
		}
		if n != hello {
			return ""
		}
		var got struct {
			Agent string `json:"userAgent"`
			Home  string `json:"codexHome"`
		}
		if json.Unmarshal(m.Result, &got) != nil || got.Home != home {
			return ""
		}
		found := agentVersion.FindStringSubmatch(got.Agent)
		if found == nil || tool.Older(found[1], OldestVersion) {
			return ""
		}
		first = false
		if _, err = io.WriteString(in, "{\"method\":\"initialized\",\"params\":{}}\n"); err != nil {
			return ""
		}
		if _, err = in.Write(request(signIn, "account/read", table{"refreshToken": false})); err != nil {
			return ""
		}
	}
	return ""
}

const reservationLife = 30 * time.Minute

// ApprovalDeadline reports an unused remembered approval on this connection.
// It neither signs in nor renews the reservation. Starting a run checks again.
func ApprovalDeadline(root, id, connection string) time.Time {
	if !enrollment.MatchString(id) || !enrollment.MatchString(connection) {
		return time.Time{}
	}
	home, err := filepath.EvalSymlinks(root)
	if err != nil {
		return time.Time{}
	}
	dir := filepath.Join(home, "pending", id)
	c := Tool{Home: home, LoginID: id, Connection: connection}
	gen, err := c.generation(dir)
	if err != nil || gen == "" || !privateHome(filepath.Join(home, "profiles", gen, "home")) {
		return time.Time{}
	}
	return deadline(dir)
}

func fresh(path string) bool {
	return !deadline(path).IsZero()
}

func deadline(path string) time.Time {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return time.Time{}
	}
	age := time.Since(info.ModTime())
	if age < 0 || age >= reservationLife {
		return time.Time{}
	}
	return info.ModTime().Add(reservationLife)
}

// ClearPending never visits the sessions of running or completed jobs.
func ClearPending(home string, all bool) error {
	dir := filepath.Join(home, "pending")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if !e.IsDir() || !(enrollment.MatchString(e.Name()) || strings.HasPrefix(e.Name(), "sign-in-")) {
			continue
		}
		if all || !fresh(path) || revokedTicket(home, path) {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
	}
	return nil
}

func CancelPending(home, id string) error {
	if !enrollment.MatchString(id) {
		return errors.New("invalid sign-in reservation")
	}
	path := filepath.Join(home, "pending", id)
	if err := checkReservation(path, id); err != nil {
		return errors.New("there is no unused sign-in for this ticket")
	}
	return os.RemoveAll(path)
}

func login(ctx context.Context, path, home string) error {
	return browserLogin(ctx, path, home, true)
}

// The desktop reads the runner's standard output as trusted messages.
// The CLI can print private sign-in details on either stream.
func browserLogin(ctx context.Context, path, home string, terminal bool) error {
	cmd := exec.CommandContext(ctx, path, "login")
	cmd.Dir = home
	cmd.Env = environment(os.Getenv, home, os.TempDir())
	if terminal {
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	}
	if err := cmd.Run(); err != nil || !privateLogin(home) {
		return errors.New("Codex did not finish signing in with ChatGPT")
	}
	return nil
}

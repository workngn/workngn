package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/accounts"
	"workbench/internal/backup"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/mailtest"
	"workbench/internal/page"
	"workbench/internal/secrets"
)

func TestWrongUse(t *testing.T) {
	for name, tt := range map[string]struct {
		args []string
		code int
		want string
	}{
		"no command":                 {nil, 2, "usage: server migrate|serve"},
		"unknown command":            {[]string{"nope"}, 2, `unknown command "nope"`},
		"migrate, no database given": {[]string{"migrate"}, 1, "DATABASE_URL is not set"},
		"reset-link, no email":       {[]string{"reset-link"}, 2, "usage: server migrate|serve|reset-link EMAIL"},
		"reset-link, two emails":     {[]string{"reset-link", "a@example.com", "b@example.com"}, 2, "usage:"},
		"backup, and a file":         {[]string{"backup", "a.tar"}, 2, "|backup|check-backup|restore|"},
		"new-secrets-key, and more":  {[]string{"new-secrets-key", "please"}, 2, "|new-secrets-key"},
		"local, no Postgres named":   {[]string{"local"}, 2, "|local [--app [--open-backup BACKUP]] POSTGRES-FOLDER"},
		"back, no Postgres named":    {[]string{"local-back"}, 2, "|local-back POSTGRES-FOLDER"},
		"save, no Postgres named":    {[]string{"local-save-backup"}, 2, "|local-save-backup POSTGRES-FOLDER"},
		"app, no backup named":       {[]string{"local", "--app", "--open-backup", "a"}, 2, "usage: "},
		"open, no backup named":      {[]string{"local-open-backup", "a"}, 2, "|local-open-backup POSTGRES-FOLDER BACKUP"},
		"version":                    {[]string{"version"}, 0, "dev\n"},
		"serve, no database given":   {[]string{"serve"}, 1, "DATABASE_URL is not set"},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			code := run(t.Context(), tt.args, environment(nil), &out)
			if code != tt.code || !strings.Contains(out.String(), tt.want) {
				t.Fatalf("code=%d out=%q", code, out.String())
			}
		})
	}
}

func TestBackupSummary(t *testing.T) {
	for missing, want := range map[int]string{
		0: "The backup is complete. It holds the database and 1 uploaded file.",
		1: "The backup is missing 1 uploaded file.",
		3: "The backup is missing 3 uploaded files.",
	} {
		var out bytes.Buffer
		backupSummary(&out, backup.Report{Files: 1, Missing: missing}, "uploads")
		text := strings.TrimSpace(out.String())
		if !strings.HasSuffix(text, want) || missing > 0 && strings.Contains(text, "is complete") {
			t.Errorf("missing %d: %s", missing, text)
		}
	}
	var out bytes.Buffer
	backupSummary(&out, backup.Report{Files: 1, Deleted: 2}, "uploads")
	if text := out.String(); !strings.HasPrefix(text, "The backup is complete.") || !strings.Contains(text, "people deleted") || !strings.HasSuffix(text, ": 2.\n") {
		t.Errorf("deleted meanwhile: %s", text)
	}
}

func TestBackupHelp(t *testing.T) {
	var out bytes.Buffer
	run(t.Context(), nil, environment(nil), &out)
	for _, example := range []string{"server backup > backup.tar", "server restore < backup.tar"} {
		if !strings.Contains(out.String(), example) {
			t.Errorf("missing %q in help", example)
		}
	}
}

func TestMigrate(t *testing.T) {
	address := dbtest.Empty(t)
	var out bytes.Buffer
	code := run(t.Context(), []string{"migrate"}, environment(map[string]string{"DATABASE_URL": address}), &out)
	if code != 0 || !strings.Contains(out.String(), "Database is up to date.") {
		t.Fatalf("code=%d out=%q", code, out.String())
	}
	if !dbtest.ExtensionExists(t, address, "citext") {
		t.Fatal("citext is missing")
	}
}

func TestServeAnswersAndStops(t *testing.T) {
	settings := map[string]string{"DATABASE_URL": dbtest.Empty(t), "SECRETS_KEY": secrets.NewKey().Reveal()}
	if code := run(t.Context(), []string{"migrate"}, environment(settings), io.Discard); code != 0 {
		t.Fatal(code)
	}
	address, stop := startServer(t, settings)
	reply, err := visitor.Get(address + "/api/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(reply.Body)
	reply.Body.Close()
	if reply.StatusCode != 200 || strings.TrimSpace(string(body)) != `{"database":"ok","source":"https://github.com/workngn/workngn","version":"dev"}` {
		t.Fatalf("%d %s", reply.StatusCode, body)
	}
	// "go test" builds without the page, so this shows only that the page's part answers.
	reply, err = visitor.Get(address + "/w/some-workspace")
	if err != nil {
		t.Fatal(err)
	}
	reply.Body.Close()
	if reply.Header.Get("Content-Security-Policy") != page.Policy {
		t.Error("the page is not served")
	}
	if code := stop(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
}

// Stopping the server right after someone asked for a link must not lose their email.
func TestServeSendsEmails(t *testing.T) {
	server := (&mailtest.Server{}).Start(t)
	settings := map[string]string{
		"DATABASE_URL": dbtest.Empty(t), "PUBLIC_URL": "https://chat.example.com",
		"MAIL_SERVER": server.Address, "MAIL_FROM": "workbench@example.com", "OPEN_SIGN_UP": "true",
	}
	if code := run(t.Context(), []string{"migrate"}, environment(settings), io.Discard); code != 0 {
		t.Fatal(code)
	}
	address, stop := startServer(t, settings)
	post := func(path, body string, status int) {
		t.Helper()
		reply, err := visitor.Post(address+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		reply.Body.Close()
		if reply.StatusCode != status {
			t.Fatalf("%s: status %d, want %d", path, reply.StatusCode, status)
		}
	}
	post("/api/v1/accounts", `{"name":"Ana","email":"ana@example.com","password":"correct horse battery"}`, 201)
	post("/api/v1/password-resets", `{"email":"ana@example.com"}`, 202)
	if code := stop(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	select {
	case mail := <-server.Mails():
		if !strings.Contains(mail.Text, "\nhttps://chat.example.com/reset-password#") {
			t.Errorf("no link in %q", mail.Text)
		}
	default:
		t.Error("the email was lost")
	}
}

// The server prints the setup code, and only someone who has it gets the first account.
func TestServePrintsTheSetupCode(t *testing.T) {
	settings := map[string]string{"DATABASE_URL": dbtest.Empty(t), "LISTEN_ADDR": "127.0.0.1:0"}
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	if code := run(ctx, []string{"serve"}, environment(settings), io.Discard); code != 1 {
		t.Fatalf("exit code %d with a database that isn't prepared, want 1", code)
	}
	if code := run(t.Context(), []string{"migrate"}, environment(settings), io.Discard); code != 0 {
		t.Fatal(code)
	}
	output, writer := io.Pipe()
	ended := make(chan int, 1)
	go func() {
		ended <- run(ctx, []string{"serve"}, environment(settings), writer)
		writer.Close() // so that waiting for a line ends too
	}()
	lines := bufio.NewScanner(output)
	next := func() string {
		t.Helper()
		if !lines.Scan() {
			t.Fatal("the server said nothing more")
		}
		return lines.Text()
	}
	address := strings.TrimPrefix(next(), "Listening on ")
	link, found := strings.CutPrefix(next(), "Nobody has an account yet. Open this link to create the first one: ")
	if !found {
		t.Fatal("no link")
	}
	_, setupCode, found := strings.Cut(next(), "Setup code for the first person: ")
	if !found {
		t.Fatal("no setup code")
	}
	if want := address + "/sign-up#" + setupCode; link != want {
		t.Errorf("the link doesn't open the page of this server with its code: it has %d characters, want %d", len(link), len(want))
	}
	go io.Copy(io.Discard, output)
	signUp := func(code string) int {
		t.Helper()
		body := `{"name":"Ana","email":"ana@example.com","password":"correct horse battery","setupCode":"` + code + `"}`
		reply, err := visitor.Post(address+"/api/v1/accounts", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		reply.Body.Close()
		return reply.StatusCode
	}
	if got := signUp("wrong"); got != 403 {
		t.Errorf("status %d with a wrong code", got)
	}
	if got := signUp(setupCode); got != 201 {
		t.Errorf("status %d with the code", got)
	}
	stop()
	if code := <-ended; code != 0 {
		t.Errorf("exit code %d", code)
	}
	var again bytes.Buffer
	ctx, stop = context.WithTimeout(t.Context(), time.Second)
	defer stop()
	run(ctx, []string{"serve"}, environment(settings), &again)
	if strings.Contains(again.String(), "Setup code") || strings.Contains(again.String(), "sign-up") {
		t.Error("it prints a link or a code although someone has an account")
	}
}

func TestTheFirstLinkStartsWithAnAddressThatOpens(t *testing.T) {
	inDocker := &net.TCPAddr{IP: net.IPv6unspecified, Port: 8080}
	here := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8081}
	for _, tt := range []struct {
		publicURL string
		listening net.Addr
		want      string
	}{
		{"https://chat.example.com", inDocker, "https://chat.example.com"},
		{"", inDocker, "http://localhost:8080"}, // no browser opens [::]
		{"", &net.TCPAddr{IP: net.IPv4zero, Port: 8080}, "http://localhost:8080"},
		{"", here, "http://127.0.0.1:8081"},
	} {
		if got := pageAddress(tt.publicURL, tt.listening); got != tt.want {
			t.Errorf("%q and %s: %s, want %s", tt.publicURL, tt.listening, got, tt.want)
		}
	}
}

// An older program would write into tables that it doesn't know, and a newer one would miss some. So the server
// must not answer anyone then, also if somebody forgot "server migrate".
func TestServeRefusesADatabaseOfAnotherVersion(t *testing.T) {
	for name, tt := range map[string]struct{ change, want string }{
		"newer": {"INSERT INTO goose_db_version (version_id, is_applied) SELECT max(version_id) + 1, true FROM goose_db_version", "a newer version of this program has used this database"},
		"older": {"DELETE FROM goose_db_version WHERE version_id = (SELECT max(version_id) FROM goose_db_version)", `un "server migrate" first`},
		"empty": {"DROP TABLE goose_db_version", `un "server migrate" first`},
	} {
		t.Run(name, func(t *testing.T) {
			settings := map[string]string{"DATABASE_URL": dbtest.Empty(t), "LISTEN_ADDR": "127.0.0.1:0"}
			if code := run(t.Context(), []string{"migrate"}, environment(settings), io.Discard); code != 0 {
				t.Fatal(code)
			}
			conn := dbtest.Connect(t, settings["DATABASE_URL"])
			defer conn.Close(context.Background())
			if _, err := conn.Exec(t.Context(), tt.change); err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second) // if it starts, it must also end
			defer stop()
			var out bytes.Buffer
			if code := run(ctx, []string{"serve"}, environment(settings), &out); code != 1 || !strings.Contains(out.String(), tt.want) || strings.Contains(out.String(), "Listening") {
				t.Errorf("code %d, %s", code, out.String())
			}
		})
	}
}

// Test programs hash passwords cheaply. The server that people run must not, whatever its file is called and
// whatever its environment says: only the Go tools decide it, when they build a test program.
func TestARealServerHashesPasswordsFully(t *testing.T) {
	program := filepath.Join(t.TempDir(), "server.test") // named like a test program
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	place := dbtest.Ready(t, database.Migrate)
	server := exec.CommandContext(t.Context(), program, "serve")
	server.Env = append(os.Environ(), "DATABASE_URL="+place, "LISTEN_ADDR=127.0.0.1:0", "TESTING=1", "GO_TEST=1", "TEST=true")
	output, err := server.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	server.Stderr = server.Stdout
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { server.Process.Kill(); server.Wait() }()
	var address, code string
	for lines := bufio.NewScanner(output); (address == "" || code == "") && lines.Scan(); {
		if found, ok := strings.CutPrefix(lines.Text(), "Listening on "); ok {
			address = found
		}
		if _, found, ok := strings.Cut(lines.Text(), "Setup code for the first person: "); ok {
			code = found
		}
	}
	reply, err := visitor.Post(address+"/api/v1/accounts", "application/json",
		strings.NewReader(`{"name":"Ana","email":"ana@example.com","password":"a few random words","setupCode":"`+code+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	reply.Body.Close()
	conn := dbtest.Connect(t, place)
	defer conn.Close(context.Background())
	var hash string
	if err := conn.QueryRow(t.Context(), "SELECT password_hash FROM users").Scan(&hash); err != nil {
		t.Fatalf("%d, %v", reply.StatusCode, err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("a cheap hash: %s", hash[:min(len(hash), 32)])
	}
}

// It needs no other setting, and prints nothing else, so a script can use what it prints.
func TestNewSecretsKeyCommand(t *testing.T) {
	seen := map[string]bool{}
	for range 2 {
		var out bytes.Buffer
		if code := run(t.Context(), []string{"new-secrets-key"}, environment(nil), &out); code != 0 {
			t.Fatalf("code=%d out=%q", code, out.String())
		}
		key, rest, _ := strings.Cut(out.String(), "\n")
		if err := secrets.NewBox(secrets.NewText(key)).Problem(); err != nil || rest != "" || seen[key] {
			t.Fatalf("out=%q err=%v", out.String(), err)
		}
		seen[key] = true
	}
}

func TestResetLinkCommand(t *testing.T) {
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	people := accounts.New(pool, false)
	if _, _, err := people.SignUp(t.Context(), "Ana", "ana@example.com", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	var link bytes.Buffer
	usual := linkOutput
	linkOutput = &link
	defer func() { linkOutput = usual }()
	command := func(email, page string) (int, string) {
		var out bytes.Buffer
		code := run(t.Context(), []string{"reset-link", email}, environment(map[string]string{"DATABASE_URL": address, "PUBLIC_URL": page}), &out)
		return code, out.String()
	}
	if code, out := command("nobody@example.com", "https://chat.example.com"); code != 1 || !strings.Contains(out, "no account has that email") {
		t.Errorf("code=%d out=%q", code, out)
	}
	if code, out := command("ana@example.com", ""); code != 1 || !strings.Contains(out, "PUBLIC_URL is not set") {
		t.Errorf("code=%d out=%q", code, out)
	}
	code, out := command("ANA@example.com", "https://chat.example.com")
	secret, found := strings.CutPrefix(strings.TrimSpace(link.String()), "https://chat.example.com/reset-password#")
	if code != 0 || !found {
		t.Fatalf("code=%d link=%q", code, link.String())
	}
	// Some people collect the messages in a log.
	if !strings.Contains(out, "works once") || strings.Contains(out, secret) || strings.Contains(strings.ToLower(out), "ana@") {
		t.Errorf("messages: %q", out)
	}
	if err := people.ResetPassword(t.Context(), secret, "a brand new password"); err != nil {
		t.Errorf("the link doesn't work: %v", err)
	}
}

// visitor uses each connection once. Go's usual client sometimes opens a spare connection that it
// never uses, and the server would wait 5 seconds for that one when it stops.
var visitor = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

// An email waits for a locked table. The server must stop in time anyway.
func TestStoppingDoesNotWaitForALockedTable(t *testing.T) {
	usual := stopLimit
	stopLimit = 100 * time.Millisecond
	defer func() { stopLimit = usual }()
	server := (&mailtest.Server{}).Start(t)
	settings := map[string]string{
		"DATABASE_URL": dbtest.Empty(t), "PUBLIC_URL": "https://chat.example.com",
		"MAIL_SERVER": server.Address, "MAIL_FROM": "workbench@example.com",
	}
	if code := run(t.Context(), []string{"migrate"}, environment(settings), io.Discard); code != 0 {
		t.Fatal(code)
	}
	lock := dbtest.Connect(t, settings["DATABASE_URL"])
	defer lock.Close(context.Background())
	if _, err := lock.Exec(t.Context(), "BEGIN; LOCK TABLE password_resets IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	address, stop := startServer(t, settings)
	reply, err := visitor.Post(address+"/api/v1/password-resets", "application/json", strings.NewReader(`{"email":"ana@example.com"}`))
	if err != nil {
		t.Fatal(err)
	}
	reply.Body.Close()
	if code := stop(); code != 1 { // stop fails the test after 5 seconds
		t.Errorf("exit code %d, want 1, because an email was lost", code)
	}
}

// startServer runs "serve" on a free port. stop ends it and returns its exit code.
func startServer(t *testing.T, settings map[string]string) (address string, stop func() (code int)) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	settings["LISTEN_ADDR"] = "127.0.0.1:0" // 0 means any free port
	output, writer := io.Pipe()
	code := make(chan int, 1)
	go func() {
		code <- run(ctx, []string{"serve"}, environment(settings), writer)
		writer.Close()
	}()

	lines := bufio.NewScanner(output)
	if !lines.Scan() {
		t.Fatal("it ended without saying where it listens")
	}
	address, found := strings.CutPrefix(lines.Text(), "Listening on ")
	if !found {
		t.Fatalf("unexpected output %q", lines.Text())
	}
	go io.Copy(io.Discard, output)

	return address, func() int {
		t.Helper()
		cancel()
		select {
		case got := <-code:
			return got
		case <-time.After(5 * time.Second):
			t.Fatal("it didn't stop")
			return -1
		}
	}
}

// With ONLY_PUBLIC_URL, nothing of the server answers under another name, although the page there and
// the address that the browser reports are the same.
func TestServeOnlyAtItsAddress(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyFile, []byte(secrets.NewKey().Reveal()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := map[string]string{
		"DATABASE_URL": dbtest.Empty(t), "PUBLIC_URL": "http://own.test:8080", "ONLY_PUBLIC_URL": "true", "OPEN_SIGN_UP": "true", "SECRETS_KEY_FILE": keyFile,
	}
	if code := run(t.Context(), []string{"migrate"}, environment(settings), io.Discard); code != 0 {
		t.Fatal(code)
	}
	address, _ := startServer(t, settings)
	ask := func(host, method, path, body string) int {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), method, address+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Host = host
		request.Header.Set("Origin", "http://"+host)
		request.Header.Set("Content-Type", "application/json")
		if strings.HasSuffix(path, "/live") {
			for name, value := range map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="} {
				request.Header.Set(name, value)
			}
		}
		reply, err := visitor.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		reply.Body.Close()
		return reply.StatusCode
	}
	const account = `{"name":"Ana","email":"ana@example.com","password":"correct horse battery"}`
	for _, one := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/v1/health", "", 200},
		{"POST", "/api/v1/accounts", account, 201},
		{"GET", "/api/v1/workspaces/01a2af97-6656-7df7-88c0-7b107406992d/live", "", 401},
		{"GET", "/api/v1/runner/live", "", 401},
	} {
		for _, other := range []string{"other.test:8080", "own.test", strings.TrimPrefix(address, "http://")} {
			if got := ask(other, one.method, one.path, one.body); got != http.StatusMisdirectedRequest {
				t.Errorf("%s as %s: status %d", one.path, other, got)
			}
		}
		if got := ask("own.test:8080", one.method, one.path, one.body); got != one.want {
			t.Errorf("%s at its own address: status %d, want %d", one.path, got, one.want)
		}
	}
}

func TestServeNamesAnAddressInUse(t *testing.T) {
	taken := listen(t)
	defer taken.Close()
	address := taken.Addr().String()
	var out bytes.Buffer
	code := run(t.Context(), []string{"serve"}, environment(map[string]string{
		"DATABASE_URL": "postgres://unused", "LISTEN_ADDR": address,
	}), &out)
	if code != 1 || !strings.Contains(out.String(), "LISTEN_ADDR") || !strings.Contains(out.String(), address+" is already in use") {
		t.Fatalf("code=%d out=%q", code, out.String())
	}
}

func TestStoppingFinishesOpenRequests(t *testing.T) {
	arrived, finish := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(finish) })
	defer release()
	slow := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(arrived)
		<-finish
		io.WriteString(w, "finished")
	})
	listener := listen(t)
	address := listener.Addr().String()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	served := make(chan error, 1)
	log := events.New(nil)
	stopping, done := log.Subscribe("acme")
	done = sync.OnceFunc(done)
	defer done()
	go func() {
		served <- serveUntilStopped(ctx, listener, slow, log, func(context.Context) error {
			select {
			case <-finish:
				return nil
			default:
				return errors.New("shutdown passed an unfinished request")
			}
		})
	}()

	answer := make(chan string, 1)
	go func() {
		reply, err := (&http.Client{Timeout: 2 * stopLimit}).Get("http://" + address)
		if err != nil {
			answer <- err.Error()
			return
		}
		defer reply.Body.Close()
		body, _ := io.ReadAll(reply.Body)
		answer <- string(body)
	}()

	select {
	case <-arrived:
	case got := <-answer:
		t.Fatalf("request never arrived: %s", got)
	}
	stop()
	// Shutdown closes the listener before telling live connections to stop.
	select {
	case <-stopping:
		done()
	case <-time.After(stopLimit):
		t.Fatal("shutdown never started")
	}
	if conn, err := net.DialTimeout("tcp", address, stopLimit); err == nil {
		conn.Close()
		t.Error("it still accepts new visitors while stopping")
	}
	select {
	case err := <-served:
		t.Fatalf("it stopped before the request was finished: %v", err)
	default:
	}
	release()
	if got := <-answer; got != "finished" {
		t.Errorf("answer %q", got)
	}
	select {
	case err := <-served:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(stopLimit):
		t.Fatal("server never stopped")
	}
}

func TestSlowVisitorsAreCutOff(t *testing.T) {
	server := newServer(nil)
	if server.ReadHeaderTimeout != 10*time.Second || server.ReadTimeout != 30*time.Second {
		t.Fatalf("limits are %v and %v", server.ReadHeaderTimeout, server.ReadTimeout)
	}
}

// A runner asks every 30 seconds, and proxies such as Caddy keep a connection for up to 2 minutes. If we closed it at the
// same moment, a request on its way would be lost. Without a limit of its own, Go would take the one for reading.
func TestAQuietConnectionStaysLongEnough(t *testing.T) {
	if server := newServer(nil); server.IdleTimeout <= 2*time.Minute {
		t.Errorf("a quiet connection is closed after %v", server.IdleTimeout)
	}
}

// Someone sends the start of a request and never the rest. A live connection, which is quiet
// for just as long, must stay.
func TestTheTimeLimitSparesLiveConnections(t *testing.T) {
	bodies := make(chan error, 1)
	timedOut := make(chan struct{})
	server := newServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/live" {
			_, err := io.ReadAll(r.Body)
			bodies <- err
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		select {
		case <-timedOut:
		case <-t.Context().Done():
			return
		}
		conn.Write(conn.CloseRead(r.Context()), websocket.MessageText, []byte("still here"))
	}))
	server.ReadTimeout = 200 * time.Millisecond
	listener := listen(t)
	go server.Serve(listener)
	defer server.Close()
	address := listener.Addr().String()

	live, _, err := websocket.Dial(t.Context(), "ws://"+address+"/live", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer live.CloseNow()
	slow, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	io.WriteString(slow, "POST / HTTP/1.1\r\nHost: test\r\nContent-Length: 10\r\n\r\n{")
	select {
	case err := <-bodies:
		var timeout net.Error
		if !errors.As(err, &timeout) || !timeout.Timeout() {
			t.Errorf("wanted the unfinished request to time out, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request was held open")
	}
	close(timedOut)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, text, err := live.Read(ctx); err != nil || string(text) != "still here" {
		t.Errorf("the live connection: %q %v", text, err)
	}
}

func environment(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) { value, ok := values[key]; return value, ok }
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return listener
}

// The database closes right after the server stops, so live connections must be finished by then.
func TestStoppingWaitsForLiveConnections(t *testing.T) {
	log := events.New(nil)
	signals, done := log.Subscribe("acme")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	served := make(chan error, 1)
	listener := listen(t)
	go func() { served <- serveUntilStopped(ctx, listener, http.NotFoundHandler(), log) }()

	stop()
	select {
	case <-signals:
	case <-time.After(5 * time.Second):
		t.Fatal("nobody told the live connection")
	}
	select {
	case err := <-served:
		t.Fatalf("it stopped before the live connection was finished: %v", err)
	case <-time.After(300 * time.Millisecond): // No completion signal is due while the live subscriber is still open.
	}
	done()
	select {
	case err := <-served:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(stopLimit):
		t.Fatal("waiting for shutdown after the live connection finished")
	}
}

// Emails get what is left of the 10 seconds for stopping, not another 10.
func TestStoppingWaitsForEmailsWithinTheSameLimit(t *testing.T) {
	log := events.New(nil)
	signals, done := log.Subscribe("acme")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	deadlines := make(chan time.Time, 1)
	served := make(chan error, 1)
	listener := listen(t)
	go func() {
		served <- serveUntilStopped(ctx, listener, http.NotFoundHandler(), log, func(ctx context.Context) error {
			deadline, _ := ctx.Deadline()
			deadlines <- deadline
			return errors.New("an email is stuck")
		})
	}()
	stop()
	select {
	case <-signals: // stopping has begun, and so has its limit
	case <-time.After(stopLimit):
		t.Fatal("waiting for the shutdown signal before checking the email deadline")
	}
	begun := time.Now()
	done()
	if err := <-served; err == nil || !strings.Contains(err.Error(), "an email is stuck") {
		t.Fatalf("err=%v", err)
	}
	select {
	case deadline := <-deadlines:
		if deadline.IsZero() || !deadline.Before(begun.Add(stopLimit)) {
			t.Errorf("the limit is %v after stopping began", deadline.Sub(begun))
		}
	default:
		t.Fatal("the server stopped without waiting for emails")
	}
}

func TestStartupSettings(t *testing.T) {
	folder := t.TempDir()
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(folder, 0o700)
	for name, tt := range map[string]struct{ setting, value string }{
		"database":  {"DATABASE_URL", "postgres://user:secret-word@localhost:bad/db"},
		"listener":  {"LISTEN_ADDR", "secret-word"},
		"folder":    {"FILES_FOLDER", filepath.Join(folder, "secret-word")},
		"read only": {"FILES_FOLDER", folder},
		"key":       {"SECRETS_KEY", "broken"},
		"limit":     {"FILES_LIMIT_GB", ""},
	} {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"DATABASE_URL": "postgres://localhost:bad/db", "LISTEN_ADDR": "127.0.0.1:0"}
			env[tt.setting] = tt.value
			command := "serve"
			if tt.setting == "DATABASE_URL" {
				command = "migrate"
			}
			var out bytes.Buffer
			if code := run(t.Context(), []string{command}, environment(env), &out); code != 1 || !strings.Contains(out.String(), tt.setting) || strings.Contains(out.String(), "secret-word") {
				t.Errorf("expected exit 1 and a safe error naming %s", tt.setting)
			}
		})
	}
}

func TestComposeSettings(t *testing.T) {
	data, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range []string{"PUBLIC_URL: ${PUBLIC_URL:-}", "FILES_LIMIT_GB: ${FILES_LIMIT_GB-10}"} {
		if !strings.Contains(string(data), setting) {
			t.Error("missing", setting)
		}
	}
}

func TestWritableFolder(t *testing.T) {
	path := t.TempDir()
	folder, err := files.OpenFolder(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := folder.CheckWritable(); err != nil {
		t.Fatal(err)
	}
	if empty, err := folder.IsEmpty(); err != nil || !empty {
		t.Fatal("the write check left a file behind", err)
	}
}

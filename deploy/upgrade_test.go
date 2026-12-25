package deploy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// TestUpgrade starts a new version on the database of an old one, as people do, and restores the backup
// that they made before. scripts/release.sh builds both servers and calls it.
func TestUpgrade(t *testing.T) {
	old, fresh := os.Getenv("UPGRADE_OLD"), os.Getenv("UPGRADE_NEW")
	if old == "" {
		t.Skip("only scripts/release.sh runs this")
	}
	suffix := strings.ToLower(rand.Text())
	before := newPlace(t, "workngn_release_upgrade_"+suffix)
	after := newPlace(t, "workngn_release_restored_"+suffix)
	before.run(old, "migrate")
	ana, bo := before.serve(old)
	team := before.fill(ana, bo)
	was := team.look(ana, bo)
	before.stop()

	// The guide says to make the backup with the old version. Only the first version has to do it with
	// the new one, because the commit before it can't.
	maker := old
	if os.Getenv("UPGRADE_FIRST") == "yes" {
		maker = fresh
		t.Log("The new server made the backup, because the old commit has no command for it.")
	}
	backup := filepath.Join(t.TempDir(), "backup.tar")
	before.backUp(maker, backup)

	before.run(fresh, "migrate")
	before.serveAgain(fresh, ana, bo)
	team.check(ana, bo, was)
	before.stop()
	if t.Failed() {
		return
	}
	t.Log("Upgraded: everything is there, both people are still signed in, a password still works, and the private channel is still closed.")

	after.restore(fresh, backup)
	after.run(fresh, "migrate")
	after.serveAgain(fresh, ana, bo)
	team.check(ana, bo, was)
	after.stop()
	if t.Failed() {
		return
	}
	t.Log("Restored the backup into an empty database: the same.")
}

// place is one database and one folder for files, with the server that uses them.
type place struct {
	t        *testing.T
	settings []string
	server   *exec.Cmd
	address  string
	code     string // for the first person. Older servers have none
}

// newPlace refuses a database that is already there, so it never deletes one that it didn't create.
func newPlace(t *testing.T, name string) *place {
	t.Helper()
	main := os.Getenv("UPGRADE_DATABASE")
	execute := func(sql string) error {
		db, err := pgx.Connect(context.Background(), main) // t.Context has ended when it cleans up
		if err != nil {
			return err
		}
		defer db.Close(context.Background())
		_, err = db.Exec(context.Background(), sql)
		return err
	}
	if err := execute("CREATE DATABASE " + name); err != nil {
		t.Fatalf("%v\nIf the database %s is left from a run that was stopped, look at it and delete it yourself.", err, name)
	}
	p := &place{t: t}
	t.Cleanup(func() {
		p.stop()
		if err := execute("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	address, err := url.Parse(main)
	if err != nil {
		t.Fatal(err)
	}
	address.Path = "/" + name
	p.settings = append(os.Environ(), "DATABASE_URL="+address.String(), "LISTEN_ADDR=127.0.0.1:0",
		"PUBLIC_URL=http://localhost", "FILES_FOLDER="+filepath.Join(t.TempDir(), "files"), "OPEN_SIGN_UP=false")
	return p
}

func (p *place) command(program string, args ...string) (*exec.Cmd, *bytes.Buffer) {
	command, said := exec.CommandContext(p.t.Context(), program, args...), &bytes.Buffer{}
	command.Env, command.Stderr = p.settings, said
	return command, said
}

func (p *place) finish(command *exec.Cmd, said *bytes.Buffer) {
	p.t.Helper()
	if err := command.Run(); err != nil {
		p.t.Fatalf("%s: %v\n%s", strings.Join(command.Args[1:], " "), err, said)
	}
}

func (p *place) run(program string, args ...string) {
	p.t.Helper()
	p.finish(p.command(program, args...))
}

func (p *place) backUp(program, file string) {
	p.t.Helper()
	to, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		p.t.Fatal(err)
	}
	defer to.Close()
	command, said := p.command(program, "backup")
	command.Stdout = to
	p.finish(command, said)
	if !strings.Contains(said.String(), "The backup is complete. It holds the database and 1 uploaded file.") {
		p.t.Fatal(said)
	}
}

func (p *place) restore(program, file string) {
	p.t.Helper()
	from, err := os.Open(file)
	if err != nil {
		p.t.Fatal(err)
	}
	defer from.Close()
	command, said := p.command(program, "restore")
	command.Stdin = from
	p.finish(command, said)
}

func (p *place) start(program string) {
	p.t.Helper()
	command := exec.Command(program, "serve") // stop ends it, so that it can finish
	command.Env = p.settings
	output, err := command.StderrPipe()
	if err != nil {
		p.t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		p.t.Fatal(err)
	}
	p.server, p.address, p.code = command, "", ""
	lines := make(chan string, 100)
	go func() {
		for scanner := bufio.NewScanner(output); scanner.Scan(); {
			select {
			case lines <- scanner.Text():
			default: // nobody reads any more
			}
		}
		close(lines)
	}()
	var said []string
	wait := time.After(30 * time.Second)
	for {
		select {
		case line, open := <-lines:
			if !open {
				p.t.Fatalf("the server stopped:\n%s", strings.Join(said, "\n"))
			}
			said = append(said, line)
			if _, address, found := strings.Cut(line, "Listening on "); found {
				p.address = address
				wait = time.After(time.Second) // for the setup code, which comes right after it
			} else if _, code, found := strings.Cut(line, "Setup code for the first person: "); found {
				p.code = code
			}
		case <-wait:
			if p.address == "" {
				p.t.Fatalf("the server didn't start:\n%s", strings.Join(said, "\n"))
			}
			return
		}
	}
}

func (p *place) stop() {
	if p.server == nil {
		return
	}
	p.server.Process.Signal(syscall.SIGTERM)
	if err := p.server.Wait(); err != nil {
		p.t.Errorf("stop the server: %v", err)
	}
	p.server = nil
}

// serve starts the server for two new people.
func (p *place) serve(program string) (ana, bo *person) {
	p.t.Helper()
	p.start(program)
	return newPerson(p.t, p.address), newPerson(p.t, p.address)
}

// serveAgain starts it for the same people, with the cookies that they already have.
func (p *place) serveAgain(program string, people ...*person) {
	p.t.Helper()
	p.start(program)
	for _, one := range people {
		one.address = p.address
	}
	health := people[0].get("/api/v1/health").(map[string]any)
	if want := os.Getenv("UPGRADE_VERSION"); health["version"] != want {
		p.t.Errorf("the server says that it is version %v, want %s", health["version"], want)
	}
}

type person struct {
	t       *testing.T
	address string
	client  *http.Client
}

func newPerson(t *testing.T, address string) *person {
	jar, _ := cookiejar.New(nil) // never fails
	return &person{t, address, &http.Client{Jar: jar, Timeout: 30 * time.Second}}
}

func (p *person) ask(method, path, body string, header ...string) (int, []byte) {
	p.t.Helper()
	request, err := http.NewRequestWithContext(p.t.Context(), method, p.address+path, strings.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	if len(header) == 2 {
		request.Header.Set(header[0], header[1])
	}
	reply, err := p.client.Do(request)
	if err != nil {
		p.t.Fatal(err)
	}
	defer reply.Body.Close()
	got, err := io.ReadAll(reply.Body)
	if err != nil {
		p.t.Fatal(err)
	}
	return reply.StatusCode, got
}

func (p *person) get(path string) (answer any) {
	p.t.Helper()
	status, got := p.ask("GET", path, "")
	if err := json.Unmarshal(got, &answer); err != nil || status != 200 {
		p.t.Fatalf("GET %s: %d %s", path, status, got)
	}
	return answer
}

// make sends something new, and returns one field of the answer.
func (p *person) make(field, path, body string, header ...string) string {
	p.t.Helper()
	status, got := p.ask("POST", path, body, header...)
	var answer map[string]any
	if err := json.Unmarshal(got, &answer); err != nil || status != 201 {
		p.t.Fatalf("POST %s: %d %s", path, status, got)
	}
	text, _ := answer[field].(string)
	if text == "" {
		p.t.Fatalf("POST %s: no %s in %s", path, field, got)
	}
	return text
}

// team is a workspace with two people, and what belongs to it.
type team struct {
	t                *testing.T
	workspace, plans string
	pages            []string // that Bo can read too
	file             string
}

const (
	content = "a file from the old version"
	secret  = "only Ana may read this"
)

func id(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

// fill does what a small team does: write, answer, talk in private, send a file and plan a ticket.
func (p *place) fill(ana, bo *person) *team {
	t := p.t
	t.Helper()
	setup := ""
	if p.code != "" {
		setup = `,"setupCode":"` + p.code + `"`
	}
	ana.make("id", "/api/v1/accounts", `{"name":"Ana","email":"ana@example.com","password":"a few random words"`+setup+`}`)
	workspace := "/api/v1/workspaces/" + ana.make("id", "/api/v1/workspaces", `{"name":"Acme"}`)
	code := ana.make("code", workspace+"/invitations", "")
	bo.make("id", "/api/v1/accounts", `{"name":"Bo","email":"bo@example.com","password":"some other random words","invitation":"`+code+`"}`)

	general := ""
	for _, one := range ana.get(workspace + "/channels").(map[string]any)["channels"].([]any) {
		if channel := one.(map[string]any); channel["name"] == "general" {
			general, _ = channel["id"].(string)
		}
	}
	plans := workspace + "/channels/" + ana.make("id", workspace+"/channels", `{"name":"plans","private":true}`)
	ana.make("id", plans+"/messages", `{"id":"`+id(1)+`","text":"`+secret+`"}`)

	file := ana.make("id", workspace+"/files", content, "Workbench-File-Name", "plan.txt")
	messages := workspace + "/channels/" + general + "/messages"
	ana.make("id", messages, `{"id":"`+id(2)+`","text":"Hello **Bo**, 你好 👋","files":["`+file+`"]}`)
	bo.make("id", messages+"/"+id(2)+"/replies", `{"id":"`+id(3)+`","text":"Hello Ana"}`)
	project := workspace + "/projects/" + ana.make("id", workspace+"/projects", `{"id":"`+id(4)+`","name":"App","prefix":"APP","homeChannelId":"`+general+`"}`)
	ticket := bo.make("id", project+"/tickets", `{"id":"`+id(5)+`","title":"Login fails","description":"Every time"}`)
	return &team{t, workspace, plans, []string{
		"/api/v1/me", "/api/v1/workspaces", workspace + "/members", workspace + "/channels", messages, messages + "/" + id(2) + "/replies",
		workspace + "/projects", project + "/tickets", workspace + "/tickets/" + ticket,
		workspace + "/inbox",
	}, workspace + "/files/" + file}
}

// look reads everything as both people see it.
func (all *team) look(ana, bo *person) map[string]any {
	all.t.Helper()
	seen := map[string]any{"Ana " + all.plans: ana.get(all.plans + "/messages")}
	for _, page := range all.pages {
		seen["Ana "+page], seen["Bo "+page] = ana.get(page), bo.get(page)
	}
	if text := fmt.Sprint(seen["Ana "+all.plans]); !strings.Contains(text, secret) {
		all.t.Fatalf("the private channel has no message: %s", text)
	}
	return seen
}

// check compares everything with what the old version showed. A new version may add to an answer.
func (all *team) check(ana, bo *person, was map[string]any) {
	all.t.Helper()
	now := all.look(ana, bo)
	for page, before := range was {
		if lost := missing(before, now[page]); lost != "" {
			all.t.Errorf("%s: %s", page, lost)
		}
	}
	for _, one := range []*person{ana, bo} {
		if status, got := one.ask("GET", all.file, ""); status != 200 || string(got) != content {
			all.t.Errorf("the file: %d %q", status, got)
		}
	}
	if status, got := bo.ask("GET", all.plans+"/messages", ""); status != 404 {
		all.t.Errorf("Bo reads the private channel: %d %s", status, got)
	}
	for word, found := range map[string]bool{"hello": true, "only": false} { // Bo searches also in what is older
		status, got := bo.ask("POST", all.workspace+"/search/messages", `{"words":"`+word+`"}`)
		if status != 200 || strings.Contains(string(got), id(1)) || strings.Contains(string(got), id(2)) != found {
			all.t.Errorf("Bo looks for %q: %d %s", word, status, got)
		}
	}
	another := newPerson(all.t, ana.address) // a browser without the cookies from before
	if status, _ := another.ask("GET", all.workspace+"/members", ""); status != 401 {
		all.t.Errorf("a stranger gets %d, want 401", status)
	}
	if status, got := another.ask("POST", "/api/v1/session", `{"email":"ana@example.com","password":"a few random words"}`); status != 200 {
		all.t.Errorf("Ana can't sign in with her password: %d %s", status, got)
	} else {
		another.get(all.plans + "/messages")
	}
	general := all.pages[4]
	bo.make("id", general, `{"id":"`+id(6)+`","text":"written after the upgrade"}`)
	if text := fmt.Sprint(ana.get(general)); !strings.Contains(text, "written after the upgrade") {
		all.t.Error("Ana doesn't get a new message")
	}
}

// missing says what of an old answer isn't in the new one, or "" if all of it is there.
func missing(before, now any) string {
	switch before := before.(type) {
	case map[string]any:
		fields, _ := now.(map[string]any)
		for name, value := range before {
			if lost := missing(value, fields[name]); lost != "" {
				return name + ": " + lost
			}
		}
		return ""
	case []any:
		list, _ := now.([]any)
		if len(list) != len(before) {
			return fmt.Sprintf("%d entries, but there were %d", len(list), len(before))
		}
		for i, value := range before {
			if lost := missing(value, list[i]); lost != "" {
				return fmt.Sprintf("%d: %s", i+1, lost)
			}
		}
		return ""
	}
	if before != now {
		return fmt.Sprintf("%v, but it was %v", now, before)
	}
	return ""
}

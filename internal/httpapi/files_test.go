package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/api"
	"workbench/internal/files"
)

// A real picture, 3 pixels wide and 2 high. More can follow it, and it's still a picture.
var pngStart = func() string {
	var all bytes.Buffer
	if err := png.Encode(&all, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		panic(err)
	}
	return all.String()
}()

func TestSendAndOpenFiles(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	page := bo.watch(acme, "")
	page.next()
	picture, plan := ana.upload(acme, "Zoë & me.png", pngStart+"x"), ana.upload(acme, "plan.txt", "the plan")
	bo.expect("GET", acme+"/files/"+picture.Id, "", 404, `"not_found"`) // she didn't send it yet
	ana.expect("GET", acme+"/files/"+picture.Id, "", 200, pngStart)

	if picture.Width == nil || *picture.Width != 3 || *picture.Height != 2 || plan.Width != nil {
		t.Errorf("%+v, %+v", picture, plan)
	}
	// Without a text, in the order she chose. Sending again changes nothing.
	for range 2 {
		sent := decode[api.Message](t, ana.read("POST", general+"/messages", messageWith(1, "", plan.Id, picture.Id)))
		if sent.Files == nil || len(*sent.Files) != 2 || (*sent.Files)[0] != plan || !reflect.DeepEqual((*sent.Files)[1], picture) {
			t.Fatalf("%+v", sent.Files)
		}
	}
	if live := page.next(); live.Message == nil || live.Message.Files == nil || len(*live.Message.Files) != 2 {
		t.Errorf("live: %+v", live)
	}
	bo.expect("GET", general+"/messages", "", 200, `"name":"plan.txt","size":8,"type":"application/octet-stream"`)
	bo.expect("GET", acme+"/files/"+plan.Id, "", 200, "the plan")

	reply := bo.upload(acme, "reply.txt", "a reply")
	bo.expect("POST", general+"/messages/"+messageID(1)+"/replies", messageWith(2, "see here", reply.Id), 201, "reply.txt")
	ana.expect("GET", general+"/messages/"+messageID(1)+"/replies", "", 200, "reply.txt")
	ana.expect("GET", acme+"/files/"+reply.Id, "", 200, "a reply")

	// Its text can change and go, and the files stay.
	ana.expect("PATCH", general+"/messages/"+messageID(1), `{"text":"look"}`, 200, "plan.txt")
	ana.expect("PATCH", general+"/messages/"+messageID(1), `{"text":""}`, 200, "plan.txt")
	bo.expect("POST", general+"/messages", newMessage(3, "x"), 201, "")
	bo.expect("PATCH", general+"/messages/"+messageID(3), `{"text":""}`, 400, "")

	// Deleting the message deletes them for everyone, also if it stays because of its replies.
	ana.expect("DELETE", general+"/messages/"+messageID(1), "", 204, "")
	for _, person := range []*browser{ana, bo} {
		person.expect("GET", acme+"/files/"+plan.Id, "", 404, `"not_found"`)
		person.expect("GET", acme+"/files/"+picture.Id, "", 404, `"not_found"`)
		if list := person.read("GET", general+"/messages", ""); strings.Contains(list, "plan.txt") {
			t.Errorf("still listed: %s", list)
		}
	}
	bo.expect("GET", acme+"/files/"+reply.Id, "", 200, "a reply")
	var left int
	if err := ana.pool.QueryRow(t.Context(), "SELECT count(*) FROM files").Scan(&left); err != nil || left != 1 {
		t.Errorf("%d lines are left, err=%v", left, err)
	}
}

// A file belongs to its message. Whoever can't see that gets the answer for a file that doesn't exist.
// TestAPrivateChannelDoesNotExistForOthers tries a private channel too.
func TestWhoCanOpenAFile(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	cy := ana.another()
	cy.expect("POST", "/api/v1/accounts", `{"name":"Cy","email":"cy@example.com","password":"a few random words","invitation":"`+ana.invite(acme).Code+`"}`, 201, "")
	people := ana.members(acme)
	ana.expect("PATCH", acme+"/members/"+people["Cy"].Id, `{"role":"owner"}`, 200, "")
	missing := cy.read("GET", acme+"/files/"+unknownID, "")
	hidden := func(name string, person *browser, file api.File) {
		t.Helper()
		if got := person.read("GET", acme+"/files/"+file.Id, ""); got != missing || !strings.HasPrefix(got, "404 ") {
			t.Errorf("%s: %s", name, got)
		}
	}

	// A direct message of Ana and Bo. Cy is an owner, and still outside.
	direct := decode[api.Conversation](t, ana.read("POST", acme+"/direct-messages", `{"people":["`+people["Bo"].Id+`"]}`))
	file := ana.upload(acme, "direct.txt", "for Bo")
	ana.expect("POST", acme+"/channels/"+direct.Id+"/messages", messageWith(1, "", file.Id), 201, "")
	bo.expect("GET", acme+"/files/"+file.Id, "", 200, "for Bo")
	hidden("a direct message", cy, file)

	// A public channel becomes private, without Cy.
	app := acme + "/channels/" + ana.newChannel(acme, `{"name":"app"}`).Id
	shared := ana.upload(acme, "shared.txt", "shared")
	ana.expect("POST", app+"/messages", messageWith(2, "", shared.Id), 201, "")
	cy.expect("GET", acme+"/files/"+shared.Id, "", 200, "shared")
	ana.expect("PUT", app+"/private", "", 200, "")
	hidden("a channel that became private", cy, shared)

	// The address of another workspace doesn't help, also not for someone in both.
	other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
	ana.expect("GET", other+"/files/"+shared.Id, "", 404, "")

	// Nobody can send someone else's file, or one that was sent before, to read it that way.
	unsent := ana.upload(acme, "unsent.txt", "unsent")
	hidden("an unsent file", bo, unsent)
	for name, id := range map[string]string{"someone else's": unsent.Id, "a hidden one": shared.Id, "a missing one": unknownID, "no ID": "x"} {
		if got := bo.read("POST", general+"/messages", messageWith(3, "x", id)); !strings.HasPrefix(got, "409 ") || !strings.Contains(got, `"file_gone"`) {
			t.Errorf("%s: %s", name, got)
		}
	}
	ana.expect("POST", general+"/messages", messageWith(4, "x", shared.Id), 409, `"file_gone"`)
	ana.expect("POST", general+"/messages", messageWith(4, "x", unsent.Id, unsent.Id), 409, `"file_gone"`)

	// Signed out, and removed from the workspace.
	stranger := ana.another()
	stranger.expect("GET", acme+"/files/"+file.Id, "", 401, "")
	bo.expect("GET", acme+"/files/"+file.Id, "", 200, "for Bo")
	ana.expect("DELETE", acme+"/members/"+people["Bo"].Id, "", 204, "")
	bo.expect("GET", acme+"/files/"+file.Id, "", 404, "")
}

// The page only offers files if the server can keep them.
func TestThePageKnowsWhetherFilesWork(t *testing.T) {
	t.Parallel()
	ana, _, _, _ := twoInAcme(t)
	ana.expect("GET", "/api/v1/workspaces", "", 200, `"files":true`)
	without, _, acme, _ := twoInAcmeWith(t, time.Second, func(s *server) { s.files = files.New(s.db.(*pgxpool.Pool), nil, 0) })
	without.expect("GET", "/api/v1/workspaces", "", 200, `"files":false`)
	without.expect("PATCH", acme, `{"name":"New"}`, 200, `"files":false`)
	without.expect("POST", acme+"/files", "x", 409, `"files_not_set_up"`)
}

// The page didn't hear that a message was saved, and uploads its files again. The message keeps its
// first files, and nobody gets it twice.
func TestSendingAgainWithNewUploads(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	first, again := ana.upload(acme, "a.txt", "a"), ana.upload(acme, "a.txt", "a")
	ana.expect("POST", general+"/messages", messageWith(1, "", first.Id), 201, first.Id)
	ana.expect("POST", general+"/messages", messageWith(1, "", again.Id), 201, first.Id)
	ana.expect("GET", acme+"/files/"+first.Id, "", 200, "a")

	// If the old upload is gone and nothing was saved, the same message goes through with the new one.
	gone := ana.upload(acme, "b.txt", "b")
	ana.expect("DELETE", acme+"/files/"+gone.Id, "", 204, "")
	ana.expect("POST", general+"/messages", messageWith(2, "", gone.Id), 409, `"file_gone"`)
	ana.expect("POST", general+"/messages", messageWith(2, "", again.Id), 201, again.Id)
}

// The inbox shows the names of files, because a message may have no text.
func TestFilesInTheInbox(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	talk := ana.talkTo(acme, ana.members(acme)["Bo"].Id)
	file := ana.upload(acme, "plan.txt", "x")
	ana.expect("POST", talk+"/messages", messageWith(1, "", file.Id), 201, "")
	bo.expect("GET", acme+"/inbox", "", 200, `"name":"plan.txt"`)
}

// Taking back an upload. Nobody can delete someone else's, or one that was sent.
func TestTakeBackAFile(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	unsent, sent := ana.upload(acme, "unsent.txt", "unsent"), ana.upload(acme, "sent.txt", "sent")
	ana.expect("POST", general+"/messages", messageWith(1, "", sent.Id), 201, "")
	bo.expect("DELETE", acme+"/files/"+unsent.Id, "", 204, "")
	ana.expect("DELETE", acme+"/files/"+sent.Id, "", 204, "")
	ana.expect("GET", acme+"/files/"+unsent.Id, "", 200, "unsent")
	ana.expect("GET", acme+"/files/"+sent.Id, "", 200, "sent")
	ana.expect("DELETE", acme+"/files/"+unsent.Id, "", 204, "")
	ana.expect("GET", acme+"/files/"+unsent.Id, "", 404, "")
	ana.expect("POST", general+"/messages", messageWith(2, "", unsent.Id), 409, `"file_gone"`)
}

// What someone sent stays when they are removed. What they didn't send goes.
func TestFilesOfARemovedPerson(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	bo.upload(acme, "unsent.txt", "unsent")
	sent := bo.upload(acme, "sent.txt", "sent")
	bo.expect("POST", general+"/messages", messageWith(1, "", sent.Id), 201, "")
	ana.expect("DELETE", acme+"/members/"+ana.members(acme)["Bo"].Id, "", 204, "")
	ana.expect("GET", acme+"/files/"+sent.Id, "", 200, "sent")
	var left int
	if err := ana.pool.QueryRow(t.Context(), "SELECT count(*) FROM files").Scan(&left); err != nil || left != 1 {
		t.Errorf("%d lines are left, err=%v", left, err)
	}
}

// A copy could be seen by someone who may not see it any more, or by the next person.
func TestTheBrowserKeepsNoCopyOfAFile(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	secret, bosID := ana.privateChannel(acme, "secret"), ana.members(acme)["Bo"].Id
	ana.expect("PUT", secret+"/members/"+bosID, "", 204, "")
	file := ana.upload(acme, "a.png", pngStart)
	ana.expect("POST", secret+"/messages", messageWith(1, "", file.Id), 201, "")
	first := bo.expect("GET", acme+"/files/"+file.Id, "", 200, "")
	if got := first.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
	ana.expect("DELETE", secret+"/members/"+bosID, "", 204, "")
	bo.expect("GET", acme+"/files/"+file.Id, "", 404, `"not_found"`)
}

// What people upload must never run in our site.
func TestUploadedPagesNeverRun(t *testing.T) {
	t.Parallel()
	ana, _, acme, _ := twoInAcme(t)
	const locked = "default-src 'none'; frame-ancestors 'none'; sandbox"
	for _, try := range []struct{ name, content, kind, how, policy string }{
		{"page.html", "<!DOCTYPE html><script>alert(1)</script>", files.Unknown, "attachment", locked},
		{"photo.png", "<!DOCTYPE html><script>alert(1)</script>", files.Unknown, "attachment", locked},
		{"photo.svg", `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`, files.Unknown, "attachment", locked},
		{"code.js", "alert(1)", files.Unknown, "attachment", locked},
		{"page.html", pngStart + "<script>alert(1)</script>", "image/png", "inline", locked},
		{"plan.pdf", "%PDF-1.7", "application/pdf", "inline", "frame-ancestors 'none'"},
	} {
		file := ana.upload(acme, try.name, try.content)
		reply := ana.expect("GET", acme+"/files/"+file.Id, "", 200, try.content)
		for name, want := range map[string]string{
			"Content-Type": try.kind, "X-Content-Type-Options": "nosniff", "Content-Security-Policy": try.policy,
			"Content-Disposition": try.how + "; filename=" + try.name, "Cross-Origin-Resource-Policy": "same-origin",
		} {
			if got := reply.Header.Get(name); got != want {
				t.Errorf("%s with %.20q: %s is %q, want %q", try.name, try.content, name, got, want)
			}
		}
	}
	// A name can't add headers, and other alphabets arrive.
	file := ana.upload(acme, "a\"\r\nX-Bad: 1; Größe.html", "x")
	reply := ana.expect("GET", acme+"/files/"+file.Id, "", 200, "x")
	if got := reply.Header.Get("Content-Disposition"); reply.Header.Get("X-Bad") != "" || got != "attachment; filename*=utf-8''a%22%20X-Bad%3A%201%3B%20Gr%C3%B6%C3%9Fe.html" {
		t.Errorf("Content-Disposition %q", got)
	}
}

func TestFileLimits(t *testing.T) {
	t.Parallel()
	ana, _, acme, general := twoInAcme(t)
	// The server refuses it by its announced size, before any of it arrives.
	large := httpRequest(t, ana, acme, files.SizeLimit+1, strings.NewReader("x"))
	if reply, err := ana.client.Do(large); err == nil {
		defer reply.Body.Close()
		if got, _ := io.ReadAll(reply.Body); reply.StatusCode != 413 || !strings.Contains(string(got), `"file_too_large"`) {
			t.Errorf("too large: %d %s", reply.StatusCode, got)
		}
	} // otherwise the server ended the connection, which is fine too
	ana.expect("GET", general+"/messages", "", 200, "")

	largest := ana.upload(acme, "a", strings.Repeat("x", files.SizeLimit))
	ids := []string{largest.Id}
	for range 10 {
		ids = append(ids, ana.upload(acme, "a", "a").Id)
	}
	ana.expect("POST", general+"/messages", messageWith(1, "x", ids...), 400, "at most 10")
	ana.expect("POST", general+"/messages", messageWith(1, "x", ids[:10]...), 201, "")
	ana.expect("POST", general+"/messages", messageWith(2, "", ids[0]), 409, `"file_gone"`)
	ana.expect("POST", general+"/messages", messageWith(2, ""), 400, "")

	if _, err := ana.pool.Exec(t.Context(), "UPDATE files SET size = $1 WHERE id = $2", testSpace, largest.Id); err != nil {
		t.Fatal(err)
	}
	ana.expect("POST", acme+"/files", "x", 409, `"files_full"`)
}

// A slow line may take longer than the server's usual limit, as long as something arrives.
func TestASlowUploadGoesOn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, checkASlowUploadGoesOn)
}

func checkASlowUploadGoesOn(t *testing.T) {
	server, browser := net.Pipe()
	defer browser.Close()
	control := &deadlines{Conn: server}
	reader := &patientReader{body: server, control: http.NewResponseController(control), end: time.Now().Add(uploadTime)}
	go browser.Write([]byte("ab"))
	for i := range 2 {
		if i == 1 {
			time.Sleep(uploadSilence / 2) // Advance the test clock between reads.
		}
		if _, err := reader.Read(make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
	}
	if len(control.set) != 2 || time.Until(control.set[1]) != uploadSilence {
		t.Errorf("deadlines %v", control.set)
	}
	reader.end = time.Now() // but not forever
	if _, err := reader.Read(make([]byte, 1)); err == nil {
		t.Error("it went on after its end")
	}
}

// deadlines notes how long the server would wait.
type deadlines struct {
	net.Conn
	set []time.Time
}

func (d *deadlines) Header() http.Header { return nil }
func (d *deadlines) WriteHeader(int)     {}
func (d *deadlines) SetReadDeadline(until time.Time) error {
	d.set = append(d.set, until)
	return d.Conn.SetReadDeadline(until)
}

// Someone sends files in two messages at once, and deletes others meanwhile. Each file ends up in one
// message or in none, and nothing is left over.
func TestFilesInAStorm(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	const rounds = 15 // fewer than the unsent files that a person can have
	results := make(chan string)
	for n := range rounds {
		file := ana.upload(acme, "a", "content")
		for i := range 2 {
			go func() { results <- mustTry(ana.try("POST", general+"/messages", messageWith(2*n+i+1, "", file.Id))) }()
		}
		go func() { results <- mustTry(bo.try("GET", acme+"/files/"+file.Id, "")) }()
		go func() { results <- mustTry(ana.try("DELETE", general+"/messages/"+messageID(2*n+1), "")) }()
	}
	count := map[string]int{}
	for range 4 * rounds {
		result := <-results
		count[result[:3]]++
		if strings.HasPrefix(result, "5") || strings.HasPrefix(result, "error") {
			t.Error(result)
		}
	}
	if count["201"] != rounds {
		t.Errorf("answers: %v, want %d sent messages", count, rounds)
	}
	if err := ana.files.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	var wrong int
	err := ana.pool.QueryRow(t.Context(), `SELECT count(*) FROM files AS f LEFT JOIN messages AS m ON m.id = f.message_id WHERE m.id IS NULL OR m.deleted_at IS NOT NULL`).Scan(&wrong)
	if err != nil || wrong != 0 {
		t.Errorf("%d files have no message, err=%v", wrong, err)
	}
}

func mustTry(got string, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	return got
}

const testSpace = 100 << 20

func newFiles(t *testing.T, pool *pgxpool.Pool) *files.Service {
	t.Helper()
	folder, err := files.OpenFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return files.New(pool, folder, testSpace)
}

func httpRequest(t *testing.T, b *browser, workspace string, size int64, content io.Reader) *http.Request {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), "POST", b.address+workspace+"/files", io.NopCloser(content))
	if err != nil {
		t.Fatal(err)
	}
	request.ContentLength = size
	return request
}

func (b *browser) upload(workspace, name, content string) api.File {
	b.t.Helper()
	request := httpRequest(b.t, b, workspace, int64(len(content)), strings.NewReader(content))
	request.Header.Set("Workbench-File-Name", url.PathEscape(name))
	reply, err := b.client.Do(request)
	if err != nil {
		b.t.Fatal(err)
	}
	defer reply.Body.Close()
	got, _ := io.ReadAll(reply.Body)
	return decode[api.File](b.t, fmt.Sprint(reply.StatusCode, " ", string(got)))
}

func messageWith(n int, text string, fileIDs ...string) string {
	body, _ := json.Marshal(map[string]any{"id": messageID(n), "text": text, "files": append([]string{}, fileIDs...)})
	return string(body)
}

// decode reads an answer that must be a success.
func decode[T any](t *testing.T, answer string) (body T) {
	t.Helper()
	if !strings.HasPrefix(answer, "20") {
		t.Fatal(answer)
	}
	if err := json.Unmarshal([]byte(answer[4:]), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

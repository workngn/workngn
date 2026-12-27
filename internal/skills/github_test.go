package skills

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const commit = "0123456789abcdef0123456789abcdef01234567"

func TestPlacesOnGitHub(t *testing.T) {
	for text, want := range map[string]place{
		"https://github.com/acme/tools":                                  {"acme", "tools", "", ""},
		" github.com/acme/tools.git ":                                    {"acme", "tools", "", ""},
		"http://www.GitHub.com/acme/tools/?tab=readme#top":               {"acme", "tools", "", ""},
		"https://github.com/acme/tools/tree/v1.2":                        {"acme", "tools", "v1.2", ""},
		"https://github.com/acme/tools/tree/main/.claude/skills/release": {"acme", "tools", "main", ".claude/skills/release"},
		"https://github.com/acme/tools/tree/main/my%20skills/a":          {"acme", "tools", "main", "my skills/a"},
		"https://github.com/acme/tools/blob/main/release/SKILL.md":       {"acme", "tools", "main", "release"},
		"https://github.com/acme/tools/blob/main/SKILL.md":               {"acme", "tools", "main", ""},
	} {
		if got, err := placeOf(text); err != nil || got != want {
			t.Errorf("%q: %+v %v", text, got, err)
		}
	}
	for _, text := range []string{
		"", "acme/tools", "https://github.com", "https://github.com/acme", "https://example.com/acme/tools", "https://github.com.example.com/acme/tools",
		"https://github.com@example.com/acme/tools", "https://me:secret@github.com/acme/tools", "https://github.com:8443/acme/tools", "ftp://github.com/acme/tools",
		"https://gist.github.com/acme/tools", "https://github.com/acme/..", "https://github.com/../tools", "https://github.com/acme/tools/issues/1",
		"https://github.com/acme/tools/tree", "https://github.com/acme/tools/blob/main/release/README.md", "https://github.com/acme/tools/tree/..",
		"https://github.com/acme/tools/tree/main/../../x", "https://github.com/acme/tools/tree/main/%2e%2e/x", "https://github.com/acme/tools/tree/a%3Fb",
		"https://github.com/acme/tools/tree/main//x", "https://github.com/ac%0d%0ame/tools", "https://github.com/acme/tools/tree/main/" + strings.Repeat("a", 300),
	} {
		if got, err := placeOf(text); !errors.Is(err, ErrGitHubAddress) {
			t.Errorf("%q: %+v %v", text, got, err)
		}
	}
}

func TestImportFromGitHub(t *testing.T) {
	t.Parallel()
	pretend := newPretend(t)
	pretend.archive = pack(
		file("README.md", "About the project"),
		file("skills/release/SKILL.md", "---\nname: release\n---\r\nWrite it.\n"),
		file("skills/release/scripts/list.sh", "git log\n"),
		file("skills/release/.git/config", "secret"),
		file("skills/release/.git/more", "secret"),
		file("skills/release/a\u202eb.md", "pretends"),
		file("skills/release/../../../up.md", "escapes"),
		file("skills/release/picture.png", "\x89PNG\x00"),
		file("skills/release/large.txt", strings.Repeat("a", fileLimit+1)),
		tar.Header{Name: top + "skills/release/link.md", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		file("skills/release-2/SKILL.md", "Another skill"),
	)
	got, err := pretend.read(t.Context(), "bo", "https://github.com/acme/tools/tree/main/skills/release")
	want := Imported{
		Folder: "release", Source: "https://github.com/acme/tools/tree/" + commit + "/skills/release",
		Files: []File{{"SKILL.md", "---\nname: release\n---\r\nWrite it.\n"}, {"scripts/list.sh", "git log\n"}},
		LeftOut: []LeftOut{
			{".git/", Hidden}, {"a\ufffdb.md", BadName}, {"../", Hidden}, {"picture.png", NotText}, {"large.txt", Large}, {"link.md", NotPlain},
		},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	if want := []string{"/repos/acme/tools/tarball/main", "/acme/tools/legacy.tar.gz/x"}; !reflect.DeepEqual(pretend.asked, want) {
		t.Errorf("asked for %q", pretend.asked)
	}

	pretend.archive = pack(file("SKILL.md", "Test it."))
	if got, err = pretend.read(t.Context(), "bo", "github.com/acme/tools"); err != nil || got.Folder != "tools" || got.Source != "https://github.com/acme/tools/tree/"+commit {
		t.Errorf("the whole project: %+v %v", got, err)
	}
}

func TestWhatGitHubMustNotDo(t *testing.T) {
	t.Parallel()
	many := make([]any, 52)
	for i := range many {
		many[i] = file(strings.Repeat("a", i+1), "")
	}
	big := make([]any, 6)
	for i := range big {
		big[i] = file(strings.Repeat("a", i+1), strings.Repeat("a", fileLimit))
	}
	pictures := make([]any, 101)
	for i := range pictures {
		pictures[i] = file(strings.Repeat("a", i+1), "\x00")
	}
	good := pack(file("SKILL.md", "Test it."))
	for name, tt := range map[string]struct {
		change func(*pretend)
		want   error
	}{
		"nothing there":      {func(p *pretend) { p.first = 404 }, ErrGitHubNotFound},
		"moved":              {func(p *pretend) { p.first = 301 }, ErrGitHubNotFound},
		"asked too often":    {func(p *pretend) { p.first = 403 }, ErrGitHubLimit},
		"broken":             {func(p *pretend) { p.first = 500 }, ErrGitHubFailed},
		"no redirect":        {func(p *pretend) { p.first = 200 }, ErrGitHubFailed},
		"another host":       {func(p *pretend) { p.location = p.stranger + "/x" }, ErrGitHubFailed},
		"back to the first":  {func(p *pretend) { p.location = p.api + "/x" }, ErrGitHubFailed},
		"not encrypted":      {func(p *pretend) { p.location = strings.Replace(p.location, "https", "http", 1) }, ErrGitHubFailed},
		"with a name":        {func(p *pretend) { p.location = "https://me@" + p.gitHub.archive + "/x" }, ErrGitHubFailed},
		"a second redirect":  {func(p *pretend) { p.second = 302 }, ErrGitHubFailed},
		"a private address":  {func(p *pretend) { p.local = p.local[:1] }, ErrGitHubFailed}, // the archive's host leads to 127.0.0.1
		"another signature":  {func(p *pretend) { p.roots = x509.NewCertPool() }, ErrGitHubFailed},
		"too slow":           {func(p *pretend) { p.limit, p.wait = 100*time.Millisecond, 5*time.Second }, ErrGitHubFailed},
		"no archive":         {func(p *pretend) { p.archive = []byte("<html>") }, ErrGitHubFailed},
		"half an archive":    {func(p *pretend) { p.archive = good[:len(good)/2] }, ErrGitHubFailed},
		"no commit":          {func(p *pretend) { p.archive = packWith("x\ny", file("SKILL.md", "a")) }, ErrGitHubFailed},
		"no SKILL.md":        {func(p *pretend) { p.archive = pack(file("skill/SKILL.md", "a")) }, ErrNoSkillThere},
		"a linked SKILL.md":  {func(p *pretend) { p.archive = pack(tar.Header{Name: top + "SKILL.md", Typeflag: tar.TypeSymlink}) }, ErrNoSkillThere},
		"too many files":     {func(p *pretend) { p.archive = pack(many...) }, ErrTooManyFiles},
		"too many pictures":  {func(p *pretend) { p.archive = pack(append(pictures, file("SKILL.md", "a"))...) }, ErrTooManyFiles},
		"too much text":      {func(p *pretend) { p.archive = pack(big...) }, ErrTooLarge},
		"a large download":   {func(p *pretend) { p.endless = true }, ErrProjectTooLarge},
		"a small, huge file": {func(p *pretend) { p.archive = pack(tar.Header{Name: top + "other/zeros", Size: unpackLimit + 1}) }, ErrProjectTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pretend := newPretend(t)
			pretend.archive = good
			tt.change(pretend)
			got, err := pretend.read(t.Context(), "bo", "github.com/acme/tools")
			if err != tt.want || !reflect.DeepEqual(got, Imported{}) { // not even wrapped, so nothing of the answer is in it
				t.Errorf("%+v %v", got, err)
			}
		})
	}
}

func TestHowOftenPeopleImport(t *testing.T) {
	t.Parallel()
	start, g := time.Now(), newGitHub()
	if err := g.begin("bo", start); err != nil {
		t.Fatal(err)
	}
	if err := g.begin("bo", start); err != ErrImportRuns {
		t.Errorf("two at once: %v", err)
	}
	if err := g.begin("ana", start); err != nil {
		t.Errorf("somebody else: %v", err)
	}
	g.end("bo")
	for range mostImports - 1 {
		if err := g.begin("bo", start); err != nil {
			t.Fatal(err)
		}
		g.end("bo")
	}
	if err := g.begin("bo", start.Add(59*time.Minute)); err != ErrTooManyImports {
		t.Errorf("the eleventh: %v", err)
	}
	if err := g.begin("bo", start.Add(time.Hour)); err != nil {
		t.Errorf("an hour later: %v", err)
	}
	if _, err := g.read(t.Context(), "cy", "https://example.com"); err != ErrGitHubAddress || g.people["cy"] != nil {
		t.Errorf("a wrong address counts: %v", err)
	}
}

// Many people import at once. Each gets their own answer, and nobody stays busy.
func TestManyImportsAtOnce(t *testing.T) {
	t.Parallel()
	pretend := newPretend(t)
	pretend.archive = pack(file("SKILL.md", "Test it."))
	var all sync.WaitGroup
	for i := range 40 {
		all.Go(func() {
			person := string(rune('a' + i%20))
			if got, err := pretend.read(t.Context(), person, "github.com/acme/tools"); err != ErrImportRuns && (err != nil || len(got.Files) != 1) {
				t.Errorf("%+v %v", got, err)
			}
		})
	}
	all.Wait()
	for person, one := range pretend.people {
		if one.busy {
			t.Errorf("%s is still busy", person)
		}
	}
}

// pretend is a gitHub that asks two servers on this computer.
type pretend struct {
	*gitHub
	first, second int
	location      string
	stranger      string // a third server. It would send the same archive
	archive       []byte
	endless       bool
	wait          time.Duration

	mu    sync.Mutex
	asked []string
}

func newPretend(t *testing.T) *pretend {
	p := &pretend{gitHub: newGitHub(), first: http.StatusFound, second: http.StatusOK}
	note := func(r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.asked = append(p.asked, r.URL.Path)
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" {
			t.Errorf("it says too much: %v", r.Header)
		}
	}
	send := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		note(r)
		w.WriteHeader(p.second)
		if p.endless { // a real archive that can't be made smaller
			packed, _ := gzip.NewWriterLevel(w, gzip.NoCompression)
			out := tar.NewWriter(packed)
			out.WriteHeader(&tar.Header{Name: top + "x", Size: unpackLimit, Mode: 0o600})
			io.CopyN(out, zeros{}, unpackLimit)
			return
		}
		w.Write(p.archive)
	})
	files, stranger := httptest.NewTLSServer(send), httptest.NewTLSServer(send)
	t.Cleanup(files.Close)
	t.Cleanup(stranger.Close)
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		note(r)
		select {
		case <-time.After(p.wait):
		case <-r.Context().Done():
		}
		w.Header().Set("Location", p.location)
		w.WriteHeader(p.first)
	}))
	t.Cleanup(api.Close)
	host := func(s *httptest.Server) string { return s.Listener.Addr().String() }
	p.api, p.gitHub.archive = api.URL, host(files)
	p.location, p.stranger = files.URL+"/acme/tools/legacy.tar.gz/x", stranger.URL
	p.local = []netip.AddrPort{netip.MustParseAddrPort(host(api)), netip.MustParseAddrPort(host(files)), netip.MustParseAddrPort(host(stranger))}
	p.roots = x509.NewCertPool()
	p.roots.AddCert(api.Certificate()) // all use the same one
	return p
}

type zeros struct{}

func (zeros) Read(into []byte) (int, error) { clear(into); return len(into), nil }

const top = "acme-tools-0123456/" // the folder that GitHub puts around everything

type packed struct{ name, text string }

func file(name, text string) packed { return packed{top + name, text} }

func pack(entries ...any) []byte { return packWith(commit, entries...) }

// packWith makes an archive like Git does. A header without a text is written as it is, with zeros in it.
func packWith(comment string, entries ...any) []byte {
	var archive bytes.Buffer
	small := gzip.NewWriter(&archive)
	out := tar.NewWriter(small)
	out.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": comment}})
	out.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: top, Mode: 0o755})
	for _, entry := range entries {
		switch entry := entry.(type) {
		case packed:
			out.WriteHeader(&tar.Header{Name: entry.name, Size: int64(len(entry.text)), Mode: 0o755})
			io.WriteString(out, entry.text)
		case tar.Header:
			out.WriteHeader(&entry)
			io.CopyN(out, zeros{}, entry.Size)
		}
	}
	out.Close()
	small.Close()
	return archive.Bytes()
}

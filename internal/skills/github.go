package skills

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"workbench/internal/addresses"
)

// Here a person makes the server fetch something from outside. So it never opens what they typed. It
// takes the names out of it, and builds an address of its own.

const (
	fetchLimit    = 20 * time.Second // for everything together
	dialLimit     = 10 * time.Second
	downloadLimit = 20 << 20  // bytes, as they arrive
	unpackLimit   = 100 << 20 // bytes. A small archive can hold very much
	mostImports   = 10        // an hour, for each person. GitHub allows a server 60 without signing in
	mostLeftOut   = 100
)

var (
	ErrGitHubAddress   = errors.New("this isn't the address of a project on GitHub")
	ErrGitHubNotFound  = errors.New("GitHub has nothing public at this address")
	ErrGitHubLimit     = errors.New("GitHub accepts no more requests from this server for now")
	ErrGitHubFailed    = errors.New("GitHub can't be reached, or its answer makes no sense")
	ErrProjectTooLarge = errors.New("the project is too large to import from")
	ErrNoSkillThere    = errors.New("this folder has no SKILL.md")
	ErrImportRuns      = errors.New("this person already imports something")
	ErrTooManyImports  = errors.New("this person imported too often")
)

// Imported is what a folder on GitHub holds. Nothing of it is saved.
type Imported struct {
	Folder  string // its last name
	Source  string // its address with the exact commit
	Files   []File // SKILL.md too
	LeftOut []LeftOut
}

// LeftOut is a file or a hidden folder that a skill can't have.
type LeftOut struct {
	Path string
	Why  Reason
}

type Reason string

const (
	Hidden   Reason = "hidden"
	BadName  Reason = "name"
	Large    Reason = "large"
	NotText  Reason = "not_text"
	NotPlain Reason = "not_plain" // such as a link to another file
)

// gitHub asks GitHub. It knows no key, so it can only see what is public.
type gitHub struct {
	api     string // the start of our own address
	archive string // the only host that a redirect may lead to
	limit   time.Duration

	// Only tests set these: who may sign certificates, and where the pretend GitHub is.
	roots *x509.CertPool
	local []netip.AddrPort

	mu     sync.Mutex
	people map[string]*importer
}

type importer struct {
	busy  bool
	times []time.Time // of the last hour
}

func newGitHub() *gitHub {
	return &gitHub{
		api: "https://api.github.com",
		// GitHub's documentation doesn't name this host. Its answer did, on 2026-12-25.
		archive: "codeload.github.com",
		limit:   fetchLimit, people: map[string]*importer{},
	}
}

// FromGitHub reads the folder of a public project, for the person to look at. It saves nothing.
func (s *Service) FromGitHub(ctx context.Context, personID, address string) (Imported, error) {
	return s.github.read(ctx, personID, address)
}

func (g *gitHub) read(ctx context.Context, personID, address string) (Imported, error) {
	place, err := placeOf(address)
	if err != nil {
		return Imported{}, err
	}
	if err := g.begin(personID, time.Now()); err != nil {
		return Imported{}, err
	}
	defer g.end(personID)
	ctx, cancel := context.WithTimeout(ctx, g.limit)
	defer cancel()
	body, err := g.fetch(ctx, place)
	if err != nil {
		return Imported{}, err
	}
	defer body.Close()
	return unpack(body, place)
}

// begin counts an import, also if it fails later.
func (g *gitHub) begin(personID string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, one := range g.people {
		one.times = slices.DeleteFunc(one.times, func(at time.Time) bool { return now.Sub(at) >= time.Hour })
		if !one.busy && len(one.times) == 0 {
			delete(g.people, id)
		}
	}
	one := g.people[personID]
	if one == nil {
		one = &importer{}
		g.people[personID] = one
	}
	if one.busy {
		return ErrImportRuns
	}
	if len(one.times) >= mostImports {
		return ErrTooManyImports
	}
	one.busy, one.times = true, append(one.times, now)
	return nil
}

func (g *gitHub) end(personID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.people[personID].busy = false
}

// place is a folder in a project. Without a branch it's the project's usual one.
type place struct{ owner, project, branch, folder string }

var (
	goodOwner   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)
	goodProject = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	goodBranch  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`) // also a tag or a commit
	goodFolder  = regexp.MustCompile(`^[A-Za-z0-9 ._+@()-]+$`)             // it may be hidden, such as .claude
)

// placeOf understands the addresses that a browser shows for a project, a folder or a SKILL.md. A branch
// with a slash in its name can't be told apart from a folder, so it doesn't work.
func placeOf(text string) (place, error) {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	address, err := url.Parse(text)
	if err != nil || len(text) > sourceLimit || address.User != nil || (address.Scheme != "https" && address.Scheme != "http") ||
		!slices.Contains([]string{"github.com", "www.github.com"}, strings.ToLower(address.Host)) {
		return place{}, ErrGitHubAddress
	}
	parts := strings.Split(strings.Trim(address.Path, "/"), "/")
	if len(parts) < 2 {
		return place{}, ErrGitHubAddress
	}
	found := place{owner: parts[0], project: strings.TrimSuffix(parts[1], ".git")}
	if !goodOwner.MatchString(found.owner) || !goodProject.MatchString(found.project) || strings.Trim(found.project, ".") == "" {
		return place{}, ErrGitHubAddress
	}
	if len(parts) == 2 {
		return found, nil
	}
	folder := parts[min(4, len(parts)):]
	if parts[2] == "blob" && len(folder) > 0 && folder[len(folder)-1] == "SKILL.md" {
		folder = folder[:len(folder)-1]
	} else if parts[2] != "tree" {
		return place{}, ErrGitHubAddress
	}
	if len(parts) < 4 || !goodBranch.MatchString(parts[3]) || strings.Contains(parts[3], "..") ||
		slices.ContainsFunc(folder, func(part string) bool { return !goodFolder.MatchString(part) || part == "." || part == ".." }) {
		return place{}, ErrGitHubAddress
	}
	found.branch, found.folder = parts[3], strings.Join(folder, "/")
	return found, nil
}

// fetch asks for the project's archive, and follows the one redirect that GitHub answers with.
func (g *gitHub) fetch(ctx context.Context, from place) (io.ReadCloser, error) {
	address := g.api + "/repos/" + from.owner + "/" + from.project + "/tarball"
	if from.branch != "" {
		address += "/" + from.branch
	}
	client := g.client()
	reply, err := get(ctx, client, address)
	if err != nil {
		return nil, err
	}
	reply.Body.Close()
	switch reply.StatusCode {
	case http.StatusFound, http.StatusTemporaryRedirect:
	case http.StatusOK:
		return nil, ErrGitHubFailed
	default:
		return nil, refused(reply.StatusCode)
	}
	next, err := url.Parse(reply.Header.Get("Location"))
	if err != nil || next.Scheme != "https" || next.Host != g.archive || next.User != nil {
		return nil, ErrGitHubFailed
	}
	if reply, err = get(ctx, client, next.String()); err != nil {
		return nil, err
	}
	if reply.StatusCode != http.StatusOK {
		reply.Body.Close()
		return nil, refused(reply.StatusCode)
	}
	return reply.Body, nil
}

func get(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrGitHubFailed
	}
	reply, err := client.Do(request)
	if err != nil {
		return nil, ErrGitHubFailed
	}
	return reply, nil
}

// refused keeps nothing of what the other side said.
func refused(status int) error {
	switch status {
	case http.StatusNotFound, http.StatusMovedPermanently, http.StatusUnavailableForLegalReasons:
		return ErrGitHubNotFound // private ones look the same, and a renamed project has moved
	case http.StatusForbidden, http.StatusTooManyRequests:
		return ErrGitHubLimit
	}
	return ErrGitHubFailed
}

func (g *gitHub) client() *http.Client {
	dialer := &net.Dialer{
		Timeout: dialLimit,
		// Go calls this with the address it is about to connect to, after looking up the name.
		Control: func(_, address string, _ syscall.RawConn) error {
			target, err := netip.ParseAddrPort(address)
			if err != nil || !addresses.Allowed(target, true, g.local) {
				return ErrGitHubFailed
			}
			return nil
		},
	}
	return &http.Client{
		Transport: &http.Transport{ // without Proxy, because the check would then see the proxy's address
			DialContext:            dialer.DialContext,
			TLSClientConfig:        &tls.Config{RootCAs: g.roots},
			TLSHandshakeTimeout:    dialLimit,
			MaxResponseHeaderBytes: 64 << 10,
			DisableKeepAlives:      true,
			DisableCompression:     true, // we unpack it ourselves, and count
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// capped fails once more bytes come than are allowed.
type capped struct {
	from io.Reader
	left int64
}

func (c *capped) Read(into []byte) (int, error) {
	count, err := c.from.Read(into)
	if c.left -= int64(count); c.left < 0 {
		return 0, ErrProjectTooLarge
	}
	return count, err
}

var goodCommit = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// unpack reads the archive once, from its start to its end, and keeps only the files of one folder. It
// writes nothing to the disk.
func unpack(archive io.Reader, from place) (Imported, error) {
	problem := func(err error) (Imported, error) {
		if errors.Is(err, ErrProjectTooLarge) {
			return Imported{}, ErrProjectTooLarge
		}
		return Imported{}, ErrGitHubFailed
	}
	plain, err := gzip.NewReader(&capped{archive, downloadLimit})
	if err != nil {
		return problem(err)
	}
	entries := tar.NewReader(&capped{plain, unpackLimit})
	found := Imported{Folder: from.project}
	if from.folder != "" {
		found.Folder = from.folder[strings.LastIndex(from.folder, "/")+1:]
	}
	commit, size, main := "", 0, false
	leftOut := map[string]bool{}
	for {
		entry, err := entries.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return problem(err)
		}
		if entry.Typeflag == tar.TypeXGlobalHeader { // Git writes the commit there
			commit = entry.PAXRecords["comment"]
			continue
		}
		_, path, _ := strings.Cut(entry.Name, "/") // everything is in one folder with a name from GitHub
		if from.folder != "" {
			inside := false
			if path, inside = strings.CutPrefix(path, from.folder+"/"); !inside {
				continue
			}
		}
		if path == "" || entry.Typeflag == tar.TypeDir {
			continue
		}
		path, why := unusable(path, entry)
		text := ""
		if why == "" {
			content, err := io.ReadAll(entries)
			if err != nil {
				return problem(err)
			}
			var ok bool
			if text, ok = cleanText(string(content)); !ok {
				why = NotText
			}
		}
		if why != "" {
			if path == "SKILL.md" && (why == Large || why == NotText) {
				return Imported{}, FileError{path, ErrInvalidFile}
			}
			if !leftOut[path] {
				leftOut[path] = true
				found.LeftOut = append(found.LeftOut, LeftOut{shown(path), why})
			}
			if len(leftOut) > mostLeftOut {
				return Imported{}, ErrTooManyFiles
			}
			continue
		}
		main = main || path == "SKILL.md"
		found.Files = append(found.Files, File{path, text})
		if size += len(text); size > versionLimit {
			return Imported{}, ErrTooLarge
		}
		if len(found.Files) > mostFiles+1 { // and SKILL.md
			return Imported{}, ErrTooManyFiles
		}
	}
	if !goodCommit.MatchString(commit) {
		return Imported{}, ErrGitHubFailed
	}
	if !main {
		return Imported{}, ErrNoSkillThere
	}
	source := &url.URL{Scheme: "https", Host: "github.com", Path: "/" + from.owner + "/" + from.project + "/tree/" + commit}
	if from.folder != "" {
		source.Path += "/" + from.folder
	}
	if found.Source = source.String(); len(found.Source) > sourceLimit {
		return Imported{}, ErrGitHubAddress
	}
	return found, nil
}

// unusable says why a skill can't have a file. All files of a hidden folder count as one.
func unusable(path string, entry *tar.Header) (string, Reason) {
	parts := strings.Split(path, "/")
	if hidden := slices.IndexFunc(parts, func(part string) bool { return strings.HasPrefix(part, ".") }); hidden >= 0 {
		folder := strings.Join(parts[:hidden+1], "/")
		if hidden < len(parts)-1 {
			folder += "/"
		}
		return folder, Hidden
	}
	switch {
	case len(path) > pathLimit || slices.ContainsFunc(parts, func(part string) bool { return !goodPart.MatchString(part) }):
		return path, BadName
	case entry.Typeflag != tar.TypeReg:
		return path, NotPlain
	case entry.Size > fileLimit:
		return path, Large
	}
	return path, ""
}

// shown makes a name safe to show. Somebody else chose it, and signs that can't be seen could pretend something.
func shown(path string) string {
	letters := []rune(path)
	if len(letters) > pathLimit {
		letters = append(letters[:pathLimit], '…')
	}
	for i, letter := range letters {
		if !unicode.IsPrint(letter) {
			letters[i] = unicode.ReplacementChar
		}
	}
	return string(letters)
}

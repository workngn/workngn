//go:build !windows

package runner

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// rules runs the command and gives one answer after the other. It returns what was shown.
func (w *session) rules(change bool, answers ...string) (string, error) {
	w.t.Helper()
	return w.asks(func() error { return w.runner.Rules(w.t.Context(), "app", change) }, answers...)
}

func (w *session) asks(command func() error, answers ...string) (string, error) {
	w.t.Helper()
	in, keyboard := io.Pipe()
	defer keyboard.Close()
	w.runner.in = in
	before := w.text()
	done := make(chan error, 1)
	go func() { done <- command() }()
	asked := func() int {
		return strings.Count(w.text()[len(before):], "\n> ") + strings.Count(w.text()[len(before):], yesPrompt)
	}
	given := 0
	for start := time.Now(); time.Since(start) < patient; time.Sleep(time.Millisecond) {
		select {
		case err := <-done:
			if given < len(answers) {
				w.t.Errorf("only %d of %d answers were needed", given, len(answers))
			}
			return w.text()[len(before):], err
		default:
		}
		if asked() > given {
			if given == len(answers) {
				w.t.Fatalf("it asks for more: %s", w.text()[len(before):])
			}
			io.WriteString(keyboard, answers[given]+"\n")
			given++
		}
	}
	w.t.Fatal("it neither asks nor ends")
	return "", nil
}

func (w *session) saved() *rules {
	w.t.Helper()
	got, err := w.runner.rulesFor(appID)
	if err != nil {
		w.t.Fatal(err)
	}
	return got
}

// write makes a file, and the folders above it.
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// withRules is a computer with an approved project that has two branches.
func withRules(t *testing.T) (w *session, project string) {
	t.Helper()
	w, project = withFolders(t)
	w.runner.find = func(string) (string, error) { return "", os.ErrNotExist } // no tools of the real computer
	write(t, filepath.Join(project, ".git/refs/heads/main"), "1\n")
	write(t, filepath.Join(project, ".git/packed-refs"), "# pack-refs\n1234 refs/heads/work/new\n")
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	return w, project
}

func TestChoosingRules(t *testing.T) {
	t.Parallel()
	w, _ := withRules(t)
	library := filepath.Join(w.runner.home, "handbook")
	write(t, filepath.Join(library, "x"), "")
	requests := len(w.server.folders())
	shown, err := w.rules(false)
	if err != nil || w.saved() != nil || !strings.Contains(shown, "rules APP --change") {
		t.Fatalf("%v %s", err, shown)
	}
	long := "make ready && echo " + strings.Repeat("x", 300)
	all := []string{"work/new", long, "go test *, go vet *", "~/handbook", "Example.com, *.example.org"}
	if shown, err = w.rules(true, append(all, "yes", "yes", "no")...); err == nil || w.saved() != nil {
		t.Fatalf("a no counts: %v", err)
	}
	for _, note := range []string{
		"Even without any, it can create, move and remove files in its copy, and Codex can run any command in its sandbox.",
		"New rules count when a run starts, or goes on after a question. “Show changes” counts at once, also for a run that works now.",
	} {
		if !strings.Contains(shown, note) {
			t.Errorf("missing before saving: %s", note)
		}
	}
	for _, text := range []string{long, library, "*.example.org", "with all your rights", "can start any other", "a way out", "everyone who can see the ticket", "sends to Anthropic", "Show changes         yes", "keeps it for 90 days", "Approve on the page  yes", "allow commands in your name"} {
		if !strings.Contains(shown, text) {
			t.Errorf("no %q before the yes in %s", text, shown)
		}
	}
	if _, err = w.rules(true, append(all, "Yes", "", "yes")...); err != nil {
		t.Fatal(err)
	}
	got := w.saved()
	if got == nil || got.From != "work/new" || got.Prepare != long || !slices.Equal(got.Commands, []string{"go test *", "go vet *"}) ||
		!slices.Equal(got.Read, []string{library}) || !slices.Equal(got.Websites, []string{"example.com", "*.example.org"}) || !got.Show || got.Approve {
		t.Fatalf("%+v", got)
	}
	// Enter keeps, and a dash takes away. Without websites, nobody has to read about them.
	if shown, err = w.rules(true, "", "-", "", "", "-", "", "", "yes"); err != nil || strings.Contains(shown, "a way out") {
		t.Fatalf("%v %s", err, shown)
	}
	if got = w.saved(); got.From != "work/new" || got.Prepare != "" || len(got.Commands) != 2 || len(got.Read) != 1 || len(got.Websites) != 0 || !got.Show {
		t.Fatalf("%+v", got)
	}
	if shown, err = w.rules(true, "", "", "", "", "", "perhaps", "no", "", "yes"); err != nil || w.saved().Show || strings.Contains(shown, "90 days") {
		t.Fatalf("%v %s", err, shown)
	}
	// The server hears nothing of all this, also not when it gets the list of folders again.
	if err := w.runner.Folders(t.Context()); err != nil {
		t.Fatal(err)
	}
	if sent := w.server.folders(); len(sent) != requests || sent[0].Name != "web-app" {
		t.Errorf("%+v", sent)
	}
}

func TestRulesThatAreRefused(t *testing.T) {
	t.Parallel()
	w, project := withRules(t)
	home := w.runner.home
	for _, folder := range []string{".ssh", ".aws/deep", "Library/Keychains", ".config/other", "workbench-runs/APP-1-1", "fine", "odd(1)"} {
		if err := os.MkdirAll(filepath.Join(home, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(home, "innocent")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, "file"), "")
	settings, err := filepath.EvalSymlinks(w.runner.store.folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"~", "/", filepath.Dir(home), "~/.ssh", "~/.aws/deep", "~/Library", "~/Library/Keychains", "~/.config/other", "~/innocent", settings, filepath.Dir(settings),
		project, filepath.Join(project, ".git"), filepath.Dir(project), "~/workbench-runs", "~/workbench-runs/APP-1-1", "~/nowhere", "~/file", "~/odd(1)", "fine", "~someone"} {
		if real, err := w.runner.mayRead(folder, project); err == nil {
			t.Errorf("%s may be read as %s", folder, real)
		}
	}
	if real, err := w.runner.mayRead("~/fine", project); err != nil || real != filepath.Join(home, "fine") {
		t.Errorf("%q %v", real, err)
	}
	for _, command := range []string{"*", " *", "g* test", "**", "go test) Read(//Users", "go test; curl x", "go test && x", "a | b", "$(x)", "`x`", "go\ttest", "go \u202etset", strings.Repeat("x", 300)} {
		if goodCommand(command) == nil {
			t.Errorf("the command %q is permitted", command)
		}
	}
	for _, website := range []string{"*", "*.com", "com", "localhost", "127.0.0.1", "https://example.com", "example.com/x", "example.com:80", "a b.com", "*.*.com"} {
		if goodWebsite(website) == nil {
			t.Errorf("the website %q is open", website)
		}
	}
	for _, name := range []string{"agent/APP-1-1", "Agent/APP-1-2"} {
		write(t, filepath.Join(project, ".git/refs/heads", name), "1\n")
	}
	for _, branch := range []string{"agent/APP-1-1", "Agent/APP-1-2", "AGENT/APP-1-1", "nowhere", "--upload-pack=x", "../../HEAD", "main\n", "refs/heads/main", "/main", "work"} {
		if goodBranch(project, branch) == nil {
			t.Errorf("the branch %q is fine", branch)
		}
	}
	// A mistake is asked again. After three, nothing is changed.
	if shown, err := w.rules(true, "nowhere", "main", "", "go test *", "", "", "", "", "yes"); err != nil || !strings.Contains(shown, "no branch") || w.saved().From != "main" {
		t.Errorf("%v %s", err, shown)
	}
	if _, err := w.rules(true, "a1", "a2", "a3"); err == nil || w.saved().From != "main" {
		t.Error("it goes on after three mistakes")
	}
}

// The rules belong to one yes for one folder.
func TestRulesEndWithTheFolder(t *testing.T) {
	t.Parallel()
	w, project := withRules(t)
	choose := func() {
		t.Helper()
		if _, err := w.rules(true, "main", "", "go test *", "", "", "", "", "yes"); err != nil {
			t.Fatal(err)
		}
	}
	choose()
	if err := w.allow("APP", project, "yes"); err != nil || w.saved() == nil {
		t.Errorf("the same folder again: %v", err)
	}
	other := gitProject(t, filepath.Join(w.runner.home, "code", "other"))
	if err := w.allow("APP", other, "yes"); err != nil || w.saved() != nil {
		t.Errorf("another folder has the old rules: %v", err)
	}
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	choose()
	if err := w.runner.Forbid(t.Context(), "APP"); err != nil {
		t.Fatal(err)
	}
	if err := w.allow("APP", project, "yes"); err != nil || w.saved() != nil {
		t.Errorf("the rules came back: %v", err)
	}
	if err := os.Rename(project, project+"-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.rules(false); err == nil {
		t.Error("rules for a folder that has moved")
	}
}

// A folder can disappear or become a link after the yes. Then the agent can't read it, and that is all.
func TestAFolderToReadThatChanged(t *testing.T) {
	t.Parallel()
	w, _ := withRules(t)
	library, keys := filepath.Join(w.runner.home, "handbook"), filepath.Join(w.runner.home, ".ssh")
	write(t, filepath.Join(library, "x"), "")
	write(t, filepath.Join(keys, "id"), "")
	if _, err := w.rules(true, "main", "", "", "~/handbook", "", "", "", "yes"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(library); err != nil {
		t.Fatal(err)
	}
	if got := w.saved(); len(got.Read) != 0 {
		t.Errorf("gone: %q", got.Read)
	}
	if err := os.Symlink(keys, library); err != nil {
		t.Fatal(err)
	}
	if got := w.saved(); len(got.Read) != 0 {
		t.Errorf("a link to keys: %q", got.Read)
	}
}

// Old versions of tools disappear all the time. That mustn't block a change of the other rules.
func TestChangingRulesAfterAFolderIsGone(t *testing.T) {
	t.Parallel()
	w, _ := withRules(t)
	old, handbook := filepath.Join(w.runner.home, "node20"), filepath.Join(w.runner.home, "handbook")
	write(t, filepath.Join(old, "x"), "")
	write(t, filepath.Join(handbook, "x"), "")
	if _, err := w.rules(true, "main", "", "npm test *", "~/node20, ~/handbook", "", "", "", "yes"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(old); err != nil {
		t.Fatal(err)
	}
	shown, err := w.rules(true, "work/new", "", "", "", "", "", "", "yes")
	if err != nil || !strings.Contains(shown, "can't read "+old) {
		t.Fatalf("%v %s", err, shown)
	}
	if got := w.saved(); got.From != "work/new" || !slices.Equal(got.Commands, []string{"npm test *"}) || !slices.Equal(got.Read, []string{handbook}) {
		t.Errorf("%+v", got)
	}
}

// Some tools keep keys next to things that an agent needs, such as downloaded packages.
func TestKeysOfToolsStayClosed(t *testing.T) {
	t.Parallel()
	w, project := withRules(t)
	for _, file := range []string{".cargo/credentials.toml", ".m2/settings.xml", ".gradle/gradle.properties", ".codex/auth.json", ".local/share/keyrings/login.keyring", ".mozilla/firefox/x/logins.json",
		"Library/Application Support/Google/Chrome/Default/Cookies", "Library/Application Support/Firefox/Profiles/x/logins.json"} {
		write(t, filepath.Join(w.runner.home, file), "secret")
		if real, err := w.runner.mayRead("~/"+filepath.Dir(file), project); err == nil {
			t.Errorf("open: %s", real)
		}
	}
	for _, folder := range []string{".cargo/registry", ".cargo/bin", ".m2/repository", ".gradle/caches", ".local/toolchains"} {
		write(t, filepath.Join(w.runner.home, folder, "x"), "")
		if _, err := w.runner.mayRead("~/"+folder, project); err != nil {
			t.Errorf("closed: %s: %v", folder, err)
		}
	}
}

func TestSuggestions(t *testing.T) {
	t.Parallel()
	w, project := withRules(t)
	home := w.runner.home
	tools := filepath.Join(home, "tools")
	for _, path := range []string{"tools/go/bin/go", "tools/go/VERSION", "tools/node/bin/node", "tools/node/include/node/node.h", "go/pkg/mod/x", "bin/go"} {
		write(t, filepath.Join(home, path), "")
	}
	at := map[string]string{"go": tools + "/go/bin/go", "node": tools + "/node/bin/node"}
	w.runner.find = func(name string) (string, error) { return at[name], nil }
	suggest := func() *rules { return w.runner.suggest(project) }
	if got := suggest(); got.Prepare != "" || len(got.Commands)+len(got.Read)+len(got.Websites) != 0 || got.From != "main" {
		t.Errorf("an unknown project: %+v", got)
	}
	write(t, project+"/go.mod", "module x\n")
	if got := suggest(); !slices.Equal(got.Commands, []string{"go test *"}) || !slices.Equal(got.Read, []string{tools + "/go", home + "/go/pkg/mod"}) || got.Prepare != "" {
		t.Errorf("Go: %+v", got)
	}
	at["go"] = home + "/bin/go" // its folder would be the whole home folder
	if got := suggest(); !slices.Equal(got.Read, []string{home + "/go/pkg/mod"}) {
		t.Errorf("Go in ~/bin: %+v", got)
	}
	os.Remove(project + "/go.mod")
	write(t, project+"/.git/refs/heads/agent/APP-1-1", "1\n")
	write(t, project+"/.git/HEAD", "ref: refs/heads/agent/APP-1-1\n")
	if got := suggest(); got.From != "" {
		t.Errorf("it suggests an agent's branch: %+v", got)
	}
	write(t, project+"/.git/HEAD", "ref: refs/heads/main\n")
	write(t, project+"/package.json", `{"scripts": {"build": "x"}}`)
	if got := suggest(); len(got.Commands) != 0 {
		t.Errorf("no test script: %+v", got)
	}
	write(t, project+"/package.json", `{"scripts": {"test": "vitest"}}`)
	for lock, want := range map[string][2]string{"": {"npm test *", ""}, "package-lock.json": {"npm test *", "npm ci"}, "yarn.lock": {"yarn test *", "yarn install"}, "pnpm-lock.yaml": {"pnpm test *", "pnpm install"}} {
		if lock != "" {
			write(t, filepath.Join(project, lock), "")
		}
		if got := suggest(); !slices.Equal(got.Commands, []string{want[0]}) || got.Prepare != want[1] || !slices.Equal(got.Read, []string{tools + "/node"}) {
			t.Errorf("%q: %+v", lock, got)
		}
		os.Remove(filepath.Join(project, lock))
	}
	// Showing a suggestion doesn't switch it on. Enter takes it over, but only a yes saves it.
	shown, err := w.rules(false)
	if err != nil || !strings.Contains(shown, "npm test *") || w.saved() != nil {
		t.Errorf("%v %s", err, shown)
	}
	if _, err := w.rules(true, "", "", "", "", "", "", "", "yes"); err != nil || !slices.Equal(w.saved().Commands, []string{"npm test *"}) {
		t.Errorf("%v %+v", err, w.saved())
	}
}

// No sandbox on a Mac can close this, so whoever allows commands must know it, for every coding tool.
func TestTheRulesWarnOfStartSettings(t *testing.T) {
	const warning = "can also read the start settings (environment variables) of your other programs"
	if text := (rules{Commands: []string{"go test *"}}).risks(); !strings.Contains(text, warning) {
		t.Errorf("%s", text)
	}
	if text := (rules{}).risks(); strings.Contains(text, warning) {
		t.Error("without commands, there is nothing to warn of")
	}
}

// OpenCode's weak points stand in the question, see also TestAllowingOpenCode.
func TestTheRulesWarnOfOpenCode(t *testing.T) {
	text := rules{OpenCode: true}.risks()
	for _, needed := range []string{"every program that listens on this computer", "change what OpenCode remembers", "less tightly than Claude Code"} {
		if !strings.Contains(text, needed) {
			t.Errorf("%q isn't in %s", needed, text)
		}
	}
	off := rules{}
	if strings.Contains(off.risks(), "OpenCode") || slices.ContainsFunc(off.lines(""), func(one ruleLine) bool { return one.Label == "OpenCode" }) {
		t.Error("it's off, and not offered yet")
	}
}

func TestTurningOffShowChanges(t *testing.T) {
	text := (rules{Show: false}).risks()
	if !strings.Contains(text, "“Show changes” counts at once, also for a run that works now") {
		t.Errorf("no warning before turning off Show changes: %s", text)
	}
}

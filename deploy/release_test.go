package deploy

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// releaseSteps runs .github/release.sh in a project of its own, with a gh and a skopeo that only write down what they
// were asked.
type releaseSteps struct {
	t      *testing.T
	folder string
	files  string
}

func newReleaseSteps(t *testing.T) *releaseSteps {
	for _, program := range []string{"git", "bash", "jq", "shasum"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip(err)
		}
	}
	s := &releaseSteps{t: t, folder: t.TempDir()}
	s.files = filepath.Join(s.folder, "files")
	s.write("bin/gh", `#!/bin/bash
echo "gh $*" >>"$ASKED"
case "$1 $2" in
"release list") echo "$DRAFTS" ;;
"release view") echo "${IS_DRAFT:-false}" ;;
"api repos/workngn/workngn/releases/tags/"*) echo "${RELEASED:-gh: Not Found (HTTP 404)}"; [ "$RELEASED" = false ] ;;
"release create") while [ $# -gt 0 ]; do [ "$1" != --notes-file ] || cat "$2" >>"$ASKED"; shift; done ;;
"api repos/workngn/workngn/commits/$(git rev-parse v0.1.0^{commit})/check-runs?"*) echo "${CHECK-success}" ;;
"api repos/workngn/workngn/actions/workflows/nightly.yml/runs?head_sha=$(git rev-parse v0.1.0^{commit})&"*)
	case "$2" in *status=success*) only='select(.conclusion == "success")' ;; *) only=. ;; esac
	jq -nc "{workflow_runs: [$NIGHT | $only]}" ;;
"api repos/workngn/workngn/actions/runs/7/jobs?"*) echo "{\"jobs\":[$JOBS]}" ;;
"api repos/workngn/workngn/collaborators/owner/permission") echo '{"permission":"admin"}' ;;
"api repos/workngn/workngn/collaborators/"*) echo '{"permission":"write"}' ;;
"release download") cp "$RELEASE"/SHA256SUMS "$RELEASE"/workngn-image-* "$5" ;;
esac
`)
	s.write("bin/skopeo", `#!/bin/bash
echo "skopeo $*" >>"$ASKED"
case "$1" in
login) cat >/dev/null ;;
list-tags) [ -z "$REGISTRY_SAYS" ] || { echo "$REGISTRY_SAYS" >&2; exit 1; }; echo "{\"Tags\":[$TAGS]}" ;;
inspect) printf other ;;
esac
`)
	git := func(args ...string) {
		command := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...)
		command.Dir = s.folder
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "one")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("tag", "-a", "v0.1.0", "-m", "x")
	git("tag", "v0.1.0-rc.1")
	git("commit", "-q", "--allow-empty", "-m", "not on main")
	git("tag", "v0.2.0")

	names := []string{"compose.yaml", "workngn-0.1.0.tar.gz", "workngn-server-0.1.0-linux-amd64.tar.gz", "workngn-server-0.1.0-linux-arm64.tar.gz"}
	for _, system := range []string{"linux-amd64", "linux-arm64", "macos-amd64", "macos-arm64"} {
		names = append(names, "workngn-runner-0.1.0-"+system+".tar.gz")
	}
	for _, name := range names {
		s.write("files/"+name, name)
	}
	for _, name := range []string{"Workngn-0.1.0-apple-unsigned.dmg", "Workngn-0.1.0-intel-unsigned.dmg", "Workngn_0.1.0_amd64.deb", "Workngn_0.1.0_arm64.deb"} {
		s.write("apps/"+name, name)
	}
	s.write("files/NOTES.md", "---\ndate: 2027-01-01\nsummary: Internal.\n---\n\n## Get it\n\nHere.\n")
	s.write("index.json", `{"manifests":[{"digest":"sha256:abc"}]}`)
	if out, err := exec.Command("tar", "-cf", filepath.Join(s.files, "workngn-image-0.1.0.oci.tar"), "-C", s.folder, "index.json").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	s.sums()
	return s
}

func (s *releaseSteps) write(name, text string) {
	s.t.Helper()
	path := filepath.Join(s.folder, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

func (s *releaseSteps) sums() {
	all, _ := os.ReadDir(s.files)
	var text strings.Builder
	for _, file := range all {
		if content, _ := os.ReadFile(filepath.Join(s.files, file.Name())); file.Name() != "SHA256SUMS" {
			fmt.Fprintf(&text, "%x  %s\n", sha256.Sum256(content), file.Name())
		}
	}
	s.write("files/SHA256SUMS", text.String())
}

// rename makes the files of 0.1.0 those of a trial.
func (s *releaseSteps) rename(version string) {
	s.t.Helper()
	for _, folder := range []string{"files", "apps"} {
		all, _ := os.ReadDir(filepath.Join(s.folder, folder))
		for _, file := range all {
			old := filepath.Join(s.folder, folder, file.Name())
			if err := os.Rename(old, filepath.Join(s.folder, folder, strings.Replace(file.Name(), "0.1.0", version, 1))); err != nil {
				s.t.Fatal(err)
			}
		}
	}
	s.sums()
}

// together puts the apps to the other files, as the job before the draft does.
func (s *releaseSteps) together() {
	s.t.Helper()
	if said, _, ok := s.run(nil, "together", "v0.1.0", s.files, filepath.Join(s.folder, "apps")); !ok {
		s.t.Fatal(said)
	}
}

// run gives what the step said, what it asked GitHub and the registry, and whether it went well.
func (s *releaseSteps) run(settings []string, args ...string) (said, asked string, ok bool) {
	script, _ := filepath.Abs("../.github/release.sh")
	record := filepath.Join(s.t.TempDir(), "asked")
	command := exec.Command("bash", append([]string{script}, args...)...)
	command.Dir = s.folder
	command.Env = append(os.Environ(), "PATH="+filepath.Join(s.folder, "bin")+":"+os.Getenv("PATH"), "ASKED="+record, "RELEASE="+s.files,
		"GITHUB_REPOSITORY=workngn/workngn", "GITHUB_SHA=unused", "JOBS=", `NIGHT={"event":"schedule","conclusion":"success"}`, "GITHUB_ACTOR=owner", "GH_TOKEN=pretend-token", "GITHUB_ACTIONS=", "DRAFTS=", "TAGS=", "REGISTRY_SAYS=", "SIGN_MAC=", "GITHUB_OUTPUT=", "GITHUB_STEP_SUMMARY=")
	command.Env = append(command.Env, settings...)
	out, err := command.CombinedOutput()
	was, _ := os.ReadFile(record)
	return string(out), string(was), err == nil
}

func TestReleaseRefusesWrongTags(t *testing.T) {
	s := newReleaseSteps(t)
	for tag, want := range map[string]string{
		"v0.1.0": "", "v0.1": "must look like v0.1.0", "0.1.0": "must look like", "v01.1.0": "must look like", "v0.1.0-beta": "must look like",
		"v0.1.0-rc.1": "", "v0.1.0-rc.0": "must look like", "v0.1.0-rc.1.2": "must look like",
		"v0.1.0;id": "must look like", "": "must look like", "v0.2.0": "isn't on main", "v0.3.0": "there is no tag",
	} {
		if said, _, ok := s.run(nil, "check", tag); ok != (want == "") || !strings.Contains(said, want) {
			t.Errorf("%q: %v %s", tag, ok, said)
		}
	}
	for result, want := range map[string]string{"failure": "isn't green", "cancelled": "isn't green", "still running": "isn't green", "": "isn't green", "missing": "--ref v0.1.0"} {
		if said, _, ok := s.run([]string{"CHECK=" + result}, "check", "v0.1.0"); ok || !strings.Contains(said, want) {
			t.Errorf("a version from a commit whose check is %q: %v %s", result, ok, said)
		}
	}
}

// "All checks" is green in each of these. It leaves out much of the desktop app, so only a whole night makes a version.
func TestReleaseNeedsANight(t *testing.T) {
	s := newReleaseSteps(t)
	const (
		start = "gh workflow run nightly.yml --ref v0.1.0"
		again = "gh run rerun 7 --failed"
		noMac = `{"name":"Everything / Mac app / Mac with apple","conclusion":"cancelled","runner_id":0,"steps":[]}`
		all   = `{"name":"Everything / All checks","conclusion":"failure","runner_id":5,"steps":[{}]},{"name":"Put the release together","conclusion":"skipped","runner_id":0,"steps":[]}`
	)
	night := func(event, who, conclusion string) string {
		return fmt.Sprintf(`NIGHT={"id":7,"event":%q,"triggering_actor":{"login":%q},"conclusion":%s,"html_url":"https://example.com/7"}`, event, who, conclusion)
	}
	for name, test := range map[string]struct {
		night, jobs string
		want        []string // nothing means that it passes
	}{
		"the clock":           {night("schedule", "somebody", `"success"`), "", nil},
		"an admin":            {night("workflow_dispatch", "owner", `"success"`), "", nil},
		"none":                {"NIGHT=empty", "", []string{"no \"Nightly\" has checked", start}},
		"somebody else":       {night("workflow_dispatch", "somebody", `"success"`), "", []string{"only if the clock or an admin", start}},
		"still running":       {night("schedule", "owner", "null"), "", []string{"still checking"}},
		"only a missing Mac":  {night("schedule", "owner", `"failure"`), noMac + "," + all, []string{"didn't get a Mac", "doesn't count", again}},
		"also a red test":     {night("schedule", "owner", `"failure"`), noMac + `,{"name":"Go tests","conclusion":"failure","runner_id":4,"steps":[{}]},` + all, []string{"didn't pass (Go tests, no Mac)", "repair it on main", again}},
		"a Mac that was red":  {night("schedule", "owner", `"failure"`), strings.Replace(noMac, `0,"steps":[]`, `3,"steps":[{}]`, 1) + "," + all, []string{"didn't pass (Everything / Mac app", again}},
		"stopped by a person": {night("schedule", "owner", `"cancelled"`), "", []string{"didn't pass: https://example.com/7"}},
	} {
		said, _, ok := s.run([]string{test.night, "JOBS=" + test.jobs}, "check", "v0.1.0")
		if ok != (test.want == nil) {
			t.Errorf("%s: %v %s", name, ok, said)
		}
		for _, want := range test.want {
			if !strings.Contains(said, want) {
				t.Errorf("%s doesn't say %q: %s", name, want, said)
			}
		}
	}
}

// Whoever publishes a draft without a tag makes the tag with that, and GitHub starts release.yml for it too.
func TestReleaseIsBuiltOnlyOnce(t *testing.T) {
	s := newReleaseSteps(t)
	for released, want := range map[string]string{"": "new=true\n", "false": "new=false\n", "gh: HTTP 502": "didn't say whether"} {
		if said, _, ok := s.run([]string{"RELEASED=" + released}, "new", "v0.1.0"); ok != strings.HasPrefix(want, "new=") || !strings.Contains(said, want) {
			t.Errorf("%q: %v %s", released, ok, said)
		}
	}
}

func TestReleaseDraft(t *testing.T) {
	s := newReleaseSteps(t)
	s.together()
	said, asked, ok := s.run(nil, "draft", "v0.1.0", s.files)
	if !ok || !strings.Contains(asked, "release create v0.1.0 --draft --verify-tag") || !strings.Contains(asked, "workngn-image-0.1.0.oci.tar") ||
		!strings.Contains(asked, "## Get it") || strings.Contains(asked, "Internal.") ||
		!strings.Contains(asked, "Workngn-0.1.0-apple-unsigned.dmg") || !strings.Contains(asked, "Workngn_0.1.0_arm64.deb") ||
		!strings.Contains(asked, "The app for the Mac:** macOS blocks it") || strings.Contains(asked, "prerelease") || strings.Contains(asked, "trial") {
		t.Fatalf("%s\n%s", said, asked)
	}
	refused := func(want string, settings ...string) {
		t.Helper()
		if said, asked, ok := s.run(settings, "draft", "v0.1.0", s.files); ok || !strings.Contains(said, want) || strings.Contains(asked, "create") {
			t.Errorf("not refused with %q: %s\n%s", want, said, asked)
		}
	}
	refused("already has a release or a draft", "DRAFTS=v0.1.0")
	s.write("files/extra.tar.gz", "x")
	s.sums()
	refused("nobody expects these files: extra.tar.gz")
	os.Remove(filepath.Join(s.files, "extra.tar.gz"))
	s.sums()
	s.write("files/workngn-0.1.0.tar.gz", "changed")
	refused("doesn't fit its checksum")
	os.Remove(filepath.Join(s.files, "workngn-runner-0.1.0-macos-arm64.tar.gz"))
	s.sums()
	refused("missing or empty: workngn-runner-0.1.0-macos-arm64.tar.gz")
}

// A name must never claim a signature that isn't there, and the other way around.
func TestReleaseApps(t *testing.T) {
	s := newReleaseSteps(t)
	apps := filepath.Join(s.folder, "apps")
	var sums []string
	for _, name := range []string{"Workngn-0.1.0-apple.dmg", "Workngn-0.1.0-intel.dmg", "workngn-runner-0.1.0-macos-amd64.tar.gz", "workngn-runner-0.1.0-macos-arm64.tar.gz"} {
		sums = append(sums, fmt.Sprintf("%x", sha256.Sum256([]byte("signed "+name))), name)
	}
	refused := func(what, want string, sums ...string) {
		t.Helper()
		if said, _, ok := s.run([]string{"SIGN_MAC=on", "SUMS=" + strings.Join(sums, " ")}, "together", "v0.1.0", s.files, apps); ok || !strings.Contains(said, want) {
			t.Errorf("%s passed: %s", what, said)
		}
	}
	refused("unsigned apps", "isn't the one that was signed", sums...)
	for _, name := range []string{sums[1], sums[3], sums[5], sums[7]} {
		s.write("apps/"+name, "signed "+name)
	}
	refused("files without checksums", "the signing job has named other files")
	refused("a runner without a checksum", "the signing job has named other files", sums[:6]...)
	for _, name := range []string{sums[1], sums[7]} {
		s.write("apps/"+name, "changed")
		refused("a changed "+name, "isn't the one that was signed", sums...)
		s.write("apps/"+name, "signed "+name)
	}
	if said, _, ok := s.run([]string{"SIGN_MAC=on", "SUMS=" + strings.Join(sums, " ")}, "together", "v0.1.0", s.files, apps); !ok {
		t.Fatal(said)
	}
	said, asked, ok := s.run([]string{"SIGN_MAC=on"}, "draft", "v0.1.0", s.files)
	if !ok || !strings.Contains(asked, "Workngn-0.1.0-apple.dmg") || strings.Contains(asked, "-unsigned") || strings.Contains(asked, "The app for the Mac:** macOS blocks") || strings.Contains(asked, "The runner for macOS") {
		t.Errorf("%s\n%s", said, asked)
	}
	if runner, err := os.ReadFile(filepath.Join(s.files, "workngn-runner-0.1.0-macos-arm64.tar.gz")); err != nil || !strings.HasPrefix(string(runner), "signed ") {
		t.Errorf("the draft has the runner from before the signing: %q, %v", runner, err)
	}
	if said, _, ok := s.run(nil, "draft", "v0.1.0", s.files); ok {
		t.Errorf("signed apps passed as unsigned: %s", said)
	}
}

func TestReleaseTrial(t *testing.T) {
	s := newReleaseSteps(t)
	s.rename("0.1.0-rc.1")
	if said, _, ok := s.run(nil, "together", "v0.1.0-rc.1", s.files, filepath.Join(s.folder, "apps")); !ok {
		t.Fatal(said)
	}
	said, asked, ok := s.run(nil, "draft", "v0.1.0-rc.1", s.files)
	if !ok || !strings.Contains(asked, "release create v0.1.0-rc.1 --draft --prerelease --verify-tag") || !strings.Contains(asked, "**This is a trial version") {
		t.Errorf("%s\n%s", said, asked)
	}
}

// Each night makes a trial of the next version. Once, its number was that of a real trial, and from then on every night was red.
func TestNightlyNumberIsNeverARealOne(t *testing.T) {
	s := newReleaseSteps(t) // with the tag v0.1.0-rc.1
	s.write("desktop/tauri.conf.json", "{\n  \"version\": \"0.1.0\"\n}\n")
	s.write("go.mod", "go 0.0.1\n") // so that scripts/release.sh stops right after it has looked at the number
	s.write(".gitignore", "bin/\nfiles/\napps/\nindex.json\n")
	script, err := os.ReadFile("../scripts/release.sh")
	if err != nil {
		t.Fatal(err)
	}
	s.write("scripts/release.sh", string(script))
	in := func(command string) string {
		t.Helper()
		run := exec.Command("bash", "-c", command)
		run.Dir = s.folder
		out, _ := run.CombinedOutput()
		return strings.TrimSpace(string(out))
	}
	in("git add -A && git -c user.name=a -c user.email=a@example.com commit -qm next")

	number := regexp.MustCompile(`\$\(jq -er \.version desktop/tauri\.conf\.json\)-[a-z]+\.[0-9]+`)
	for file, places := range map[string]int{"check.yml": 1, "nightly.yml": 2} {
		text, err := os.ReadFile("../.github/workflows/" + file)
		if err != nil {
			t.Fatal(err)
		}
		found := number.FindAllString(string(text), -1)
		if len(found) != places {
			t.Errorf("%s names the number %d times, not %d", file, len(found), places)
		}
		for _, one := range found {
			if version := in("echo " + one); version != "0.1.0-rc.0" {
				t.Errorf("%s builds %q, and the other places 0.1.0-rc.0", file, version)
			}
		}
	}
	if said := in("scripts/release.sh 0.1.0-rc.1"); !strings.Contains(said, "already exists") {
		t.Errorf("the number of a real trial was used again: %s", said)
	}
	if said := in("scripts/release.sh 0.1.0-rc.0"); !strings.Contains(said, "Go must be version 0.0.1") {
		t.Errorf("the number of the night was refused: %s", said)
	}
	s.rename("0.1.0-rc.0")
	if said, _, ok := s.run(nil, "together", "v0.1.0-rc.0", s.files, filepath.Join(s.folder, "apps")); !ok {
		t.Error(said)
	}
	in("git tag v0.1.0-rc.0 v0.1.0")
	for _, step := range []string{"check", "draft", "files", "image"} {
		if said, _, ok := s.run(nil, step, "v0.1.0-rc.0", s.files); ok || !strings.Contains(said, "must look like") {
			t.Errorf("%s took the number of the night as a real version: %s", step, said)
		}
	}
}

func TestReleaseImage(t *testing.T) {
	s := newReleaseSteps(t)
	const send = "skopeo copy --all --preserve-digests"
	for _, first := range []string{"", "REGISTRY_SAYS=repository name not known to registry"} {
		said, asked, ok := s.run([]string{first}, "image", "v0.1.0")
		if !ok || !strings.Contains(asked, send) || !strings.Contains(asked, "docker://ghcr.io/workngn/workngn:0.1.0") ||
			!strings.Contains(said, "ghcr.io/workngn/workngn:0.1.0@sha256:abc") || strings.Contains(said+asked, "pretend-token") {
			t.Errorf("%s\n%s", said, asked)
		}
	}
	refused := func(want string, settings ...string) {
		t.Helper()
		if said, asked, ok := s.run(settings, "image", "v0.1.0"); ok || !strings.Contains(said, want) || strings.Contains(asked, send) {
			t.Errorf("not refused with %q: %s\n%s", want, said, asked)
		}
	}
	refused("isn't published", "IS_DRAFT=true")
	refused("already has another image", `TAGS="0.1.0"`)
	refused("didn't say which versions", "REGISTRY_SAYS=timeout")
	s.write("files/workngn-image-0.1.0.oci.tar", "changed")
	refused("doesn't fit its checksum")
}

// The owner compares the draft with this summary, so only the job that puts the files together writes it.
func TestReleaseShowsTheChecksums(t *testing.T) {
	s := newReleaseSteps(t)
	summary := filepath.Join(s.folder, "summary")
	image, err := os.ReadFile(filepath.Join(s.files, "workngn-image-0.1.0.oci.tar"))
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(s.folder, "output")
	if said, _, ok := s.run([]string{"GITHUB_STEP_SUMMARY=" + summary, "GITHUB_OUTPUT=" + output}, "together", "v0.1.0", s.files, filepath.Join(s.folder, "apps")); !ok {
		t.Fatal(said)
	}
	shown, _ := os.ReadFile(summary)
	if said, _, ok := s.run([]string{"GITHUB_STEP_SUMMARY=" + summary}, "draft", "v0.1.0", s.files); !ok {
		t.Fatal(said)
	}
	if again, _ := os.ReadFile(summary); string(again) != string(shown) {
		t.Error("the job that can write shows checksums too")
	}
	if given, _ := os.ReadFile(output); string(given) != "image=sha256:abc\nversion=0.1.0\n" {
		t.Errorf("the proof would be for: %s", given)
	}
	for _, want := range []string{fmt.Sprintf("\n%x  workngn-image-0.1.0.oci.tar\n", sha256.Sum256(image)), "  Workngn_0.1.0_amd64.deb\n", "\nsha256:abc\n"} {
		if !strings.Contains(string(shown), want) {
			t.Errorf("no %q in %s", want, shown)
		}
	}
}

// onlySigns looks at a job that sees a certificate. Beside it runs one script of ours, with files of this run and their checksums.
func onlySigns(t *testing.T, job string) {
	t.Helper()
	uses := regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*([\w./-]+)@`)
	for _, use := range uses.FindAllStringSubmatch(job, -1) {
		switch use[1] {
		case "actions/checkout", "actions/setup-node", "actions/download-artifact", "actions/upload-artifact":
		default:
			t.Errorf("%s runs beside the certificate", use[1])
		}
	}
	for _, run := range regexp.MustCompile(`(?m)^\s*-?\s*run:\s*(.*)$`).FindAllStringSubmatch(job, -1) {
		sums := strings.Replace(run[1], " workngn-runner-*.tar.gz", "", 1) // a canary has no runner of its own
		if run[1] != ".github/sign-mac.sh unsigned signed" && sums != `echo "sums=$(cd signed && shasum -a 256 -- *.dmg | xargs)" >>"$GITHUB_OUTPUT"` && !strings.HasPrefix(run[1], `echo "on=$([ "$WORD" = on ]`) {
			t.Errorf("%q runs beside the certificate", run[1])
		}
	}
	// A run-id would bring files of another run, and a "ref" other code.
	for _, never := range []string{"run-id:", "github-token:", "repository:", "ref:", "github.token", "uses: ./"} {
		if strings.Contains(job, never) {
			t.Errorf("the job with the certificate has %q", never)
		}
	}
	if strings.Contains(job, "runner-") != strings.Contains(job, "SUM_RUNNERS: ${{ needs.files.") || !strings.Contains(job, "SUM_APPLE: ${{ needs.") || !strings.Contains(job, "SUM_INTEL: ${{ needs.") {
		t.Error("the job with the certificate doesn't compare the files with what was built")
	}
}

// A repository's variable must never turn something on, because everybody who can write can change it. A job's "if" sees no other.
func TestNoSwitchForEverybody(t *testing.T) {
	all, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(all) == 0 {
		t.Fatal(all, err)
	}
	for _, name := range all {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if line := regexp.MustCompile(`(?m)^    if:.*\bvars\..*$`).Find(text); line != nil {
			t.Errorf("%s: %s", name, line)
		}
	}
}

// What people get has a Postgres that was built from the source in the same run. Only main's own commit is kept for others.
func TestPostgresOfAVersionIsBuiltFresh(t *testing.T) {
	read := func(name string) string {
		text, err := os.ReadFile("../.github/workflows/" + name + ".yml")
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	postgres := read("postgres")
	for action, want := range map[string]string{"restore": "!inputs.fresh && ", "save": " && github.ref == 'refs/heads/main' && !inputs.commit"} {
		steps := strings.Split(postgres, "uses: actions/cache/"+action+"@")
		if len(steps) != 2 {
			t.Fatalf("%d steps %q", len(steps)-1, action)
		}
		_, condition, _ := strings.Cut(steps[1], "\n        if: ")
		condition, _, _ = strings.Cut(condition, "\n")
		if !strings.Contains(condition, want) || strings.Contains(condition, "||") {
			t.Errorf("%s: %q", action, condition)
		}
	}
	if strings.Count(postgres, "actions/cache") != 2 {
		t.Error("another step uses what is kept")
	}
	_, call, _ := strings.Cut(read("desktop-mac"), "uses: ./.github/workflows/postgres.yml\n")
	call, _, _ = strings.Cut(call, "\n\n")
	if !strings.Contains(call+"\n", "\n      fresh: ${{ !inputs.cache }}\n") {
		t.Errorf("the Mac app takes a kept Postgres: %s", call)
	}
	// Only a check takes the kept one in the app's own job. For what people get, that never happens.
	app, conditions := read("desktop-mac"), 0
	for _, step := range strings.Split(app, "\n      - ")[1:] {
		if !strings.Contains(step, "bin/postgres\n") && !strings.Contains(step, "scripts/postgres.sh ") && !strings.Contains(step, "id: postgres\n") {
			continue
		}
		conditions++
		want := "if: inputs.cache"
		if strings.Contains(step, "download-artifact") {
			want = "if: ${{ !inputs.cache }}\n"
		}
		if !strings.Contains(step, want) || strings.Contains(step, "||") {
			t.Errorf("this step doesn't say %q: %s", want, step)
		}
	}
	if conditions != 6 || !strings.Contains(app, "\n    if: ${{ !inputs.cache }}\n    uses: ./.github/workflows/postgres.yml\n") {
		t.Errorf("%d steps with Postgres, or another condition for the job", conditions)
	}
	for _, name := range []string{"release", "canary", "beta", "stable"} {
		_, call, found := strings.Cut(read(name), "uses: ./.github/workflows/desktop-mac.yml\n")
		call, _, _ = strings.Cut(call, "\n\n")
		if !found || strings.Contains(call, "cache:") {
			t.Errorf("%s: %s", name, call)
		}
	}
}

// betaRights says what each job of beta.yml may do.
func betaRights(t *testing.T, code string) string {
	t.Helper()
	return jobRights(t, code, "beta", "23 13 * * 1", map[string][]string{
		"locks":    {"    if: github.repository == 'workngn/workngn' && github.ref == 'refs/heads/main'"},
		"number":   {"    if: needs.locks.outputs.there == 'true'", "    environment: signing-channels", "        run: .github/beta.sh look | tee -a \"$GITHUB_OUTPUT\""},
		"files":    {"    needs: number", "    if: needs.number.outputs.version != ''"},
		"mac":      {"    needs: number", "    if: needs.number.outputs.version != ''"},
		"linux":    {"    needs: number", "    if: needs.number.outputs.version != ''"},
		"windows":  {"    needs: number", "    if: needs.number.outputs.version != ''", "      may-fail: true"},
		"sign":     {"    needs: [files, mac]", "    environment: signing-channels"},
		"open":     {"    needs: sign"},
		"together": {"    needs: [number, files, mac, linux, sign, open]", "      id-token: write", "      attestations: write"},
		"release":  {"    needs: [number, together]", "      contents: write"},
		"image":    {"    needs: [number, release]", "    if: needs.number.outputs.public == 'true'", "      packages: write"},
	})
}

// stableRights is the same for stable.yml. One job makes the draft and one the issue. No job may send an image.
func stableRights(t *testing.T, code string) string {
	t.Helper()
	return jobRights(t, code, "stable", "11 9 * * *", map[string][]string{
		"locks":    {"    if: github.repository == 'workngn/workngn' && github.ref == 'refs/heads/main'"},
		"number":   {"    if: needs.locks.outputs.there == 'true'", "    environment: signing-channels", "        run: .github/stable.sh look | tee -a \"$GITHUB_OUTPUT\""},
		"files":    {"    needs: number", "    if: needs.number.outputs.version != ''"},
		"mac":      {"    needs: number", "    if: needs.number.outputs.version != ''"},
		"linux":    {"    needs: number", "    if: needs.number.outputs.version != ''"},
		"sign":     {"    needs: [files, mac]", "    environment: signing-channels"},
		"open":     {"    needs: sign"},
		"together": {"    needs: [number, files, mac, linux, sign, open]", "          SIGN_MAC: \"on\"", "      id-token: write", "      attestations: write"},
		"draft":    {"    needs: [number, together]", "      contents: write", "      - run: .github/stable.sh draft \"files/$VERSION\""},
		"issue":    {"    needs: [number, draft]", "      issues: write", "      - run: .github/stable.sh issue"},
	})
}

// jobRights looks at each job of beta.yml or stable.yml that can write or sees the certificate, and gives back the file without what they may do.
func jobRights(t *testing.T, code, name, clock string, want map[string][]string) string {
	t.Helper()
	if !strings.Contains(code, "\non:\n  schedule:\n    - cron: \""+clock+"\"\n  workflow_dispatch:\n\npermissions: {}\n") {
		t.Errorf("something else can start %s, or can choose what it's made from", name)
	}
	jobs := map[string]string{}
	_, all, _ := strings.Cut(code, "\njobs:\n")
	starts := regexp.MustCompile(`(?m)^  ([\w-]+):\n`).FindAllStringSubmatchIndex(all, -1)
	for i, start := range starts {
		end := len(all)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		jobs[all[start[2]:start[3]]] = all[start[1]:end]
	}
	if len(jobs) != len(want) {
		t.Errorf("%s has %d jobs, and %d are known", name, len(jobs), len(want))
	}
	for job, lines := range want {
		text := jobs[job]
		for _, line := range lines {
			if !strings.Contains("\n"+text, "\n"+line+"\n") {
				t.Errorf("the job %q of %s has no line %q", job, name, line)
			}
			if strings.HasSuffix(line, ": write") || strings.HasPrefix(line, "    environment:") {
				text = strings.Replace(text, line+"\n", "", 1)
			}
		}
		// These never touch what was built, except to compare and to send it. Without a condition, they wait until all went well.
		if slices.Contains([]string{"together", "release", "draft", "issue", "image", "number"}, job) {
			for _, run := range regexp.MustCompile(`(?m)^\s*-?\s*run:\s*(.*)$`).FindAllStringSubmatch(text, -1) {
				if !strings.HasPrefix(run[1], ".github/"+name+".sh ") && !strings.HasPrefix(run[1], ".github/release.sh ") {
					t.Errorf("%q runs in the job %q of %s", run[1], job, name)
				}
			}
			if strings.Contains(text, "uses: ./") || strings.Contains(text, "run-id:") || regexp.MustCompile(`(?m)^\s+ref:`).MatchString(text) ||
				(strings.Contains(text, "    if:") && job != "image" && job != "number") {
				t.Errorf("other code could reach the job %q of %s", job, name)
			}
		}
		if job == "sign" {
			onlySigns(t, text)
			text = strings.ReplaceAll(text, "secrets.", "")
		}
		code = strings.Replace(code, jobs[job], text, 1)
	}
	return code
}

// Whoever can change these lines can give a stranger's code the right to publish.
func TestReleaseRights(t *testing.T) {
	all, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(all) == 0 {
		t.Fatal(all, err)
	}
	uses := regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*(\S+)`)
	fixed := regexp.MustCompile(`^(\./.+|[\w./-]+@[0-9a-f]{40})$`)
	for _, name := range append(all, "../.github/actions/tools/action.yml") {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, use := range uses.FindAllStringSubmatch(string(text), -1) {
			if !fixed.MatchString(use[1]) {
				t.Errorf("%s: %s isn't fixed to a commit", name, use[1])
			}
		}
		code := regexp.MustCompile(`(?m)(^|\s)#.*$`).ReplaceAllString(string(text), "")
		if filepath.Base(name) != "release.yml" {
			// CodeQL writes only what it found, where nobody else reads it. That publishes nothing.
			if filepath.Base(name) == "codeql.yml" {
				code = strings.Replace(code, "\n      security-events: write\n", "\n", 1)
			}
			// This one takes a label away and leaves a comment. Only an issue may start it, never a pull request or a comment.
			if filepath.Base(name) == "issues.yml" && strings.Contains(code, "\non:\n  issues:\n    types: [opened, edited, reopened, labeled]\n\npermissions: {}\n") {
				code = strings.Replace(code, "\n      issues: write\n", "\n", 1)
			}
			// The hidden draft of a test build. Its job may write, so it runs none of the code that was built.
			if filepath.Base(name) == "test-build.yml" {
				start, draft, _ := strings.Cut(code, "\n  draft:\n")
				draft, report, _ := strings.Cut(draft, "\n  report:\n")
				before, build, _ := strings.Cut(start, "\n  apple:\n") // both jobs that build
				_, wait, _ := strings.Cut(before, "\n  wait:\n")
				line := regexp.MustCompile(`(?m)^\s*-?\s*run:.*$`)
				// These two ask GitHub how the jobs stand, with main's own script and nothing else.
				for job, want := range map[string]string{wait: `run: .github/test-build.sh wait | tee -a "$GITHUB_OUTPUT"`, report: `- run: .github/test-build.sh report | tee -a "$GITHUB_STEP_SUMMARY"`} {
					runs := line.FindAllString(job, -1)
					if len(runs) != 1 || strings.TrimSpace(runs[0]) != want || strings.Contains(job, "uses: ./") || strings.Contains(job, "ref:") {
						t.Error("other code could reach a job of a test build that asks GitHub")
					}
				}
				if strings.Count(build, "\n    permissions:\n      contents: read\n") != 2 || strings.Count(build, "permissions:") != 2 || strings.Contains(build, "actions: read") {
					t.Error("a job that runs the code of a test build can do more than read")
				}
				runs := line.FindAllString(draft, -1)
				if !strings.Contains(code, "\non:\n  schedule:\n") || strings.Contains(code, "pull_request") || !strings.Contains(start, "&& github.ref == 'refs/heads/main'\n") || !strings.Contains(start, "\npermissions: {}\n") ||
					strings.Contains(build, "github.token") || strings.Contains(code, "secrets") || strings.Contains(draft, "uses: ./") || strings.Contains(draft, "ref:") ||
					len(runs) != 1 || strings.TrimSpace(runs[0]) != "- run: .github/test-build.sh draft trial/workngn-trial-mac.zip" {
					t.Error("a stranger's code could reach the job that writes the draft of a test build")
				}
				code = start + strings.Replace(draft, "\n      contents: write", "\n", 1) + report
			}
			// The certificate for Beta and Canary. Only the clock or an admin starts it, only main reaches it, and beside it nothing runs that was built.
			if filepath.Base(name) == "canary.yml" {
				before, sign, _ := strings.Cut(code, "\n  sign:\n")
				locks, number, _ := strings.Cut(before, "\n  number:\n")
				number, build, _ := strings.Cut(number, "\n  build:\n")
				sign, open, _ := strings.Cut(sign, "\n  open:\n")
				open, release, _ := strings.Cut(open, "\n  release:\n")
				if !strings.Contains(code, "\non:\n  schedule:\n    - cron: \"41 1,7,13,19 * * *\"\n  workflow_dispatch:\n\npermissions: {}\n") || !strings.Contains(locks, "&& github.ref == 'refs/heads/main'\n") ||
					!strings.Contains(number, "\n    if: needs.locks.outputs.there == 'true'\n") || !strings.Contains(number, "\n        run: .github/canary.sh look | tee -a \"$GITHUB_OUTPUT\"\n") || !strings.Contains(build, "\n    if: needs.number.outputs.version != ''\n") ||
					strings.Count(code, "secrets.") != strings.Count(sign, "secrets.") || strings.Count(code, "environment:") != 2 || !strings.Contains(sign, "\n    needs: build\n") || open == "" {
					t.Error("the certificate for Beta and Canary can be reached in another way")
				}
				for _, job := range []string{number, sign} {
					if strings.Count(job, "\n    environment: signing-channels\n") != 1 || strings.Contains(job, "uses: ./") {
						t.Error("the certificate for Beta and Canary can reach other code")
					}
				}
				onlySigns(t, sign)
				// The job that writes runs one script of ours, after the first start, and never what was built.
				runs := regexp.MustCompile(`(?m)^\s*-?\s*run:.*$`).FindAllString(release, -1)
				if !strings.Contains(release, "\n    needs: [number, sign, open]\n") || strings.Contains(release, "uses: ./") || strings.Contains(release, "ref:") || strings.Contains(release, "run-id:") ||
					strings.Contains(release, "\n    if:") || len(runs) != 1 || strings.TrimSpace(runs[0]) != "- run: .github/canary.sh release signed" {
					t.Error("what was built could reach the job that makes a canary's release")
				}
				code = strings.Replace(strings.Replace(code, sign, "", 1), number, "", 1)
				code = strings.Replace(code, release, strings.Replace(release, "\n      contents: write", "\n", 1), 1)
			}
			if filepath.Base(name) == "beta.yml" {
				code = betaRights(t, code)
			}
			if filepath.Base(name) == "stable.yml" {
				code = stableRights(t, code)
			}
			if strings.Contains(code, "secrets.") || strings.Contains(code, "secrets: inherit") || strings.Contains(code, "environment:") {
				t.Errorf("%s can see a secret", name)
			}
			if strings.Contains(code, ": write") {
				t.Errorf("%s can write", name)
			}
			continue
		}
		if !strings.Contains(code, "\non:\n  push:\n    tags: [\"v*\"]\n  release:\n    types: [published]\n\n") || !strings.Contains(code, "\npermissions: {}\n") {
			t.Error("something else can start a release, or a job has rights that it doesn't name")
		}
		// The first job asks how the checks of the commit went. It runs nothing but this script, and can only read.
		code = strings.Replace(code, "\n      - run: .github/release.sh check \"$TAG\"\n        env:\n          GH_TOKEN: ${{ github.token }}\n", "\n", 1)
		// It also asks whether a person has just published this version. Then nothing is built.
		code = strings.Replace(code, "\n      - id: new\n        run: .github/release.sh new \"$TAG\" | tee -a \"$GITHUB_OUTPUT\"\n        env:\n          GH_TOKEN: ${{ github.token }}\n", "\n", 1)
		if strings.Count(code, "\n    needs: tag\n    if: needs.tag.outputs.new == 'true'\n") != 4 || strings.Count(code, "\n    needs: tag\n") != 4 {
			t.Error("a version that is public already would be built again")
		}
		builds, after, _ := strings.Cut(code, "\n  together:\n")
		together, _, _ := strings.Cut(after, "\n  draft:\n")
		if strings.Contains(builds, ": write") || strings.Contains(strings.Replace(builds, "run: .github/locks.sh signing tag \"v*\"\n        env:\n          GH_TOKEN: ${{ github.token }}", "", 1), "github.token") || strings.Count(code, ": write") != 5 ||
			strings.Contains(together, "contents: write") || strings.Contains(together, "github.token") || strings.Count(together, ": write") != 2 {
			t.Error("a job has more rights than it had")
		}
		// Only one job may see the certificate, it's off, and a person has to say yes to it.
		before, sign, _ := strings.Cut(builds, "\n  sign:\n")
		if strings.Contains(before+after, "secrets.") || !strings.Contains(sign, "\n    if: needs.locks.outputs.there == 'true'\n") || !strings.Contains(sign, "\n    environment: signing\n") {
			t.Error("the certificate can reach a job without its lock")
		}
		// The app that the owner publishes has been started once, in a job that doesn't see the certificate.
		sign, open, _ := strings.Cut(sign, "\n  open:\n")
		onlySigns(t, sign)
		if strings.Contains(open, "secrets.") || strings.Contains(open, "environment:") ||
			!strings.Contains(open, "- run: .github/first-start.sh ") || !strings.Contains(together, "\n    needs: [files, mac, linux, locks, sign, open]\n") {
			t.Error("the signed app isn't started before the draft, or the certificate lies beside it")
		}
	}
}

// Whoever has only this file must not need the code: no build, and no link into the project.
func TestComposeFileOfARelease(t *testing.T) {
	out, err := exec.Command("bash", "../scripts/compose-file.sh", "0.1.0").CombinedOutput()
	got := string(out)
	if err != nil || strings.Count(got, "image: ghcr.io/workngn/workngn:0.1.0\n") != 1 {
		t.Fatalf("%v: %s", err, got)
	}
	for _, wrong := range []string{"build:", "WORKNGN_IMAGE", "docs/own-server.md"} {
		if strings.Contains(got, wrong) {
			t.Errorf("the file still has %q", wrong)
		}
	}
	ours, _ := os.ReadFile("../compose.yaml")
	if left, want := strings.Count(got, "\n"), strings.Count(string(ours), "\n")-1; left != want {
		t.Errorf("the file has %d lines, not %d", left, want)
	}
}

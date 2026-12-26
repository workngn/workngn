package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// signingSteps runs a script of the signing with programs that only pretend to be Apple's. The real ones exist only on a Mac.
func signingSteps(t *testing.T, script, file string, settings ...string) (string, bool) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip(err)
	}
	folder := t.TempDir()
	for name, code := range map[string]string{
		"bin/file": "echo Mach-O 64-bit",
		"bin/codesign": `case "$*" in
*--entitlements*) echo "$ENTITLEMENTS" ;;
*--check-notarization*) exit "${NOTARIZED:-0}" ;;
*--verify*) ;;
*) runtime=runtime; [[ "$*" != *runner* ]] || runtime=${RUNNER_FLAGS-runtime}
cat >&2 <<END
CodeDirectory v=20500 size=1 flags=0x10000($runtime) hashes=1
Authority=${AUTHORITY-Developer ID Application: Example (ABCDE12345)}
${TIME-Timestamp=26 Dec 2026}
TeamIdentifier=${TEAM-ABCDE12345}
END
esac`,
		"bin/spctl": `printf 'accepted\n%s\n' "${SPCTL-source=Notarized Developer ID}" >&2; exit "${SPCTL_ENDS:-0}"`,
		"bin/xcrun": `case "$1 $2" in
"stapler validate") exit "${STAPLED:-0}" ;;
"notarytool submit") echo "$ANSWER" ;;
"notarytool log") echo "the runner has no time" ;;
esac`,
		"Workngn.app/Contents/MacOS/workngn":          "",
		"Workngn.app/Contents/MacOS/workbench-runner": "",
	} {
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/bash\n"+code+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(folder, file)
	}
	command := exec.Command("bash", script, file)
	command.Env = append(append(os.Environ(), "PATH="+filepath.Join(folder, "bin")+":"+os.Getenv("PATH"), "WORKNGN_NOTARY=a"), settings...)
	said, err := command.CombinedOutput()
	return string(said), err == nil
}

// An app that the Mac would refuse must never reach people as a signed one.
func TestSignedAppIsChecked(t *testing.T) {
	const script = "../desktop/check-signed.sh"
	if said, ok := signingSteps(t, script, "Workngn.app"); !ok || !strings.Contains(said, "its 2 programs") || !strings.Contains(said, "Team ABCDE12345") {
		t.Fatalf("a good app was refused: %s", said)
	}
	for setting, want := range map[string]string{
		"STAPLED=65":                           "Apple's answer isn't attached",
		"SPCTL_ENDS=3":                         "the Mac would refuse",
		"SPCTL=source=Developer ID":            "Apple hasn't checked",
		"SPCTL=override=security disabled":     "protection of this Mac is off",
		"RUNNER_FLAGS=adhoc":                   "workbench-runner lacks the hardened runtime",
		"ENTITLEMENTS=get-task-allow":          "lets other programs look into it",
		"TIME=Signed Time=26 Dec 2026":         "has no time from Apple",
		"AUTHORITY=Apple Development: Example": "isn't signed with a \"Developer ID Application\"",
		"TEAM=not set":                         "doesn't come from Apple",
	} {
		if said, ok := signingSteps(t, script, "Workngn.app", setting); ok || !strings.Contains(said, want) {
			t.Errorf("with %s: %s", setting, said)
		}
	}
}

// The same for the runner that people download without the app.
func TestSignedRunnerIsChecked(t *testing.T) {
	folder := t.TempDir()
	const name = "workngn-runner-0.1.0-macos-arm64"
	if err := os.MkdirAll(filepath.Join(folder, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, name, "workbench-runner"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(folder, name+".tar.gz")
	if out, err := exec.Command("tar", "-czf", archive, "-C", folder, name).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	check := func(settings ...string) (string, bool) {
		return signingSteps(t, "../desktop/check-signed.sh", archive, settings...)
	}
	if said, ok := check(); !ok || !strings.Contains(said, "Apple has checked it. Team ABCDE12345") {
		t.Fatalf("a good runner was refused: %s", said)
	}
	for setting, want := range map[string]string{
		"NOTARIZED=3":                  "Apple hasn't checked the runner",
		"RUNNER_FLAGS=adhoc":           "lacks the hardened runtime",
		"TIME=Signed Time=26 Dec 2026": "has no time from Apple",
		"TEAM=not set":                 "doesn't come from Apple",
	} {
		if said, ok := check(setting); ok || !strings.Contains(said, want) {
			t.Errorf("with %s: %s", setting, said)
		}
	}
}

// Only a Mac has these tools. The signature says nothing about who made it, and Apple is asked nothing.
func TestRunnersAreSigned(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only on a Mac")
	}
	folder := t.TempDir()
	const name = "workngn-runner-0.1.0-macos-arm64"
	pack := func(files ...string) string {
		os.RemoveAll(filepath.Join(folder, name))
		if err := os.Mkdir(filepath.Join(folder, name), 0o755); err != nil {
			t.Fatal(err)
		}
		program, err := os.ReadFile("/usr/bin/true")
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			content, mode := []byte("a text"), os.FileMode(0o644)
			if file == "workbench-runner" {
				content, mode = program, 0o755
			}
			if err := os.WriteFile(filepath.Join(folder, name, file), content, mode); err != nil {
				t.Fatal(err)
			}
		}
		archive := filepath.Join(folder, name+".tar.gz")
		command := exec.Command("tar", "-czf", archive, "-C", folder, name)
		command.Env = append(os.Environ(), "COPYFILE_DISABLE=1")
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return archive
	}
	sign := func(archive string) (string, error) {
		command := exec.Command("../desktop/sign-runners.sh", filepath.Join(folder, "signed"), archive)
		command.Env = append(os.Environ(), "WORKNGN_SIGN_AS=-")
		out, err := command.CombinedOutput()
		return string(out), err
	}
	texts := []string{"LICENSE", "LICENSES-OF-OTHERS.txt", "README.md", "workbench-runner"}
	if said, err := sign(pack(append(texts, "another")...)); err == nil || !strings.Contains(said, "doesn't hold what a runner's archive holds") {
		t.Errorf("another file was packed too: %s", said)
	}
	if said, err := sign(pack(texts...)); err != nil {
		t.Fatalf("%v: %s", err, said)
	}
	signed := filepath.Join(folder, "signed", name+".tar.gz")
	list, err := exec.Command("tar", "-tzf", signed).Output()
	if got := strings.Fields(string(list)); err != nil || len(got) != 5 || strings.Contains(string(list), "._") {
		t.Errorf("the archive holds %q, %v", got, err)
	}
	if out, err := exec.Command("tar", "-xzf", signed, "-C", filepath.Join(folder, "signed")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	program := filepath.Join(folder, "signed", name, "workbench-runner")
	says, err := exec.Command("codesign", "-dvv", program).CombinedOutput()
	if err != nil || !strings.Contains(string(says), "runtime)") {
		t.Errorf("no hardened runtime: %v, %s", err, says)
	}
	if out, err := exec.Command(program).CombinedOutput(); err != nil {
		t.Errorf("the signed program doesn't start: %v, %s", err, out)
	}
}

// Apple's tool can end well although Apple said no.
func TestAppleSaidNo(t *testing.T) {
	const script = "../desktop/notarize.sh"
	if said, ok := signingSteps(t, script, "app.zip", `ANSWER={"id":"1","status":"Accepted"}`); !ok {
		t.Errorf("refused: %s", said)
	}
	if said, ok := signingSteps(t, script, "app.zip", `ANSWER={"id":"1","status":"Invalid"}`); ok || !strings.Contains(said, "Invalid") || !strings.Contains(said, "the runner has no time") {
		t.Errorf("not refused, or without the reason: %s", said)
	}
	if said, ok := signingSteps(t, script, "app.zip", "ANSWER="); ok || !strings.Contains(said, "no answer") {
		t.Errorf("no answer passed: %s", said)
	}
}

// An environment that is missing means "off". One without its locks stops everything, because the certificate would be open.
func TestSigningNeedsItsLocks(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip(err)
	}
	const good = `{"can_admins_bypass":false,"deployment_branch_policy":{"custom_branch_policies":true},"protection_rules":[{"type":"required_reviewers"}]}`
	const main, tags = `{"branch_policies":[{"type":"branch","name":"main"}]}`, `{"branch_policies":[{"type":"tag","name":"v*"}]}`
	run := func(environment, allows string, arguments ...string) (string, string, bool) {
		folder := t.TempDir()
		gh := "#!/bin/bash\ncase \"$2\" in *policies) echo \"$ALLOWS\" ;; *) echo \"$SAYS\"; [[ \"$SAYS\" == {* ]] ;; esac\n"
		if err := os.WriteFile(filepath.Join(folder, "gh"), []byte(gh), 0o755); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(folder, "out")
		command := exec.Command("bash", append([]string{"../.github/locks.sh"}, arguments...)...)
		command.Env = append(os.Environ(), "PATH="+folder+":"+os.Getenv("PATH"), "GITHUB_REPOSITORY=workngn/workngn", "GITHUB_OUTPUT="+out, "SAYS="+environment, "ALLOWS="+allows)
		said, err := command.CombinedOutput()
		wrote, _ := os.ReadFile(out)
		return string(said), strings.TrimSpace(string(wrote)), err == nil
	}
	for _, one := range []struct {
		environment, allows, kind, name, want string
	}{
		{good, main, "branch", "main", "there=true"},
		{good, tags, "tag", "v*", "there=true"},
		{"gh: Not Found (HTTP 404)", "", "branch", "main", "there=false"},
		{"gh: Server Error (HTTP 502)", "", "branch", "main", ""},
		{strings.Replace(good, "false", "true", 1), main, "branch", "main", ""},
		{strings.Replace(good, ":true", ":false", 1), main, "branch", "main", ""},
		{good, `{"branch_policies":[{"type":"branch","name":"main"},{"type":"branch","name":"*"}]}`, "branch", "main", ""},
		{good, main, "tag", "v*", ""},
		{strings.Replace(good, "required_reviewers", "branch_policy", 1), tags, "tag", "v*", ""},
	} {
		if said, wrote, ok := run(one.environment, one.allows, "signing", one.kind, one.name); wrote != one.want || ok != (one.want != "") {
			t.Errorf("%s with %s: %q, %s", one.environment, one.allows, wrote, said)
		}
	}
}

// Only the files that the build has named may be signed. The Mac's keychain is a program here that always refuses.
func TestSignsOnlyWhatWasBuilt(t *testing.T) {
	if _, err := exec.LookPath("shasum"); err != nil {
		t.Skip(err)
	}
	const good = "ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb" // of the letter a
	const runner = "workngn-runner-0.1.0-macos-arm64.tar.gz"
	for _, one := range []struct {
		files, apple, intel, want string
		runners                   string
	}{
		{files: "apple intel", apple: good, intel: good, want: "the keychain"},
		{files: "apple intel", apple: good, intel: strings.Repeat("0", 64), want: "isn't the file that was built"},
		{files: "apple intel", apple: good, want: "other files than the build has named"},
		{files: "apple", apple: good, intel: good, want: "exactly one installer for intel"},
		{files: "apple intel", want: "other files than the build has named"},
		{files: "apple runner", apple: good, runners: good + " " + runner, want: "the keychain"},
		{files: "runner", runners: good + " " + runner, want: "the keychain"},
		{files: "apple runner", apple: good, want: "other files than the build has named"},
		{files: "apple runner", apple: good, runners: strings.Repeat("0", 64) + " " + runner, want: "isn't the file that was built"},
		{files: "apple", apple: good, runners: good + " " + runner, want: "isn't the file that was built"},
		{files: "apple", apple: good, runners: good + " ../" + runner, want: "isn't a runner for the Mac"},
		{files: "apple", apple: good, runners: good, want: "isn't a runner for the Mac"},
	} {
		folder := t.TempDir()
		if err := os.WriteFile(filepath.Join(folder, "security"), []byte("#!/bin/bash\necho the keychain\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		unsigned := filepath.Join(folder, "unsigned")
		if err := os.Mkdir(unsigned, 0o755); err != nil {
			t.Fatal(err)
		}
		for kind := range strings.FieldsSeq(one.files) {
			name := "Workngn-0.1.0-" + kind + "-unsigned.dmg"
			if kind == "runner" {
				name = runner
			}
			if err := os.WriteFile(filepath.Join(unsigned, name), []byte("a"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		command := exec.Command("bash", ".github/sign-mac.sh", unsigned, filepath.Join(folder, "signed"))
		command.Dir = ".."
		command.Env = append(os.Environ(), "PATH="+folder+":"+os.Getenv("PATH"), "GITHUB_ACTIONS=true", "CERTIFICATE=a", "CERTIFICATE_PASSWORD=a", "APPLE_KEY=a", "APPLE_KEY_ID=a", "APPLE_ISSUER=a",
			"SUM_APPLE="+one.apple, "SUM_INTEL="+one.intel, "SUM_RUNNERS="+one.runners)
		if said, err := command.CombinedOutput(); err == nil || !strings.Contains(string(said), one.want) || (one.want != "the keychain" && strings.Contains(string(said), "the keychain")) {
			t.Errorf("%+v: %s", one, said)
		}
	}
}

// Apple refuses an app if a single program in it lacks our signature. Without a certificate, Postgres starts only if Apple's
// hardened runtime is off, because that wants to see the same team on its libraries.
func TestEveryPartIsSigned(t *testing.T) {
	folder := t.TempDir()
	parts := []string{"MacOS/workngn", "MacOS/workngn-server", "Resources/postgres/bin/initdb", "Resources/postgres/lib/a b.dylib", "Resources/text"}
	for _, name := range append(parts, "bin/file", "bin/codesign") {
		code := map[string]string{
			"bin/file":     `case "$2" in *text) echo ASCII text ;; *) echo Mach-O 64-bit ;; esac`,
			"bin/codesign": `for last; do :; done; echo "$last: $*"`,
		}[name]
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/bash\n"+code+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Developer ID", "-"} {
		command := exec.Command("bash", "../desktop/sign-parts.sh", folder, filepath.Join(folder, "MacOS/workngn"))
		command.Env = append(os.Environ(), "PATH="+filepath.Join(folder, "bin")+":"+os.Getenv("PATH"), "WORKNGN_SIGN_AS="+name)
		said, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, said)
		}
		for _, part := range parts {
			_, how, signed := strings.Cut(string(said), filepath.Join(folder, part)+": ")
			how, _, _ = strings.Cut(how, "\n")
			if signed != (part != "MacOS/workngn" && part != "Resources/text") {
				t.Errorf("%q, %s: signed %v", name, part, signed)
			}
			if signed && strings.Contains(how, "--options runtime") != (name != "-" || !strings.Contains(part, "postgres")) {
				t.Errorf("%q, %s: %s", name, part, how)
			}
			if signed && strings.Contains(how, "--timestamp=none") != (name == "-") { // Apple also wants its own time
				t.Errorf("%q, %s: %s", name, part, how)
			}
		}
	}
}

package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A Mac that still has an image open for a moment must not throw away an installer that Apple has just checked. hdiutil only
// pretends here: the first two tries fail, and after the first one, the image isn't in its folder any more.
func TestEject(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip(err)
	}
	const pretend = `#!/bin/bash
tries=$(grep -c '^detach' "$ASKED")
case "$*" in
info)
	[ "$tries" -gt 0 ] && place= || place=$FOLDER
	printf 'image-path      : /other.dmg\nwriteable       : TRUE\n/dev/disk3\tGUID\t\n/dev/disk3s1\tHFS\t/Volumes/Other\n'
	if [ "$tries" -lt "$WORKS" ]; then
		printf 'image-path      : /our installer.dmg\nwriteable       : %s\n/dev/disk4\tGUID\t\n/dev/disk4s1\tHFS\t%s\n' "$WRITEABLE" "$place"
	elif [ -n "$NEXT" ]; then
		printf 'image-path      : /next.dmg\nwriteable       : false\n/dev/disk4\tGUID\t\n'
	fi
	sleep 0.05 # whoever stops reading before the end would stop this program too
	printf 'image-path      : /last.dmg\nwriteable       : TRUE\n/dev/disk5\tGUID\t\n' ;;
*)
	echo "$*" >>"$ASKED"
	[ "$((tries + 1))" -ge "$WORKS" ] && [ -z "$NEXT" ] || { echo 'hdiutil: couldn'"'"'t eject "disk4" - Resource busy' >&2; exit 16; } ;;
esac
`
	for name, tt := range map[string]struct {
		settings []string
		asked    string // what hdiutil was asked to do
		says     string
		ok       bool
	}{
		"the third try works":              {[]string{"WORKS=3"}, "detach /dev/disk4\ndetach /dev/disk4\ndetach /dev/disk4\n", `couldn't eject "disk4"`, true},
		"only force helps":                 {[]string{"WORKS=2", "WORKNGN_EJECT_SECONDS=0"}, "detach /dev/disk4\ndetach -force /dev/disk4\n", "by force", true},
		"no force for what was written to": {[]string{"WORKS=9", "WORKNGN_EJECT_SECONDS=0", "WRITEABLE=TRUE"}, "detach /dev/disk4\n", "may be incomplete", false},
		"the next image got its number":    {[]string{"WORKS=1", "NEXT=yes"}, "detach /dev/disk4\n", "", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			folder, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			asked := filepath.Join(folder, "asked")
			if err := os.WriteFile(asked, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, "hdiutil"), []byte(pretend), 0o755); err != nil { //nolint:gosec // a program
				t.Fatal(err)
			}
			command := exec.Command("bash", "../desktop/eject.sh", folder)
			command.Env = append(append(os.Environ(), "PATH="+folder+":"+os.Getenv("PATH"), "ASKED="+asked, "FOLDER="+folder, "WRITEABLE=false", "NEXT="), tt.settings...)
			said, err := command.CombinedOutput()
			if got, _ := os.ReadFile(asked); string(got) != tt.asked || !strings.Contains(string(said), tt.says) || (err == nil) != tt.ok {
				t.Errorf("%v, asked %q and said %s", err, got, said)
			}
		})
	}
}

// Every script that packs, signs or checks an installer goes this way, and so do the tests of the app.
func TestEveryImageIsEjectedByTheHelper(t *testing.T) {
	for _, pattern := range []string{"../desktop/*.sh", "../desktop/*.mjs", "../desktop/src/*.rs", "../desktop/test/*.mjs", "../desktop/test/*.sh", "../.github/*.sh", "../deploy/trial/*.sh"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatal(pattern, err)
		}
		for _, file := range files {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(file) != "eject.sh" && (strings.Contains(string(text), "hdiutil detach") || strings.Contains(string(text), `["detach"`)) {
				t.Errorf("%s ejects an image only once. Use desktop/eject.sh", file)
			}
		}
	}
}

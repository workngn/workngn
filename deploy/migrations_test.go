package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const changesOfTheDatabase = "internal/database/migrations/"

// A server doesn't start if a change with a lower number reaches a database after a higher one, or if two have the same.
func TestDatabaseChangesComeInOrder(t *testing.T) {
	b := newTestBuild(t)
	script, err := filepath.Abs("../scripts/check-migrations.sh")
	if err != nil {
		t.Fatal(err)
	}
	b.commit(changesOfTheDatabase+"00001_first.sql", "1")
	main := b.commit(changesOfTheDatabase+"00003_third.sql", "3") // a gap is fine
	check := func(name, want string, change func()) {
		t.Helper()
		b.git("checkout", "-q", "--detach", main)
		change()
		b.git("add", "-A", "internal")
		b.git("commit", "-q", "--allow-empty", "-m", name)
		command := exec.Command("bash", script, main, "HEAD")
		command.Dir = b.folder
		out, err := command.CombinedOutput()
		said := string(out)
		if want == "" && (err != nil || said != "") || want != "" && (err == nil || !strings.Contains(said, want) || !strings.Contains(said, "00004")) {
			t.Errorf("%s: %v %s", name, err, said)
		}
	}
	file := func(name, text string) func() { return func() { b.write(changesOfTheDatabase+name, text) } }
	check("nothing", "", func() {})
	check("the next one", "", file("00004_next.sql", "4"))
	check("a higher one", "", file("00009_later.sql", "9"))
	check("a lower number", "must be higher than 00003", file("00002_late.sql", "2"))
	check("the same number", "must be higher than 00003", file("00003_other.sql", "other"))
	check("two new ones with one number", "have the number 00004", func() { file("00004_a.sql", "a")(); file("00004_b.sql", "b")() })
	check("a name that isn't one", "needs a name such as", file("4_next.sql", "4"))
	check("other content", "Leave it as it was", file("00001_first.sql", "changed"))
	check("one is gone", "Put it back", func() { b.git("rm", "-q", changesOfTheDatabase+"00001_first.sql") })
	check("another number", "Put it back", func() { b.git("mv", changesOfTheDatabase+"00003_third.sql", changesOfTheDatabase+"00004_third.sql") })

	// Two pull requests were green, and the later merge brought a lower number or the same. Only that one may move.
	for _, late := range []string{"00002_late.sql", "00003_late.sql"} {
		b.git("checkout", "-q", "--detach", main)
		before := main
		main = b.commit(changesOfTheDatabase+late, "late")
		move := func(name string) func() {
			return func() { b.git("mv", changesOfTheDatabase+name, changesOfTheDatabase+"00004_moved.sql") }
		}
		check(late+" gets a new number", "", move(late))
		check("beside "+late+", another one moves", "Put it back", move("00001_first.sql"))
		main = before
	}
}

// A canary or a beta that a database of the one before couldn't start with isn't made.
func TestAChannelKeepsTheOrderOfTheDatabase(t *testing.T) {
	c := newCanary(t)
	last := c.commit(changesOfTheDatabase+"00002_second.sql", "2")
	late := c.commit(changesOfTheDatabase+"00001_late.sql", "1")
	c.git("mv", changesOfTheDatabase+"00001_late.sql", changesOfTheDatabase+"00003_late.sql")
	c.git("commit", "-q", "-m", "Repair it")
	repaired := c.git("rev-parse", "HEAD")
	zips := filepath.Join(c.folder, "zips")
	if err := os.MkdirAll(zips, 0o755); err != nil {
		t.Fatal(err)
	}
	for id, commit := range map[string]string{"1": last, "2": late, "3": repaired} {
		c.before(commit)
		if err := os.Rename(filepath.Join(c.folder, "last.zip"), filepath.Join(zips, id+".zip")); err != nil {
			t.Fatal(err)
		}
	}
	for _, one := range []struct {
		script, commit string
		left           []string
		fine           bool
	}{
		{"canary.sh", late, []string{"ARTIFACTS=" + c.left(1)}, false},
		{"canary.sh", repaired, []string{"ARTIFACTS=" + c.left(1)}, true},
		{"beta.sh", late, []string{"ARTIFACTS=" + c.left(2), "BETAS=" + c.left(1)}, false},
		{"beta.sh", repaired, []string{"ARTIFACTS=" + c.left(3), "BETAS=" + c.left(1)}, true},
	} {
		c.script = one.script
		said, _, ok := c.run(append(one.left, "ZIPS="+zips, "GITHUB_EVENT_NAME=schedule", "WORD=on", "GITHUB_RUN_NUMBER=5", "GREEN="+one.commit, "NIGHT="+one.commit), "look")
		if ok != one.fine || strings.Contains(said, "commit="+one.commit) != one.fine || !one.fine && !strings.Contains(said, "must be higher than 00002") {
			t.Errorf("%s of %s: %v %s", one.script, one.commit, ok, said)
		}
	}
}

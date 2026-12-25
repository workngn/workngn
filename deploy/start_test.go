// Package deploy tests the script that a container runs.
package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// container is a folder that stands for the container, with a pretend server that says how it was called.
type container struct {
	t      *testing.T
	folder string
}

func newContainer(t *testing.T) container {
	t.Helper()
	c := container{t, t.TempDir()}
	for _, folder := range []string{"bin", "password", "secrets", "database"} {
		if err := os.Mkdir(filepath.Join(c.folder, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	c.program("pg_dump", `echo "pg_dump (PostgreSQL) 19.0"`)
	c.server(`[ "$1" = new-secrets-key ] && echo "key-$$" && exit
echo "$* $DATABASE_URL $SECRETS_KEY"`)
	return c
}

func (c container) server(script string) {
	c.t.Helper()
	c.program("server", script)
}

func (c container) program(name, script string) {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.folder, "bin", name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		c.t.Fatal(err)
	}
}

func (c container) run(args ...string) (string, error) {
	command := exec.CommandContext(c.t.Context(), "sh", append([]string{"workngn.sh"}, args...)...)
	command.Env = []string{
		"PATH=" + filepath.Join(c.folder, "bin") + ":/usr/bin:/bin",
		"PASSWORD_FOLDER=" + filepath.Join(c.folder, "password"), "SECRETS_FOLDER=" + filepath.Join(c.folder, "secrets"),
		"DATABASE_FOLDER=" + filepath.Join(c.folder, "database"),
	}
	out, err := command.CombinedOutput()
	return string(out), err
}

func (c container) read(name string, mode os.FileMode) string {
	c.t.Helper()
	path := filepath.Join(c.folder, name)
	content, err := os.ReadFile(path)
	if err != nil {
		c.t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
		c.t.Errorf("%s: %v, want %v (%v)", name, info.Mode(), mode, err)
	}
	return strings.TrimSpace(string(content))
}

func TestTheFirstStartCreatesTheSecretsOnce(t *testing.T) {
	c := newContainer(t)
	if out, err := c.run("serve"); err == nil || !strings.Contains(out, "prepare") {
		t.Errorf("it starts without secrets: %q", out)
	}
	out, err := c.run("prepare")
	if err != nil {
		t.Fatal(err, out)
	}
	// The database's own user reads the password too. The key is only for the server.
	password, key := c.read("password/password", 0o444), c.read("secrets/key", 0o400)
	if len(password) != 64 || key == "" || password == newPassword(t) {
		t.Fatal("bad secrets")
	}
	if again, err := c.run("prepare"); err != nil || strings.Contains(out+again, password) || strings.Contains(out+again, key) {
		t.Errorf("it shows a secret, or fails the second time: %v", err)
	}
	if c.read("password/password", 0o444) != password || c.read("secrets/key", 0o400) != key {
		t.Error("the second start changed the secrets")
	}
}

func newPassword(t *testing.T) string {
	t.Helper()
	other := newContainer(t)
	if out, err := other.run("prepare"); err != nil {
		t.Fatal(err, out)
	}
	return other.read("password/password", 0o444)
}

func TestTheServerGetsTheSecretsAfterTheDatabaseIsUpdated(t *testing.T) {
	c := newContainer(t)
	if out, err := c.run("prepare"); err != nil {
		t.Fatal(err, out)
	}
	settings := " postgres://workngn:" + c.read("password/password", 0o444) + "@database:5432/workngn?sslmode=disable " + c.read("secrets/key", 0o400) + "\n"
	if out, err := c.run("serve"); err != nil || out != "migrate"+settings+"serve"+settings {
		t.Errorf("%v %q", err, out)
	}
	if out, err := c.run("reset-link", "ana@example.com"); err != nil || out != "reset-link ana@example.com"+settings {
		t.Errorf("%v %q", err, out)
	}
	c.server(`echo "$1"; [ "$1" != migrate ]`)
	if out, err := c.run("serve"); err == nil || out != "migrate\n" {
		t.Errorf("it starts with a database that couldn't be updated: %q", out)
	}
}

// A first start that was cut off can leave Postgres without the database.
func TestAMissingDatabaseIsAddedOnce(t *testing.T) {
	serve := func(psql string) string {
		c := newContainer(t)
		if out, err := c.run("prepare"); err != nil {
			t.Fatal(out)
		}
		c.program("psql", psql)
		out, err := c.run("serve")
		if err != nil || !strings.Contains(out, "migrate ") {
			t.Errorf("the start stopped before the server: %v\n%s", err, out)
		}
		return out
	}
	psql := `case "$*" in *"CREATE DATABASE workngn"*) echo created ;; *) echo FOUND ;; esac`
	if out := serve(strings.Replace(psql, "FOUND", "0", 1)); !strings.Contains(out, "created") {
		t.Error("the missing database wasn't added:", out)
	}
	if out := serve(strings.Replace(psql, "FOUND", "1", 1)); strings.Contains(out, "created") {
		t.Error("a database was added beside the one that exists:", out)
	}
	serve("exit 2") // Postgres doesn't answer, and the server says so itself
}

// People check a backup before they start anything, also while the data is from an older Postgres.
func TestABackupCanBeCheckedWithoutSecrets(t *testing.T) {
	c := newContainer(t)
	c.server(`echo "$* ${DATABASE_URL:-none}"`)
	if out, err := c.run("check-backup"); err != nil || out != "check-backup none\n" {
		t.Errorf("%v %q", err, out)
	}
}

// A half-written secret would lock everyone out later.
func TestAFailedStartLeavesNoSecret(t *testing.T) {
	c := newContainer(t)
	c.server("echo half; exit 1")
	if _, err := c.run("prepare"); err == nil {
		t.Fatal("it says that all is well")
	}
	if _, err := os.Stat(filepath.Join(c.folder, "secrets/key")); !os.IsNotExist(err) {
		t.Errorf("there is a key: %v", err)
	}
}

func TestDataOfAnOlderPostgresStopsTheStart(t *testing.T) {
	c := newContainer(t)
	data := func(version string) string { return filepath.Join(c.folder, "database", version) }
	if err := os.Mkdir(data("19"), 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := c.run("prepare"); err != nil {
		t.Fatalf("it refuses its own data: %v %s", err, out)
	}
	// Also beside a folder of the new version: Postgres's image creates that one before it refuses.
	if err := os.Mkdir(data("18"), 0o000); err != nil { // as in the container, where it belongs to another user
		t.Fatal(err)
	}
	if out, err := c.run("prepare"); err == nil || !strings.Contains(out, "from Postgres 18, and this version of Workngn needs Postgres 19") {
		t.Errorf("%v %q", err, out)
	}
}

package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Run the two restore sequences of both guides with a pretend Docker. Only allow these
// commands, even if someone later changes the examples.
func TestRestoreCommands(t *testing.T) {
	for _, guide := range []string{"guides/backup.md", "own-server.md"} {
		t.Run(guide, func(t *testing.T) { restoreCommands(t, "../docs/"+guide) })
	}
}

func restoreCommands(t *testing.T, guide string) {
	data, err := os.ReadFile(guide)
	if err != nil {
		t.Fatal(err)
	}
	section, _, _ := strings.Cut(string(data), "## Upgrade")
	var commands []string
	for _, block := range strings.Split(section, "```bash\n")[1:] {
		code, _, _ := strings.Cut(block, "\n```")
		if !strings.Contains(code, "server restore") {
			continue
		}
		for line := range strings.SplitSeq(code, "\n") {
			switch strings.TrimSuffix(line, " &&") {
			case "docker compose build", "docker compose down", "docker compose up -d --wait",
				"docker volume rm -f workngn_database workngn_files", `[ -s "$BACKUP" ]`,
				`docker compose run --rm -T --no-deps server check-backup < "$BACKUP"`,
				`docker compose run --rm -T server restore < "$BACKUP"`:
			default:
				if !regexp.MustCompile(`^BACKUP=workngn-[0-9-]+\.tar$`).MatchString(line) {
					t.Fatal("unexpected restore command")
				}
			}
		}
		commands = append(commands, code)
	}
	if len(commands) != 2 {
		t.Fatal("expected a new and an existing server")
	}
	const fake = `
docker() {
  case "$*" in
    "compose run "*) step=${!#}; read -r data && [ "$data" = contents ] || exit 2 ;;
    "volume rm "*) step=remove ;;
    *) step=$2 ;;
  esac
  echo "$step"
  [ "$step" != "$FAIL" ]
}
`
	for _, tc := range []struct {
		name       string
		server     int
		fail, want string
	}{
		{"new server checks before restoring", 0, "", "build check-backup restore up"},
		{"bad archive on new server", 0, "check-backup", "build check-backup"},
		{"changed archive on old server", 1, "check-backup", "check-backup"},
		{"failed shutdown keeps both volumes", 1, "down", "check-backup down"},
		{"failed removal stops restore", 1, "remove", "check-backup down remove"},
		{"failed restore leaves server stopped", 1, "restore", "check-backup down remove restore"},
		{"old server starts last", 1, "", "check-backup down remove restore up"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			name := strings.TrimPrefix(strings.Split(commands[0], "\n")[0], "BACKUP=")
			if err := os.WriteFile(filepath.Join(dir, name), []byte("contents\n"), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "-c", fake+commands[tc.server])
			cmd.Dir = dir
			cmd.Env = []string{"PATH=", "BACKUP=" + name, "FAIL=" + tc.fail}
			out, err := cmd.CombinedOutput()
			if (err == nil) != (tc.fail == "") || strings.Join(strings.Fields(string(out)), " ") != tc.want {
				t.Fatalf("got %q (%v), want %s", out, err, tc.want)
			}
		})
	}
}

// Neither command may prepare tables. Restore needs an empty database,
// and a backup before an upgrade must still work with the old schema.
func TestContainerBackupAndRestoreWithoutMigration(t *testing.T) {
	c := newContainer(t)
	if _, err := c.run("prepare"); err != nil {
		t.Fatal(err)
	}
	c.program("psql", "echo unexpected; exit 1")
	c.server(`echo "$*"; exit 1`)
	for _, step := range []string{"backup", "restore"} {
		if out, err := c.run(step); err == nil || out != step+"\n" {
			t.Errorf("%s should run alone and report failure", step)
		}
	}
}

package deploy

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSmallDocuments(t *testing.T) {
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile("../" + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	setting := func(text, name string) string {
		t.Helper()
		_, rest, ok := strings.Cut(text, name+"=")
		value, _, _ := strings.Cut(rest, "\n")
		if !ok || value == "" {
			t.Fatalf("missing %s", name)
		}
		return value
	}

	version := setting(read("scripts/postgres.sh"), "version")
	if !strings.Contains(read("docs/postgres.md"), "workngn-postgres-"+version+"-mac-") {
		t.Errorf("the installer example needs Postgres %s", version)
	}

	var groups map[string][]string
	if err := json.Unmarshal([]byte(read("cmd/licenses/allowed.json")), &groups); err != nil {
		t.Fatal(err)
	}
	licenses := read("docs/licenses.md")
	for group := range groups {
		if !strings.Contains(licenses, "`"+group+"`") {
			t.Errorf("docs/licenses.md doesn't say when to use %s", group)
		}
	}

	canary := read("docs/canary.md")
	project := setting(canary, "COMPOSE_PROJECT_NAME")
	_, help, _ := strings.Cut(canary, "own-server.md#if-it-doesnt-start")
	help, _, _ = strings.Cut(help, "## Install")
	if !strings.Contains(help, project+"_database") {
		t.Error("the first start instructions must name Canary's database volume")
	}
	_, restore, _ := strings.Cut(canary, "own-server.md#restore")
	for _, volume := range []string{"database", "files"} {
		if project == "workngn" || !strings.Contains(restore, project+"_"+volume) {
			t.Errorf("the restore instructions must name Canary's own %s volume", volume)
		}
	}
}

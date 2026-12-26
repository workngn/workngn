package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestMisspelledSettings(t *testing.T) {
	var out bytes.Buffer
	for _, name := range []string{"MAIL_SEVRER", "PUBLIC_UR", "FILES_FOLDERR", "OPEN_SIGN_UP", "UNRELATED"} {
		t.Setenv(name, "private detail")
	}
	code := run(t.Context(), []string{"serve"}, environment(map[string]string{"DATABASE_URL": "postgres://localhost/db", "LISTEN_ADDR": "invalid"}), &out)
	log := out.String()
	if code != 1 || !strings.Contains(log, "LISTEN_ADDR") || strings.Contains(log, "private detail") || strings.Contains(log, "OPEN_SIGN_UP") || strings.Contains(log, "UNRELATED") {
		t.Fatal("warnings must not expose values or prevent the listen check")
	}
	for wrong, right := range map[string]string{"MAIL_SEVRER": "MAIL_SERVER", "PUBLIC_UR": "PUBLIC_URL", "FILES_FOLDERR": "FILES_FOLDER"} {
		if strings.Count(log, `"`+wrong+`"`) != 1 || !strings.Contains(log, "Did you mean "+right+"?") {
			t.Error("missing single correction for", wrong)
		}
	}
}

func TestAddressesCheckedWhenOpened(t *testing.T) {
	for _, tc := range []struct{ command, name, value, example string }{
		{"serve", "LISTEN_ADDR", "127.0.0.1:65536", "127.0.0.1:8080"},
		{"serve", "LISTEN_ADDR", " 127.0.0.1:8080 ", "127.0.0.1:8080"},
		{"migrate", "DATABASE_URL", "postgres://localhost:65536/db", "postgres://localhost/workngn"},
		{"migrate", "DATABASE_URL", "private-detail", "postgres://localhost/workngn"},
	} {
		env := map[string]string{"DATABASE_URL": "postgres://localhost/db"}
		env[tc.name] = tc.value
		var out bytes.Buffer
		if code := run(t.Context(), []string{tc.command}, environment(env), &out); code != 1 || !strings.Contains(out.String(), tc.name) || !strings.Contains(out.String(), tc.example) || strings.Contains(out.String(), "private-detail") {
			t.Error("expected example for", tc.name)
		}
	}
}

package tool

import (
	"strings"
	"testing"
)

// The values are made up. What a name like these holds never reaches the log.
func TestNamesOfSecrets(t *testing.T) {
	t.Parallel()
	h := NewHider("/Users/ana")
	for _, text := range []string{
		"SECRET_KEY=abc123", "SECRET_KEY_BASE: abc123", "ENCRYPTION_KEY=abc123", "DB_PASS=abc123", "db-pwd = abc123", "export PGPASSWORD=abc123",
		"aws_credentials: abc123", "NPM_AUTH=abc123", "key: abc123", "Authorization: Basic abc123", "Authorization: Bearer abc123",
		`"auth": "abc123"`, `'token' => 'abc123'`, `{"body": "{\"password\": \"abc123 and abc123\"}"}`, `DB_PASS="two words abc123"`, `pass := "abc123"`,
		"run --password abc123", `run --db-password "two abc123"`, "run --api-key=abc123", "A=1\nB_KEY=abc123\nC=2",
	} {
		if got := h.Clean(text); strings.Contains(got, "abc123") || !strings.Contains(got, hidden) {
			t.Errorf("%s became %s", text, got)
		}
	}
	for _, text := range []string{"Author: Ana", "monkey: banana", "The tests pass now", "compass=north", "keyboard: large", "go test ./auth", "secretary = Bo"} {
		if got := h.Clean(text); got != text {
			t.Errorf("%s became %s", text, got)
		}
	}
}

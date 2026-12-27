package config

import (
	"strings"
	"testing"
)

func TestAddressChangeSettings(t *testing.T) {
	for _, tc := range []struct{ before, now, want string }{
		{"http://old.example.com/path", "https://chat.example.com", "PREVIOUS_PUBLIC_URL"},
		{"http://old.example.com", "", "PUBLIC_URL"},
		{"http://old.example.com", "http://chat.example.com", "https"},
		{"http://old.example.com", "https://localhost", "localhost"},
	} {
		env := map[string]string{"DATABASE_URL": "postgres://localhost/db", "PUBLIC_URL": tc.now, "PREVIOUS_PUBLIC_URL": tc.before}
		_, err := Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected advice about %s", tc.want)
		}
	}
}

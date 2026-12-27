package config

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"workbench/internal/secrets"
)

// Postgres, the listener and the filesystem check their own strings when serve
// opens them. For independent settings the last case checks that a bad peer
// still stops startup and the error names that peer.
func TestAllSettings(t *testing.T) {
	key := secrets.NewKey().Reveal()
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("9", 4096)
	const db = "postgres://localhost/workngn"
	const site = "https://chat.example.com"
	const addr = "127.0.0.1:65535"
	const bad = "private-detail"
	const accept, reject = "", "-"
	type setting struct {
		name, valid, wrong, large          string
		missing, empty, spaces, kind, over string
		pair, value, conflict              string
	}
	rows := []setting{
		{"DATABASE_URL", db, bad, "postgres://localhost:65536/db", reject, reject, accept, accept, accept, "OPEN_SIGN_UP", bad, "OPEN_SIGN_UP"},
		{"LISTEN_ADDR", addr, bad, ":65536", accept, accept, accept, accept, accept, "OPEN_SIGN_UP", bad, "OPEN_SIGN_UP"},
		{"OPEN_SIGN_UP", "true", bad, long, accept, accept, reject, reject, reject, "ONLY_PUBLIC_URL", "true", "PUBLIC_URL"},
		{"PUBLIC_URL", site, bad, site + ":65536", accept, accept, reject, reject, reject, "MAIL_FROM", "a@example.com", "MAIL_SERVER"},
		{"PREVIOUS_PUBLIC_URL", "http://old.example.com", bad, site + ":65536", accept, accept, reject, reject, reject, "PUBLIC_URL", "", "PUBLIC_URL"},
		{"ONLY_PUBLIC_URL", "true", bad, long, accept, accept, reject, reject, reject, "PUBLIC_URL", "", "PUBLIC_URL"},
		{"SOURCE_URL", site + "/src", bad, site + ":65536/src", accept, accept, reject, reject, reject, "ONLY_PUBLIC_URL", "true", "PUBLIC_URL"},
		{"SECRETS_KEY", key, bad, long, accept, accept, accept, reject, reject, "SECRETS_KEY_FILE", file, "SECRETS_KEY_FILE"},
		{"SECRETS_KEY_FILE", file, file + "/missing", file + long, accept, accept, reject, reject, reject, "SECRETS_KEY", key, "SECRETS_KEY"},
		{"FILES_FOLDER", "uploads", bad, long, accept, accept, accept, accept, accept, "FILES_LIMIT_GB", "0", "FILES_LIMIT_GB"},
		{"FILES_LIMIT_GB", "1000000", "1GB", "1000001", accept, reject, reject, reject, reject, "FILES_FOLDER", "", "FILES_FOLDER"},
		{"MAIL_SERVER", "smtp.example.com:65535", bad, "smtp.example.com:65536", reject, reject, reject, reject, reject, "MAIL_FROM", "", "MAIL_FROM"},
		{"MAIL_FROM", "team@example.com", bad, long + "@example.com", reject, reject, accept, reject, accept, "MAIL_SERVER", "", "MAIL_SERVER"},
		{"MAIL_USER", "team", bad, long, reject, reject, accept, accept, accept, "MAIL_PASSWORD", "", "MAIL_PASSWORD"},
		{"MAIL_PASSWORD", "example", bad, long, reject, reject, accept, accept, accept, "MAIL_USER", "", "MAIL_USER"},
		{"AI_LOCAL_SERVICES", addr, bad, "127.0.0.1:65536", accept, accept, accept, reject, reject, "OPEN_SIGN_UP", bad, "OPEN_SIGN_UP"},
		{"TOOLS_LOCAL_ADDRESSES", addr, bad, "127.0.0.1:65536", accept, accept, accept, reject, reject, "OPEN_SIGN_UP", bad, "OPEN_SIGN_UP"},
		{"TRUSTED_PROXIES", "127.0.0.1", bad, "127.0.0.1/33", accept, accept, accept, reject, reject, "OPEN_SIGN_UP", bad, "OPEN_SIGN_UP"},
	}
	if len(rows) != len(names) {
		t.Fatal("each setting needs a row")
	}
	covered := map[string]bool{}
	for _, row := range rows {
		if covered[row.name] {
			t.Errorf("duplicate row for %s", row.name)
		}
		covered[row.name] = true
		t.Run(row.name, func(t *testing.T) {
			base := map[string]string{"DATABASE_URL": db}
			switch {
			case strings.HasPrefix(row.name, "MAIL_"):
				base = withMail(nil)
			case row.name == "ONLY_PUBLIC_URL":
				base["PUBLIC_URL"] = site
			case row.name == "PREVIOUS_PUBLIC_URL":
				base["PUBLIC_URL"] = site
			case row.name == "FILES_LIMIT_GB":
				base["FILES_FOLDER"] = "uploads"
			}
			for _, tc := range []struct{ name, value, want string }{
				{"valid", row.valid, accept},
				{"missing", "", row.missing},
				{"empty", "", row.empty},
				{"spaces", " " + row.valid + " ", row.spaces},
				{"wrong kind", row.wrong, row.kind},
				{"large", row.large, row.over},
				{"conflict", row.valid, row.conflict},
			} {
				t.Run(tc.name, func(t *testing.T) {
					env := maps.Clone(base)
					env[row.name] = tc.value
					if tc.name == "missing" {
						delete(env, row.name)
					}
					if tc.name == "conflict" {
						env[row.pair] = row.value
					}
					got, err := Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
					want := tc.want
					if want == reject {
						want = row.name
					}
					if want != accept {
						if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), bad) || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "secret-word") {
							t.Error("expected safe advice naming", want)
						}
						return
					}
					if err != nil {
						t.Fatal("unexpected rejection")
					}
					// These values go to other services unchanged.
					if tc.value != "" {
						passed := map[string]string{
							"DATABASE_URL": got.DatabaseURL, "LISTEN_ADDR": got.ListenAddr,
							"FILES_FOLDER": got.Files.Folder, "MAIL_USER": got.Mail.User, "MAIL_PASSWORD": got.Mail.Password,
						}
						if value, ok := passed[row.name]; ok && value != tc.value {
							t.Error("value changed before use")
						}
					}
					if row.name == "FILES_LIMIT_GB" {
						limit := int64(1_000_000)
						if tc.name == "missing" {
							limit = 10
						}
						if got.Files.Limit != limit<<30 {
							t.Error("wrong file limit")
						}
					}
				})
			}
		})
	}
	for _, name := range names {
		if !covered[name] {
			t.Error("missing cases for", name)
		}
	}
}

func TestSettingsGuide(t *testing.T) {
	data, err := os.ReadFile("../../docs/settings.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	pattern := regexp.MustCompile("`([A-Z_]+)`")
	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		header, body, _ := strings.Cut(line[2:], " | ")
		for _, match := range pattern.FindAllStringSubmatch(header, -1) {
			rows[match[1]] = body
		}
	}
	seen := map[string]bool{}
	got, err := Load(func(name string) (string, bool) {
		seen[name] = true
		if name == "DATABASE_URL" {
			return "postgres://localhost/workngn", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal("defaults rejected")
	}
	if !reflect.DeepEqual(got, Config{DatabaseURL: "postgres://localhost/workngn", ListenAddr: "127.0.0.1:8080"}) {
		t.Error("server defaults changed")
	}
	if len(names) != len(seen) {
		t.Error("the list of possible corrections differs from the settings")
	}
	for _, name := range names {
		if !seen[name] || Suggest(name+"X") != name || Suggest(name) != "" {
			t.Error("wrong suggestion for", name)
		}
	}
	for name := range seen {
		if rows[name] == "" {
			t.Error("undocumented", name)
		}
	}
	for name := range rows {
		if !seen[name] {
			t.Error("unknown", name)
		}
	}
	for name, parts := range map[string][]string{
		"DATABASE_URL":          {"Required", "postgres://localhost/workngn"},
		"LISTEN_ADDR":           {got.ListenAddr, "0 to 65535"},
		"PUBLIC_URL":            {"no default", "1 to 65535"},
		"ONLY_PUBLIC_URL":       {"default is `false`", "PUBLIC_URL"},
		"OPEN_SIGN_UP":          {"default `false`"},
		"FILES_FOLDER":          {"uploads and downloads are off"},
		"FILES_LIMIT_GB":        {"1 to 1,000,000", "default of 10 GiB", "1,073,741,824", "empty value stops"},
		"MAIL_SERVER":           {"1 to 65535"},
		"MAIL_FROM":             {"One valid sender"},
		"MAIL_USER":             {"both empty"},
		"MAIL_PASSWORD":         {"both empty"},
		"AI_LOCAL_SERVICES":     {"1 to 65535", "only public addresses"},
		"TOOLS_LOCAL_ADDRESSES": {"1 to 65535", "only public addresses"},
		"TRUSTED_PROXIES":       {"ignores", "/0"},
		"SOURCE_URL":            {"http://", "https://", "link leads to ours"},
		"SECRETS_KEY":           {"Without it"},
		"SECRETS_KEY_FILE":      {"both settings"},
	} {
		for _, part := range parts {
			if !strings.Contains(rows[name], part) {
				t.Errorf("%s missing %q", name, part)
			}
		}
	}
}

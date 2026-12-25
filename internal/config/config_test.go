package config

import (
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"workbench/internal/secrets"
)

func TestLoad(t *testing.T) {
	key := secrets.NewKey()
	inFile := func(content string) string {
		name := filepath.Join(t.TempDir(), "key")
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	keyFile := inFile(key.Reveal() + "\n")
	tests := map[string]struct {
		environment map[string]string
		want        Config
		wantError   string
	}{
		"database address missing": {
			environment: map[string]string{},
			wantError:   "DATABASE_URL",
		},
		"only this computer can connect by default": {
			environment: map[string]string{"DATABASE_URL": "postgres://x"},
			want:        Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080"},
		},
		"another listening address": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "LISTEN_ADDR": ":9000"},
			want:        Config{DatabaseURL: "postgres://x", ListenAddr: ":9000"},
		},
		"anyone may sign up": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "OPEN_SIGN_UP": "true"},
			want:        Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", OpenSignUp: true},
		},
		"unclear sign-up setting": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "OPEN_SIGN_UP": "yes"},
			wantError:   "OPEN_SIGN_UP",
		},
		"where people open the page": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "PUBLIC_URL": "https://chat.example.com:8443/"},
			want:        Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", PublicURL: "https://chat.example.com:8443"},
		},
		"email": {
			environment: withMail(nil),
			want: Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", PublicURL: "https://chat.example.com", Mail: Mail{
				Server: "smtp.example.com:587", User: "workbench", Password: "secret-word", From: "Workbench <workbench@example.com>",
			}},
		},
		"email without a password": {
			environment: withMail(map[string]string{"MAIL_USER": "", "MAIL_PASSWORD": ""}),
			want: Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", PublicURL: "https://chat.example.com", Mail: Mail{
				Server: "smtp.example.com:587", From: "Workbench <workbench@example.com>",
			}},
		},
		"email without the page's address": {environment: withMail(map[string]string{"PUBLIC_URL": ""}), wantError: "PUBLIC_URL"},
		"email without a server":           {environment: withMail(map[string]string{"MAIL_SERVER": ""}), wantError: "MAIL_SERVER"},
		"email server without a port":      {environment: withMail(map[string]string{"MAIL_SERVER": "smtp.example.com"}), wantError: "MAIL_SERVER"},
		"email server with a word as port": {environment: withMail(map[string]string{"MAIL_SERVER": "smtp.example.com:abc"}), wantError: "MAIL_SERVER"},
		"email server with a space behind": {environment: withMail(map[string]string{"MAIL_SERVER": "smtp.example.com:587 "}), wantError: "MAIL_SERVER"},
		"email server with a space inside": {environment: withMail(map[string]string{"MAIL_SERVER": "smtp example.com:587"}), wantError: "MAIL_SERVER"},
		"email server with a huge port":    {environment: withMail(map[string]string{"MAIL_SERVER": "smtp.example.com:99999"}), wantError: "MAIL_SERVER"},
		"email server with port 0":         {environment: withMail(map[string]string{"MAIL_SERVER": "smtp.example.com:0"}), wantError: "MAIL_SERVER"},
		"email server as a web address":    {environment: withMail(map[string]string{"MAIL_SERVER": "smtp://me:secret-word@example.com:587"}), wantError: "MAIL_SERVER"},
		"email without a sender":           {environment: withMail(map[string]string{"MAIL_FROM": ""}), wantError: "MAIL_FROM"},
		"email with a broken sender":       {environment: withMail(map[string]string{"MAIL_FROM": "workbench"}), wantError: "MAIL_FROM"},
		"mail user without a password":     {environment: withMail(map[string]string{"MAIL_PASSWORD": ""}), wantError: "MAIL_PASSWORD"},
		"mail password without a user":     {environment: withMail(map[string]string{"MAIL_USER": ""}), wantError: "MAIL_USER"},
		"broken key":                       {environment: map[string]string{"DATABASE_URL": "postgres://x", "SECRETS_KEY": "secret-word"}, wantError: "SECRETS_KEY"},
		"empty limit":                      {environment: map[string]string{"DATABASE_URL": "postgres://x", "FILES_FOLDER": "/files", "FILES_LIMIT_GB": ""}, wantError: "FILES_LIMIT_GB"},
		"empty limit without folder":       {environment: map[string]string{"DATABASE_URL": "postgres://x", "FILES_LIMIT_GB": ""}, wantError: "FILES_LIMIT_GB"},
		"a key for secrets": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "SECRETS_KEY": key.Reveal()},
			want:        Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", SecretsKey: key},
		},
		"a key for secrets in a file": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "SECRETS_KEY_FILE": keyFile},
			want:        Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", SecretsKey: secrets.NewText(key.Reveal() + "\n")},
		},
		"a broken key in a file":     {environment: map[string]string{"DATABASE_URL": "postgres://x", "SECRETS_KEY_FILE": inFile("secret-word")}, wantError: "SECRETS_KEY_FILE is invalid"},
		"an empty file for the key":  {environment: map[string]string{"DATABASE_URL": "postgres://x", "SECRETS_KEY_FILE": inFile("")}, wantError: "SECRETS_KEY_FILE is invalid"},
		"no file for the key":        {environment: map[string]string{"DATABASE_URL": "postgres://x", "SECRETS_KEY_FILE": keyFile + "-2"}, wantError: "SECRETS_KEY_FILE"},
		"a key and a file with one":  {environment: map[string]string{"DATABASE_URL": "postgres://x", "SECRETS_KEY": key.Reveal(), "SECRETS_KEY_FILE": keyFile}, wantError: "both set"},
		"only at an unknown address": {environment: map[string]string{"DATABASE_URL": "postgres://x", "ONLY_PUBLIC_URL": "true"}, wantError: "PUBLIC_URL is not set"},
		"unclear about the address":  {environment: map[string]string{"DATABASE_URL": "postgres://x", "ONLY_PUBLIC_URL": "yes"}, wantError: "ONLY_PUBLIC_URL"},
		"only at one address": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "PUBLIC_URL": "http://127.0.0.1:8080", "ONLY_PUBLIC_URL": "true"},
			want:        Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", PublicURL: "http://127.0.0.1:8080", OnlyPublicURL: true},
		},
		"files": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "FILES_FOLDER": "/files"},
			want:        Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", Files: Files{Folder: "/files", Limit: 10 << 30}},
		},
		"files with a limit": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "FILES_FOLDER": "/files", "FILES_LIMIT_GB": "2"},
			want:        Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", Files: Files{Folder: "/files", Limit: 2 << 30}},
		},
		"a limit without a folder": {environment: map[string]string{"DATABASE_URL": "postgres://x", "FILES_LIMIT_GB": "2"}, wantError: "FILES_FOLDER"},
		"a limit of nothing":       {environment: map[string]string{"DATABASE_URL": "postgres://x", "FILES_FOLDER": "/files", "FILES_LIMIT_GB": "0"}, wantError: "FILES_LIMIT_GB"},
		"a limit with a unit":      {environment: map[string]string{"DATABASE_URL": "postgres://x", "FILES_FOLDER": "/files", "FILES_LIMIT_GB": "2GB"}, wantError: "FILES_LIMIT_GB"},
		"local AI services": {
			environment: map[string]string{"DATABASE_URL": "postgres://x", "AI_LOCAL_SERVICES": "192.168.1.20:11434, [fd00::1]:8000,[::ffff:127.0.0.1]:80", "TOOLS_LOCAL_ADDRESSES": "10.0.0.5:9000"},
			want: Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", AILocalServices: []netip.AddrPort{
				netip.MustParseAddrPort("192.168.1.20:11434"), netip.MustParseAddrPort("[fd00::1]:8000"), netip.MustParseAddrPort("127.0.0.1:80"),
			}, ToolsLocalAddresses: []netip.AddrPort{netip.MustParseAddrPort("10.0.0.5:9000")}},
		},
	}
	for name, address := range map[string]string{
		"a name": "secret-word.example.com:11434", "no port": "192.168.1.20", "port 0": "192.168.1.20:0", "a web address": "http://192.168.1.20:11434",
		"a whole network": "192.168.1.0/24", "a comma too many": "192.168.1.20:11434,", "a network card": "[fe80::1%en0]:11434",
		"every address": "0.0.0.0:11434",
	} {
		environment := map[string]string{"DATABASE_URL": "postgres://x", "AI_LOCAL_SERVICES": address}
		tests["local AI service with "+name] = struct {
			environment map[string]string
			want        Config
			wantError   string
		}{environment: environment, wantError: "AI_LOCAL_SERVICES"}
	}
	tests["programs in front"] = struct {
		environment map[string]string
		want        Config
		wantError   string
	}{environment: map[string]string{"DATABASE_URL": "postgres://x", "TRUSTED_PROXIES": "127.0.0.1, 172.16.0.0/12,fd00::1,::ffff:10.0.0.1"},
		want: Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", TrustedProxies: []netip.Prefix{
			netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("fd00::1/128"), netip.MustParsePrefix("10.0.0.1/32"),
		}}}
	for name, address := range map[string]string{
		"a name": "proxy.example.com", "a port": "127.0.0.1:80", "a comma too many": "127.0.0.1,", "everyone": "0.0.0.0/0", "everyone with IPv6": "::/0",
		"a network card": "fe80::1%en0", "an address inside a network": "172.16.0.1/12", "a word": "true", "IPv4 written as IPv6": "::ffff:10.0.0.0/104",
	} {
		tests["program in front with "+name] = struct {
			environment map[string]string
			want        Config
			wantError   string
		}{environment: map[string]string{"DATABASE_URL": "postgres://x", "TRUSTED_PROXIES": address}, wantError: "TRUSTED_PROXIES"}
	}
	for name, address := range map[string]string{
		"no scheme": "chat.example.com", "another scheme": "ftp://chat.example.com", "no name": "https://",
		"only a port": "https://:443", "a huge port": "https://example.com:99999", "a missing port": "https://example.com:",
		"a folder": "https://example.com/chat", "a question": "https://example.com?a=b", "a code": "https://example.com#a",
		"a password": "https://me:secret-word@example.com", "unreadable": "https://exa mple.com",
	} {
		environment := map[string]string{"DATABASE_URL": "postgres://x", "PUBLIC_URL": address}
		tests["page address with "+name] = struct {
			environment map[string]string
			want        Config
			wantError   string
		}{environment: environment, wantError: "PUBLIC_URL"}
	}
	tests["the source of a changed program"] = struct {
		environment map[string]string
		want        Config
		wantError   string
	}{environment: map[string]string{"DATABASE_URL": "postgres://x", "SOURCE_URL": "https://git.example.com/our-workngn"},
		want: Config{DatabaseURL: "postgres://x", ListenAddr: "127.0.0.1:8080", SourceURL: "https://git.example.com/our-workngn"}}
	for name, address := range map[string]string{"a script": "javascript:alert(1)", "a password": "https://me:secret-word@example.com", "no scheme": "git.example.com"} {
		tests["source with "+name] = struct {
			environment map[string]string
			want        Config
			wantError   string
		}{environment: map[string]string{"DATABASE_URL": "postgres://x", "SOURCE_URL": address}, wantError: "SOURCE_URL"}
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := Load(func(key string) (string, bool) { value, ok := tt.environment[key]; return value, ok })
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("err=%v, want it to mention %s", err, tt.wantError)
				}
				if strings.Contains(err.Error(), "secret-word") {
					t.Fatalf("%q shows a password", err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got=%+v err=%v", got, err)
			}
			if strings.Contains(fmt.Sprintf("%+v", got.SecretsKey), key.Reveal()) {
				t.Fatal("the settings show the key")
			}
		})
	}
}

// withMail returns complete mail settings with some changes.
func withMail(changes map[string]string) map[string]string {
	environment := map[string]string{
		"DATABASE_URL": "postgres://x", "PUBLIC_URL": "https://chat.example.com", "MAIL_SERVER": "smtp.example.com:587",
		"MAIL_USER": "workbench", "MAIL_PASSWORD": "secret-word", "MAIL_FROM": "Workbench <workbench@example.com>",
	}
	maps.Copy(environment, changes)
	return environment
}

func TestMailHosts(t *testing.T) {
	for _, host := range []string{"secret-word@example.com", "smtp/path", "-smtp", "smtp-", "smtp..example.com", ".", "[bad:ip]", "[::1%bad name]", "999.1.1.1", strings.Repeat("a", 64)} {
		c := Config{PublicURL: "https://example.com", Mail: Mail{From: "a@example.com", Server: host + ":587"}}
		if err := c.checkMail(); err == nil || !strings.Contains(err.Error(), "MAIL_SERVER") || strings.Contains(err.Error(), "secret-word") {
			t.Error("expected a safe MAIL_SERVER error")
		}
	}
	for _, host := range []string{"localhost", "mail-2.example.com", "mail_server", "127.0.0.1", "[::1]", "[fe80::1%en0]"} {
		c := Config{PublicURL: "https://example.com", Mail: Mail{From: "a@example.com", Server: host + ":0465"}}
		if err := c.checkMail(); err != nil {
			t.Error(host, err)
		}
	}
}

// The error goes to the log, so it says only which setting is wrong and why.
func TestAKeyInsteadOfItsFileStaysHidden(t *testing.T) {
	key := secrets.NewKey().Reveal()
	for name, value := range map[string]string{"the key": key, "the key with a line": key + "\n", "a folder with it": filepath.Join(t.TempDir(), key), "a broken name": key + "\x00"} {
		settings := map[string]string{"DATABASE_URL": "postgres://x", "SECRETS_KEY_FILE": value}
		_, err := Load(func(name string) (string, bool) { value, ok := settings[name]; return value, ok })
		if err == nil || !strings.Contains(err.Error(), "can't read SECRETS_KEY_FILE: ") || strings.Contains(err.Error(), key) {
			t.Errorf("%s: a wrong error, or one with the key in it", name)
		}
	}
}

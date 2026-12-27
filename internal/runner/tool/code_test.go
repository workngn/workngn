package tool

import (
	"slices"
	"strings"
	"testing"
)

// The keys here are invented, and put together so that no scanner takes them for real ones.
// The public page promises this: known forms of passwords and keys are hidden.
func TestKeysInCodeAreHidden(t *testing.T) {
	t.Parallel()
	c := NewCodeCleaner("/Users/sam", "our-own-key-123")
	invented := strings.Repeat("a1B2", 8)
	for line, want := range map[string]string{
		`+key: gh` + `p_` + invented:                   `+key: [hidden]`,
		`-	client("sk-` + `ant-` + invented + `")`:     `-	client("[hidden]")`,
		`+const apiKey = "` + invented + `"`:           `+const apiKey = "[hidden]"`,
		`+const githubToken: string = '` + invented:    `+const githubToken: string = '[hidden]`,
		`+var token string = "` + invented + `"`:       `+var token string = "[hidden]"`,
		"+	secret := `" + invented + "`":               "+	secret := `[hidden]`",
		`+  "password": "hunter22"`:                    `+  "password": "[hidden]"`,
		`+export DB_PASSWORD=hunter22`:                 `+export DB_PASSWORD=[hidden]`,
		`+url = "postgres://sam:hunter22@example.com"`: `+url = "postgres://sam:[hidden]@example.com"`,
		// Inside a longer text, and in commands.
		`+  "Db": "Server=db;User Id=app;Password=hunter2;"`:  `+  "Db": "Server=db;User Id=app;Password=[hidden];"`,
		`+open("a", "host=db user=app password=x1 dbname=x")`: `+open("a", "host=db user=app password=[hidden] dbname=x")`,
		`+dsn = 'host=db pwd=hunter2'`:                        `+dsn = 'host=db pwd=[hidden]'`,
		`+export db_password=hunter2`:                         `+export db_password=[hidden]`,
		`+mysql -u app --password=hunter2 shop`:               `+mysql -u app --password=[hidden] shop`,
		`+ENV DB_PASSWORD hunter2`:                            `+ENV DB_PASSWORD [hidden]`,
		`+x = "our-own-key-123"`:                              `+x = "[hidden]"`,
		`+open("/Users/sam/code")`:                            `+open("~/code")`,
		"+gh\u200bp_" + invented:                              `+[hidden]`,
	} {
		clean, at := c.Lines([]string{line})
		if clean[0] != want || !slices.Equal(at, []int{0}) {
			t.Errorf("%s\nbecame %s, %v\nwanted %s", line, clean[0], at, want)
		}
	}
	for _, line := range []string{
		`+token := os.Getenv("API_TOKEN")`, `+if key == nil {`, `+	for key, value := range all {`, `+	return token, errors.New("no session")`,
		`+login("app", password=password)`, `+f"host=db password={password}"`, `+Sprintf("password=%s", p)`, `+"password=" + p`, `+mysql --password=$PASSWORD`, `+export db_password=$1`, `+export default tokens`,
		`+API_TOKEN=$OTHER_TOKEN`, `+func auth(password string) bool {`, `-<Row key={one.id} title="A long title" />`, `+tokens = tokens[1:] // the next one`, " ", "+",
	} {
		if clean, at := c.Lines([]string{line}); clean[0] != line || at != nil {
			t.Errorf("normal code became %s, %v", clean[0], at)
		}
	}
}

// In files with settings, values have no quotes. They aren't code, so more is hidden.
func TestKeysInSettingsAreHidden(t *testing.T) {
	t.Parallel()
	c := NewCodeCleaner("/Users/sam")
	for line, want := range map[string]string{
		"+password: correct horse battery":       "+password: [hidden]",
		"+  api_key: hunter22":                   "+  api_key: [hidden]",
		"+db.password=x1":                        "+db.password=[hidden]",
		"+db_password=hunter22":                  "+db_password=[hidden]",
		"+<password>hunter22</password>":         "+<password>[hidden]</password>",
		`-<db:Password type="a">x</db:Password>`: `-<db:Password type="a">[hidden]</db:Password>`,
		"+npmAuthToken: hunter22":                "+npmAuthToken: [hidden]",
	} {
		if clean, at := c.Lines([]string{line}, "config/app.YML", ""); clean[0] != want || len(at) != 1 {
			t.Errorf("%s became %s", line, clean[0])
		}
	}
	for _, line := range []string{"+image: postgres:18", "+<name>Web app</name>", "+timeout = 30", "+    secretKeyRef:", `\ No newline at end of file`} {
		if clean, at := c.Lines([]string{line}, "a.yaml"); clean[0] != line || at != nil {
			t.Errorf("%s became %s", line, clean[0])
		}
	}
	if clean, at := c.Lines([]string{"+	token: value,"}, "a.go"); at != nil {
		t.Errorf("normal code became %s", clean[0])
	}
}

func TestAPrivateKeyOverSeveralLines(t *testing.T) {
	t.Parallel()
	c := NewCodeCleaner("/Users/sam")
	begin, end := "-----BEGIN RSA PRIVATE "+"KEY-----", "-----END RSA PRIVATE "+"KEY-----"
	for _, one := range []struct {
		lines  []string
		hidden []int
	}{
		{[]string{" a", "+" + begin, "+MII", "+x", "+" + end, "+b"}, []int{1, 2, 3, 4}},
		{[]string{"+x := `" + begin, "+MII"}, []int{0, 1}},                                                        // it goes on below what we see
		{[]string{" MII", "-old", "+new", " " + end, " b"}, []int{0, 1, 2, 3}},                                    // it began above
		{[]string{"-" + begin, "-old", "+" + begin, "-" + end, "+new", "+" + end, " b"}, []int{0, 1, 2, 3, 4, 5}}, // two at once
		{[]string{"-" + begin, "+b", "-old", "-" + end}, []int{0, 2, 3}},
	} {
		clean, at := c.Lines(one.lines)
		if !slices.Equal(at, one.hidden) {
			t.Errorf("%q: hidden are %v", one.lines, at)
		}
		for _, i := range at {
			if strings.ContainsAny(clean[i][1:], "MIIoldnewx") && clean[i][1:] != hidden {
				t.Errorf("%q shows %q", one.lines, clean[i])
			}
		}
	}
}

func TestCharactersThatNobodySees(t *testing.T) {
	t.Parallel()
	c := NewCodeCleaner("/Users/sam")
	clean, at := c.Lines([]string{"+if admin\u202e {\u200b", "+\ta\u00a0b\x1b[1m\u3164", "+// schön ✓ ⚠️ 日本", "+\xff"})
	if at != nil || !slices.Equal(clean, []string{"+if admin[U+202E] {[U+200B]", "+\ta[U+00A0]b[U+001B][1m[U+3164]", "+// schön ✓ ⚠️ 日本", "+\uFFFD"}) {
		t.Errorf("%q, %v", clean, at)
	}
	if name := c.Name("a\u202egnp\n.go"); name != "a[U+202E]gnp[U+000A].go" {
		t.Errorf("%q", name)
	}
}

func TestFilesThatHoldSecrets(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		".env": true, "web/.ENV.local": true, "prod.env": true, "certs/server.pem": true, "id_ed25519": true, ".npmrc": true,
		"terraform.tfstate.backup": true, "serviceAccountKey.json": true, "secret.yaml": true, ".yarnrc.yml": true, "home/.docker/config.json": true, ".env-production": true,
		"env.production": true, "x.pem.txt": true, ".env_backup": true, ".kube/config": true, "auth.json": true, "web/config.json": false, "env.d.ts": false, ".env-example": false,
		".env.example": false, "env.go": false, "keys.go": false, "secrets/readme.md": false, "monkey": false,
	} {
		if HoldsSecrets(name) != want {
			t.Errorf("%s: %t", name, !want)
		}
	}
}

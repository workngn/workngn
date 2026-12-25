package tool

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"workbench/internal/visible"
)

// CodeCleaner hides secrets in changed code before it leaves this computer. It can't find everything, and
// the page says so. The wide rules of the log would hide half of normal code, so here a name such as
// "token" counts only before a text in quotes.
type CodeCleaner struct{ hide *Hider }

// NewCodeCleaner needs the person's home folder, and secrets of our own.
func NewCodeCleaner(home string, secrets ...string) CodeCleaner {
	return CodeCleaner{NewHider(home, secrets...)}
}

// codeSecrets are the kinds that look the same everywhere, and those that only code has. Private keys
// go over several lines, see Lines.
var codeSecrets = func() []secret {
	all := slices.DeleteFunc(slices.Clone(knownSecrets), func(s secret) bool {
		return s.instead != hidden && !slices.Contains(s.signs, "bearer") && !slices.Contains(s.signs, "://") || slices.Contains(s.signs, "-----end")
	})
	for _, quote := range []string{`"`, `'`, "`"} {
		// =, :=, => and :, perhaps with a type, and then a text in quotes.
		value := `\\*["']?(?:[ \t]+[\w.\[\]]+)?[ \t]*[=:]{1,3}>?[ \t]*(?:[\w.\[\]]+[ \t]*=[ \t]*)?\\*` + quote + `)[^` + quote + `\n]{6,}`
		all = append(all,
			secret{secretWords, regexp.MustCompile(`(?i)((?:^|[^a-z0-9])` + secretWord + `(?:[_-][a-z0-9_-]*)?` + value), "${1}" + hidden},
			// The same in the middle of a name, such as githubToken.
			secret{secretWords, regexp.MustCompile(`(?i)((?:password|passwd|secret|token|api_?key|access_?key|private_?key)` + value), "${1}" + hidden},
			// password=abc in the middle of such a text, as in the address of a database. A value that begins
			// like {name}, $NAME or %s is only a place for one.
			secret{secretWords, regexp.MustCompile(`(?i)^((?:[^` + quote + `]*` + quote + `[^` + quote + `]*` + quote + `)*[^` + quote + `]*` + quote + `[^` + quote + `]*(?:password|passwd|pwd)[ \t]*=[ \t]*)[^\s"'` + "`" + `;&{$%<][^\s"'` + "`" + `;&]*`), "${1}" + hidden})
	}
	// Commands, and the lines of a Dockerfile.
	const name = `\w*(?:password|passwd|pwd|secret|token|api_?key)\w*`
	all = append(all,
		secret{secretWords, regexp.MustCompile(`(?i)(\bexport[ \t]+` + name + `=)[^\s"'$]\S*`), "${1}" + hidden},
		secret{secretWords, regexp.MustCompile(`(?i)(--[a-z0-9-]*(?:password|passwd|pwd|secret|token|api-?key)[a-z0-9-]*=)[^\s"'` + "`" + `${%<][^\s"'` + "`" + `]*`), "${1}" + hidden},
		secret{secretWords, regexp.MustCompile(`^(\s*ENV[ \t]+(?i:` + name + `)[ \t]+)[^\s"'$]\S*`), "${1}" + hidden})
	// A line as in a file .env, wherever it stands. $NAME only names a value that lies elsewhere.
	return append(all, secret{secretWords, regexp.MustCompile(`^(\s*(?:export |ENV |- )?(?:[A-Z0-9]+_)*(?:KEY|SECRET|TOKEN|PASS|PWD|PASSWORD|CREDENTIALS?|AUTH)(?:_[A-Z0-9]+)*=)[^\s$"'][^\s]{5,}`), "${1}" + hidden})
}()

var (
	keyBegin = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
	keyEnd   = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
)

// Files with settings aren't code, so names without quotes count there too, as in the log. Rather one
// harmless value too many.
var settingsFiles = []string{".yml", ".yaml", ".properties", ".ini", ".conf", ".config", ".cfg", ".cnf", ".toml", ".xml"}

var settingsSecrets = func() []secret {
	const name = `[\w.:-]*(?:password|passwd|passphrase|secret|token|api_?-?key|access_?-?key|private_?-?key|credentials?)[\w.:-]*`
	return append([]secret{
		{secretWords, regexp.MustCompile(`(?i)(<` + name + `(?:\s[^<>]*)?>)[^<]+`), "${1}" + hidden},
		// The whole rest, because a password can have spaces.
		{secretWords, regexp.MustCompile(`(?i)^(\s*(?:- +)?["']?` + name + `["']?\s*[:=]\s*)[^\s].*$`), "${1}" + hidden},
	}, slices.DeleteFunc(slices.Clone(knownSecrets), func(s secret) bool {
		return slices.Contains(s.signs, "-----begin") || slices.Contains(s.signs, "-----end")
	})...)
}()

// Lines cleans one changed place of a file. names are the file's name, and its old one. Each line begins
// with a space, - or +, which stays, and a line with \ says something about the one before. It returns which
// lines have a hidden place, because an agent could write the same words itself.
func (c CodeCleaner) Lines(lines []string, names ...string) (clean []string, hiddenAt []int) {
	rules := codeSecrets
	if slices.ContainsFunc(names, func(name string) bool { return slices.Contains(settingsFiles, strings.ToLower(path.Ext(name))) }) {
		rules = slices.Concat(codeSecrets, settingsSecrets)
	}
	inKey := make([]bool, len(lines))
	for _, other := range []byte{'+', '-'} { // the old text alone, then the new one
		begun := -1
		for i, line := range lines {
			if line == "" || line[0] == other || line[0] == '\\' {
				continue
			}
			begins, ends := keyBegin.FindStringIndex(line), keyEnd.FindStringIndex(line)
			switch {
			case begun < 0 && ends != nil && (begins == nil || ends[0] < begins[0]): // it began above what we see
				for j := range i + 1 {
					inKey[j] = inKey[j] || lines[j] != "" && lines[j][0] != other
				}
			case begun >= 0:
				inKey[i] = true
			}
			if ends != nil {
				begun = -1
			}
			if begins != nil && (ends == nil || ends[0] < begins[0]) {
				begun, inKey[i] = i, true
			}
		}
	}
	for i, line := range lines {
		if line == "" {
			line = " "
		}
		if line[0] == '\\' {
			clean = append(clean, line)
			continue
		}
		text, was := c.line(line[1:], rules)
		if inKey[i] {
			text, was = hidden, true
		}
		clean = append(clean, line[:1]+text)
		if was {
			hiddenAt = append(hiddenAt, i)
		}
	}
	return clean, hiddenAt
}

// line cleans one line, and says if something was hidden in it.
func (c CodeCleaner) line(text string, rules []secret) (string, bool) {
	text = strings.ToValidUTF8(text, "\uFFFD")
	clean := c.secrets(text, rules)
	// Characters that nobody sees could split a secret in two.
	bare := strings.Map(func(r rune) rune {
		if r != '\t' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point)) {
			return -1
		}
		return r
	}, text)
	if bare != text && clean == text && c.secrets(bare, rules) != bare {
		return hidden, true
	}
	return visible.Written(clean), clean != text
}

func (c CodeCleaner) secrets(text string, rules []secret) string {
	text = c.hide.known.Hide(text)
	lower := strings.ToLower(text)
	for _, s := range rules {
		if slices.ContainsFunc(s.signs, func(sign string) bool { return strings.Contains(lower, sign) }) {
			text = s.pattern.ReplaceAllString(text, s.instead)
		}
	}
	return c.hide.person(text)
}

// Name cleans the name of a file.
func (c CodeCleaner) Name(name string) string {
	const most = 400
	name, _ = c.line(name, codeSecrets)
	name = strings.ReplaceAll(name, "\t", "[U+0009]")
	if runes := []rune(name); len(runes) > most {
		name = string(runes[:most]) + "…"
	}
	return name
}

// Files that usually hold secrets. People see their names, but not what is in them.
var secretFiles = []string{".env", ".env.*", "*.env", ".envrc", "*.pem", "*.pem.*", "*.key", "*.p8", "*.p12", "*.pfx", "*.jks", "*.keystore", "*.kdbx", "*.ppk", "id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*",
	".npmrc", ".netrc", ".pypirc", ".pgpass", ".htpasswd", ".git-credentials", "credentials", "credentials.json", "secrets.*", "secret.*", "*.tfvars", "*.tfvars.*", "*.tfstate", "*.tfstate.*",
	".env-*", ".env_*", "env.*", ".yarnrc.yml", "auth.json", "kubeconfig", "service*account*.json", ".docker/config.json", ".kube/config"}

// env.go is normal code, but env.production isn't.
var codeEnds = []string{".go", ".js", ".cjs", ".mjs", ".jsx", ".ts", ".cts", ".mts", ".tsx", ".py", ".rb", ".rs", ".java", ".kt", ".swift", ".php", ".cs", ".c", ".h", ".cpp", ".vue", ".svelte", ".md"}

// HoldsSecrets says if a file with this name usually holds secrets.
func HoldsSecrets(name string) bool {
	name = strings.ToLower(name)
	folder := path.Base(path.Dir(name))
	name = path.Base(name)
	if strings.HasPrefix(name, "env.") && slices.Contains(codeEnds, path.Ext(name)) {
		return false
	}
	for _, example := range []string{"example", "sample", "template"} {
		if strings.HasPrefix(name, ".env") && strings.HasSuffix(name, example) {
			return false
		}
	}
	return slices.ContainsFunc(secretFiles, func(pattern string) bool {
		is, _ := path.Match(pattern, name)
		inFolder, _ := path.Match(pattern, folder+"/"+name)
		return is || inFolder
	})
}

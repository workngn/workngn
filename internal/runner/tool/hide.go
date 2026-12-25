package tool

import (
	"bytes"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const hidden = "[hidden]"

// secret is one kind of text to hide. Most texts hold none of the signs, and looking for those is
// much faster than the pattern.
type secret struct {
	signs   []string // in lower case. Without one of them, the pattern can't match
	pattern *regexp.Regexp
	instead string
}

func looks(pattern string, signs ...string) secret {
	return secret{signs, regexp.MustCompile(pattern), hidden}
}

// Words that make the name of a secret, if they stand alone or between _ and -.
const secretWord = `(?:keys?|secrets?|tokens?|pass|pwd|password|passwd|passphrase|credentials?|auth|authorization)`

var secretWords = []string{"key", "secret", "token", "pass", "pwd", "credential", "auth"}

// named hides the value after such a name and = or :. The name may have quotes, also inside other quotes.
func named(quote, value string) secret {
	return secret{secretWords, regexp.MustCompile(`(?i)((?:^|[^a-z0-9])` + secretWord + `(?:[_-][a-z0-9_-]*)?\\*["']?[ \t]*[=:]{1,3}>?[ \t]*` + quote + `)` + value), "${1}" + hidden}
}

// Secrets that look the same everywhere. This can't find everything, and the page says so.
var knownSecrets = []secret{
	looks(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|\z)`, "-----begin"),
	// The output was cut in the middle of a key. Nobody can say where it began.
	looks(`(?s)\A.*-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`, "-----end"),
	looks(`\bsk-[A-Za-z0-9_-]{16,}`, "sk-"),                                       // Anthropic, OpenAI and others
	looks(`\bgh[pousr]_[A-Za-z0-9]{20,}`, "ghp_", "gho_", "ghu_", "ghs_", "ghr_"), // GitHub
	looks(`\bgithub_pat_[A-Za-z0-9_]{20,}`, "github_pat_"),
	looks(`\bglpat-[A-Za-z0-9_-]{16,}`, "glpat-"),                         // GitLab
	looks(`\bxox[abeoprs]-[A-Za-z0-9-]{10,}`, "xox"),                      // Slack
	looks(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`, "akia", "asia"),                // AWS
	looks(`\bAIza[A-Za-z0-9_-]{35}`, "aiza"),                              // Google
	looks(`\bAQ\.[A-Za-z0-9_.-]{20,}`, "aq."),                             // Google, since 2026
	looks(`\b[rs]k_(?:live|test)_[A-Za-z0-9]{16,}`, "k_live_", "k_test_"), // Stripe
	looks(`\bnpm_[A-Za-z0-9]{30,}`, "npm_"),
	looks(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[\w-]{8,}`, "eyj"), // signed sessions
	// A name and a value, such as API_TOKEN=abc or "password": "abc".
	{[]string{"password", "passwd", "secret", "token", "key"}, regexp.MustCompile(
		`(?i)((?:password|passwd|secret|token|api_?key|access_?key|private_?key)\\*["']?\s*[=:]\s*\\*["']?)[^\s"']{6,}`), "${1}" + hidden},
	// Any name with such a word in it, as in a file .env. Rather one harmless value too many.
	named(`\\*"`, `[^"\n]+`),
	named(`\\*'`, `[^'\n]+`),
	named(`(?:(?:basic|bearer)[ \t]+)?`, `[^\s"'\\][^\s"']*`),
	{secretWords, regexp.MustCompile(`(?i)(--(?:[a-z0-9]+-)*` + secretWord + `(?:-[a-z0-9]+)*[ \t]+)(?:"[^"\n]*"?|'[^'\n]*'?|[^\s"'-]\S*)`), "${1}" + hidden},
	{[]string{"bearer"}, regexp.MustCompile(`(?i)(\bbearer\s+)[A-Za-z0-9._~+/=-]{12,}`), "${1}" + hidden},
	// A password in an address.
	{[]string{"://"}, regexp.MustCompile(`(\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s:/@]*:)[^\s/@]+@`), "${1}" + hidden + "@"},
}

// Hider removes secrets and the person's name from texts before anyone else sees them.
type Hider struct {
	known *Known
	home  string
	name  string         // of the person, as in their home folder
	user  *regexp.Regexp // the person's folder in other spellings
}

// NewHider needs the person's home folder, and secrets that only we know.
func NewHider(home string, secrets ...string) *Hider {
	h := &Hider{known: NewKnown(secrets...), home: home, name: filepath.Base(home)}
	if len(h.name) > 1 {
		h.user = regexp.MustCompile(`((?i:users|home)[/\\-])` + regexp.QuoteMeta(h.name) + `\b`)
	}
	return h
}

func (h *Hider) add(secret string) { h.known.Add(secret) }

// Clean returns plain text without control characters, secrets and the person's name. Control
// characters go first, because they could split a secret in two.
func (h *Hider) Clean(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\r\n", "\n"), "\uFFFD")
	text = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)) {
			return -1
		}
		return r
	}, text)
	text = h.known.Hide(text)
	lower := strings.ToLower(text)
	for _, s := range knownSecrets {
		if slices.ContainsFunc(s.signs, func(sign string) bool { return strings.Contains(lower, sign) }) {
			text = s.pattern.ReplaceAllString(text, s.instead)
		}
	}
	return h.person(text)
}

// Outgoing is for what an agent sends to a tool outside. It hides only what we surely know, because everything
// else must arrive as the agent wrote it. held says that a known secret was in there.
func (h *Hider) Outgoing(text string) (clean string, held bool) {
	clean = h.known.Hide(text)
	return h.person(clean), clean != text
}

// person hides the person's home folder and their name in it.
func (h *Hider) person(text string) string {
	if h.home != "" {
		text = strings.ReplaceAll(text, h.home, "~")
	}
	if h.user != nil && strings.Contains(text, h.name) {
		text = h.user.ReplaceAllString(text, "${1}someone")
	}
	return text
}

// last reads everything, and returns the end of it, clean and at most so long. It holds no more than
// read bytes. The order matters: whoever cuts first can leave half a key that nobody recognizes.
func (h *Hider) last(from io.Reader, read, most int) (text string, cut bool) {
	var kept []byte
	part := make([]byte, 32<<10)
	for {
		n, err := from.Read(part)
		if kept = append(kept, part[:n]...); len(kept) > read {
			kept, cut = append([]byte(nil), kept[len(kept)-read:]...), true
		}
		if err != nil {
			break
		}
	}
	if cut {
		// The first line may begin in the middle of a key.
		_, kept, _ = bytes.Cut(kept, []byte("\n"))
	}
	text, again := lastPart(h.Clean(string(kept)), most)
	return text, cut || again
}

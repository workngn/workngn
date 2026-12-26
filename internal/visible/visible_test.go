package visible

import (
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"Ana":                              "Ana",
		"Ana’s Mac (2) + more":             "Ana’s Mac (2) + more",
		"Zoë Müller-Łukasz":                "Zoë Müller-Łukasz",
		"Ngu\u0302\u0301 (two accents)":    "Ngu\u0302\u0301 (two accents)",
		"山田 太郎":                            "山田 太郎",
		"दीपिका":                           "दीपिका",
		"محمد":                             "محمد",
		"  a \t\n\u00a0\u3000 b ":          "a b",
		"a\u2028\u0085b":                   "a b",
		"a\x1b[2J\r\x07b":                  "a[2J b",
		"a\u3164\uffa0\u115f\u1160b":       "ab", // Korean fillers
		"a\u2800\U0001d159\ufffcb":         "ab", // blank symbols
		"a\u200b\u200d\u202e\u2066\ufeffb": "ab",
		"a\u034f\ufe0f\U000e0100\u180bb":   "ab",
		"\u3164":                           "",
		"a\U00013441\U00013442\U00016fe4b": "ab", // blank hieroglyphs, and a filler
		"a" + strings.Repeat("\u0301", 50): "a\u0301\u0301\u0301",
		"a\xffb":                           "ab",
	} {
		if got := Text(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
		if again := Text(Text(text)); again != Text(text) {
			t.Errorf("%q changes again: %q", text, again)
		}
	}
}

func TestFileName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"صورة 📷.jpg":            "صورة 📷.jpg",
		"📦.txt":                 "📦.txt",
		"Rechnung 500€ ±2°.pdf": "Rechnung 500€ ±2°.pdf",
		"👩🏽\u200d💻 ❤\ufe0f\u200d🔥.png":  "👩🏽\u200d💻 ❤\ufe0f\u200d🔥.png", // one emoji out of several
		"a\u200d\ufe0f\u202egpj.exe":    "agpj.exe",
		"📷\u202e\u200b\u2066gpj.exe":    "📷gpj.exe", // still nothing that turns the text around
		"📷\u200d\u200d\u200d\ufe0f":     "📷\u200d",
		"a\u2800\U0001d159\ufffc\u3164": "a",
		"  a \t\n b ":                   "a b",
	} {
		if got := FileName(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

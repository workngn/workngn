package names

import "testing"

func TestVisible(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"a", "7", "-", "é", "日本語", "한", "😀", "+", "अ", "\u200bAna", "👩\u200d💻", "Ana\u3164",
	} {
		if !Visible(name) {
			t.Errorf("%q can be seen", name)
		}
	}
	for what, name := range map[string]string{
		"nothing": "", "spaces": " \u00a0\u3000", "zero width": "\u200b \u200d", "byte order mark": "\ufeff",
		"soft hyphen": "\u00ad", "word joiner": "\u2060", "writing direction": "\u202e", "variation": "\ufe0f",
		"empty Korean letters": "\u3164\uffa0\u115f\u1160", "braille without dots": "\u2800",
		"an accent alone": "\u0301", "a tag": "\U000e0041", "control": "\x07", "private": "\ue000",
		"place of a picture": "\ufffc", "music without a head": "\U0001d159", "Egyptian blanks": "\U00013441\U00013442",
	} {
		if Visible(name) {
			t.Errorf("%s: %q can't be seen", what, name)
		}
	}
}

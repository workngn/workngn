package accounts

import (
	"strings"
	"testing"
)

func TestAccountNameLimits(t *testing.T) {
	for _, name := range []string{"A", strings.Repeat("🐎", 80)} {
		if err := checkName(name); err != nil {
			t.Errorf("valid name refused: %v", err)
		}
	}
	for _, name := range []string{"", " ", "\u200b", "A\nB", strings.Repeat("🐎", 81)} {
		if err := checkName(name); err == nil || err.Error() != "The name needs a visible character, and at most 80 in all." {
			t.Errorf("name %q: %v", name, err)
		}
	}
}

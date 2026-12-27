package config

import (
	"slices"
	"strings"
)

// Keep this list independent of how far Load gets before a required setting is missing.
var names = []string{
	"DATABASE_URL", "LISTEN_ADDR", "OPEN_SIGN_UP", "PUBLIC_URL", "ONLY_PUBLIC_URL", "PREVIOUS_PUBLIC_URL", "SOURCE_URL",
	"SECRETS_KEY", "SECRETS_KEY_FILE", "FILES_FOLDER", "FILES_LIMIT_GB",
	"MAIL_SERVER", "MAIL_FROM", "MAIL_USER", "MAIL_PASSWORD",
	"AI_LOCAL_SERVICES", "TOOLS_LOCAL_ADDRESSES", "TRUSTED_PROXIES",
}

// Suggest returns a likely correction for a single typo in a setting name.
func Suggest(name string) string {
	if slices.Contains(names, name) {
		return ""
	}
	upper := strings.ToUpper(name)
	for _, known := range names {
		if near(upper, known) {
			return known
		}
	}
	return ""
}

// After the common prefix, allow a missing, extra or replaced letter,
// or two neighboring letters in the wrong order.
func near(a, b string) bool {
	if len(a) < len(b) {
		a, b = b, a
	}
	for len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	if len(a) == len(b)+1 {
		return a[1:] == b
	}
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || a[1:] == b[1:] ||
		len(a) >= 2 && a[0] == b[1] && a[1] == b[0] && a[2:] == b[2:]
}

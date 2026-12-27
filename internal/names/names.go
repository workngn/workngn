// Package names has the rule that every name shares, whatever it names.
package names

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"workbench/internal/visible"
)

// Visible says whether a name has at least one character that people can see. Without one, a person,
// workspace or channel would look like an empty space.
func Visible(name string) bool { return strings.ContainsFunc(name, shows) }

// shows says whether a character shows something by itself. Some letters are only empty space.
func shows(r rune) bool {
	return unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S) &&
		!unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) && !visible.Blank(r)
}

// Clean checks a person, workspace, project or agent name.
func Clean(name string) (string, bool) { return CleanLine(name, 80) }

// CleanLine also serves labels and ticket titles, which have their own limits.
func CleanLine(text string, limit int) (string, bool) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > limit || strings.ContainsFunc(text, unicode.IsControl) || !Visible(text) {
		return "", false
	}
	return text, true
}

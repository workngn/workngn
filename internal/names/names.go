// Package names has the rule that every name shares, whatever it names.
package names

import (
	"strings"
	"unicode"
)

// Visible says whether a name has at least one character that people can see. Without one, a person,
// workspace or channel would look like an empty space.
func Visible(name string) bool { return strings.ContainsFunc(name, visible) }

// blank characters count as letters or signs, but usually look empty: braille without dots, the place of a
// picture, a musical note without a head, and two Egyptian blanks.
const blank = "\u2800\ufffc\U0001d159\U00013441\U00013442"

// visible says whether a character shows something by itself. Some letters are only empty space.
func visible(r rune) bool {
	return unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S) &&
		!unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) && !strings.ContainsRune(blank, r)
}

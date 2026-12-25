// Package visible makes a text from someone else safe to show, for example a person's or a
// computer's name. The server and the runner both use it.
package visible

import (
	"fmt"
	"strings"
	"unicode"
)

// Text returns one line with only characters that a person can see. Others could hide, move or
// recolor text. Some even count as letters but look like a gap, so they could push a part of a
// name to where the next line seems to begin. Every gap becomes a single space.
func Text(text string) string {
	marks := 0
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !visible(r) {
			return -1
		}
		// Accents sit on the letter before them. A pile of them would reach into other lines.
		if !unicode.IsMark(r) {
			marks = 0
		} else if marks++; marks > 3 {
			return -1
		}
		return r
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

// Letters and accents that are blank, although Unicode doesn't mark them so: two hieroglyphs and a
// Khitan filler. Found by looking through all of Unicode 17, by picture and by name.
const blank = "\U00013441\U00013442\U00016fe4"

// visible allows every letter, accent, number and punctuation mark. Of the symbols, it allows only
// those on every keyboard, because some of the others are blank.
func visible(r rune) bool {
	if r < 0x80 {
		return unicode.IsPrint(r)
	}
	return unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P) &&
		!unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) &&
		!strings.ContainsRune(blank, r)
}

// Written keeps a line of code as it is, but writes out every character that nobody could see, such as
// [U+202E]. Some of them make code look different from what it does.
func Written(line string) string {
	clear := func(r rune) bool {
		switch {
		case r == '\t' || r >= ' ' && r < 0x7f:
			return true
		case r == '\uFE0E' || r == '\uFE0F': // they only choose how the emoji before them looks
			return true
		}
		return !unicode.IsControl(r) && !unicode.IsSpace(r) && !strings.ContainsRune(blank, r) &&
			!unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
	}
	if !strings.ContainsFunc(line, func(r rune) bool { return !clear(r) }) {
		return line // as nearly always
	}
	var all strings.Builder
	for _, r := range line {
		if clear(r) {
			all.WriteRune(r)
		} else {
			fmt.Fprintf(&all, "[U+%04X]", r)
		}
	}
	return all.String()
}

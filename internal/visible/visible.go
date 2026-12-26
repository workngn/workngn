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
func Text(text string) string { return line(text, false) }

// FileName is like Text, but keeps the symbols that people have in the names of their files, such as an
// emoji or the sign of a currency. Someone who downloads a file should get the name that it was sent with.
func FileName(name string) string { return line(name, true) }

func line(text string, symbols bool) string {
	marks := 0
	var last rune // the one before, if it stays
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if symbols && (isSymbol(r) || joinsEmoji(last, r)) {
			marks, last = 0, r
			return r
		}
		if !visible(r) {
			return -1
		}
		last = r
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

// Symbols that are blank: an empty Braille cell, a note without a head, and the place of a missing object.
const blankSymbols = "\u2800\U0001d159\ufffc"

func isSymbol(r rune) bool { return unicode.IsSymbol(r) && !strings.ContainsRune(blankSymbols, r) }

// joinsEmoji allows the two hidden characters that make one emoji out of several, or choose its colored
// form. They only stay right after a symbol, where they can't hide or move any text.
func joinsEmoji(last, r rune) bool {
	const joiner, colored = '\u200d', '\ufe0f'
	return r == colored && isSymbol(last) || r == joiner && (isSymbol(last) || last == colored)
}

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

package kimi

import (
	"fmt"
	"strings"
	"unicode"
)

// tomlText writes a text for a TOML file, so that nothing in it can end the text or begin another setting. JSON's way
// isn't enough: it leaves a delete character as it is, which TOML forbids.
func tomlText(text string) string {
	var all strings.Builder
	all.WriteByte('"')
	for _, sign := range text { // what isn't UTF-8 becomes U+FFFD
		switch {
		case sign == '"' || sign == '\\':
			all.WriteByte('\\')
			all.WriteRune(sign)
		case unicode.IsControl(sign): // all of them lie below U+00A0
			fmt.Fprintf(&all, `\u%04X`, sign)
		default:
			all.WriteRune(sign)
		}
	}
	all.WriteByte('"')
	return all.String()
}

// tomlTexts writes a list of texts.
func tomlTexts(texts []string) string {
	var all []string
	for _, text := range texts {
		all = append(all, tomlText(text))
	}
	return "[" + strings.Join(all, ", ") + "]"
}

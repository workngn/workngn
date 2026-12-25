package main

import (
	"embed"
	"errors"
	"os"
	"strings"
)

// Alpine's packages name their license, but don't bring its text. So these are the notices of each one, from its source.
//
//go:embed system
var notices embed.FS

// missing is what the list says about a package that we don't know yet. scripts/image.sh looks for these words.
const missing = "Its license still has to be added to this list. The source has it."

// The long licenses are in the list once, and not with every package.
var longTexts = map[string]string{
	"GPL-2.0-only": "GPL-2.0", "GPL-2.0-or-later": "GPL-2.0", "GPL-3.0-or-later": "GPL-3.0", "MPL-2.0": "MPL-2.0",
}

// systemParts lists the packages of Alpine in the image, from the file in which Alpine itself keeps them. A package that
// we don't know doesn't stop it: whoever builds an own server can't help it when Alpine changes something. The image that
// we publish does stop, in scripts/image.sh.
func systemParts(file string, allowed []string) ([]part, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var parts []part
	long := map[string]bool{}
	for block := range strings.SplitSeq(strings.TrimSpace(string(content)), "\n\n") {
		field := map[string]string{}
		for line := range strings.Lines(block) {
			if name, value, ok := strings.Cut(strings.TrimSpace(line), ":"); ok && field[name] == "" {
				field[name] = value
			}
		}
		if field["P"] == "" || field["o"] == "" || field["c"] == "" {
			return nil, errors.New(file + " isn't Alpine's list of packages")
		}
		found := part{
			name: field["P"], version: field["V"], license: field["L"],
			source: "https://github.com/alpinelinux/aports/tree/" + field["c"] + "/main/" + field["o"],
			texts:  []string{missing},
		}
		notice, err := notices.ReadFile("system/" + field["o"] + ".txt")
		if chosen, ok := need(found.license, allowed); ok && err == nil {
			found.texts = []string{tidy(string(notice))}
			for _, one := range chosen {
				if longTexts[one] != "" {
					long[longTexts[one]] = true
				}
			}
		}
		parts = append(parts, found)
	}
	for _, name := range []string{"GPL-2.0", "GPL-3.0", "MPL-2.0"} {
		if long[name] {
			text, err := standard.ReadFile("texts/" + name + ".txt")
			if err != nil {
				return nil, err
			}
			parts = append(parts, part{name: "The license itself", license: name, texts: []string{tidy(string(text))}})
		}
	}
	return parts, nil
}

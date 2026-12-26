// Command licenses collects the licenses of the software of others inside our programs, because they ask that their
// text comes along. It stops if one isn't in allowed.json. The lists come from the tools that build the programs:
// go list, Vite and cargo, and for the image from Alpine. So nobody keeps them by hand. docs/licenses.md says more.
//
// Run it from the project's folder. GOOS and GOARCH say for which system, as for "go build".
package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"workbench/internal/buildinfo"
)

const usage = `usage: licenses check
       licenses server VERSION FILE   after "vite build" in web/
       licenses image VERSION FILE INSTALLED   the same with the system around it, from Alpine's list of packages
       licenses runner VERSION FILE
       licenses app VERSION FILE [POSTGRES]   needs cargo. With the version of our small Postgres, the app has it and the server inside`

//go:embed allowed.json
var allowedFile []byte

// part is one package of others, with everything it says about its license.
type part struct {
	name, version, license string
	source                 string // where its source is, if the license wants us to say it
	texts                  []string
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	var allowed struct{ Inside, InsideTheAppToo, OnlyForBuildingToo, BesideTheServerToo []string }
	if err := json.Unmarshal(allowedFile, &allowed); err != nil {
		return err
	}
	if len(args) == 1 && args[0] == "check" {
		// Also the libraries that only tests and tools use.
		parts, err := goParts("-test", "./...", "tool")
		if err != nil {
			return err
		}
		return check(parts, slices.Concat(allowed.Inside, allowed.OnlyForBuildingToo))
	}
	image := len(args) == 4 && args[0] == "image"
	withServer := len(args) == 4 && args[0] == "app"
	if len(args) != 3 && !image && !withServer {
		return errors.New(usage)
	}
	var parts []part
	var err error
	add := func(collect func() ([]part, error)) {
		if err == nil {
			var more []part
			more, err = collect()
			parts = append(parts, more...)
		}
	}
	allow := allowed.Inside
	switch args[0] {
	case "server", "image":
		add(func() ([]part, error) { return goParts("./cmd/server") })
		add(pageParts)
		add(fontParts)
	case "runner":
		add(func() ([]part, error) { return goParts("./cmd/runner") })
	case "app":
		allow = slices.Concat(allow, allowed.InsideTheAppToo)
		add(rustParts)
		if withServer {
			allow = append(allow, "PostgreSQL")
			add(func() ([]part, error) { return goParts("./cmd/runner", "./cmd/server") })
			add(pageParts)
			add(func() ([]part, error) {
				text, err := os.ReadFile("cmd/licenses/postgres.txt")
				return []part{{name: "PostgreSQL", version: args[3], license: "PostgreSQL", texts: []string{tidy(string(text))}}}, err
			})
		} else {
			add(func() ([]part, error) { return goParts("./cmd/runner") }) // it's packed into the app
		}
		add(fontParts)
	default:
		return errors.New(usage)
	}
	if err != nil {
		return err
	}
	if err := check(parts, allow); err != nil {
		return err
	}
	if image { // after the check, because these are programs of their own, under more licenses
		more, err := systemParts(args[3], slices.Concat(allowed.Inside, allowed.BesideTheServerToo))
		if err != nil {
			return err
		}
		parts = append(parts, more...)
	}
	return os.WriteFile(args[2], write(args[0], args[1], parts), 0o644)
}

func check(parts []part, allowed []string) error {
	var wrong []string
	for _, p := range parts {
		if _, ok := need(p.license, allowed); !ok {
			wrong = append(wrong, fmt.Sprintf("%s %s: %s", p.name, p.version, cmp.Or(p.license, "an unknown license")))
		} else if len(p.texts) == 0 {
			wrong = append(wrong, fmt.Sprintf("%s %s: it has no text of its license (%s)", p.name, p.version, p.license))
		}
	}
	if wrong != nil {
		return fmt.Errorf("these licenses aren't allowed yet, see docs/licenses.md:\n  %s", strings.Join(wrong, "\n  "))
	}
	return nil
}

// write puts packages with the same text together, because hundreds share a few.
func write(program, version string, parts []part) []byte {
	var out bytes.Buffer
	name := map[string]string{"server": "server", "image": "Docker image", "runner": "runner", "app": "desktop app"}[program]
	fmt.Fprintf(&out, "Workngn's %s, version %s, contains the following software of others.\nThe source of Workngn itself: %s\n",
		name, version, buildinfo.SourceOf(version))
	heads, order := map[string][]string{}, []string{}
	for _, p := range parts {
		text := strings.Join(p.texts, "\n\n")
		if heads[text] == nil {
			order = append(order, text)
		}
		head := strings.TrimSpace(p.name+" "+p.version) + " (" + p.license + ")"
		if p.source != "" {
			head += "\n   Its source: " + p.source
		}
		heads[text] = append(heads[text], head)
	}
	for _, text := range order {
		fmt.Fprintf(&out, "\n%s\n== %s\n\n%s\n", strings.Repeat("=", 80), strings.Join(heads[text], "\n== "), text)
	}
	return out.Bytes()
}

// need says which of the allowed licenses a package comes under. In an expression like "(MIT OR Apache-2.0) AND
// Zlib", one side of OR is enough, and MIT is the simplest.
func need(expression string, allowed []string) ([]string, bool) {
	words := strings.Fields(strings.NewReplacer("(", " ( ", ")", " ) ", "/", " OR ").Replace(expression))
	next := func() string {
		if len(words) == 0 {
			return ""
		}
		word := words[0]
		words = words[1:]
		return word
	}
	var either func() ([]string, bool)
	one := func() ([]string, bool) {
		word := next()
		if word == "(" {
			found, ok := either()
			return found, next() == ")" && ok
		}
		if len(words) > 1 && words[0] == "WITH" { // and an exception, which a person has to read
			next()
			return []string{word + " WITH " + next()}, false
		}
		return []string{word}, slices.Contains(allowed, word)
	}
	both := func() ([]string, bool) {
		found, ok := one()
		for len(words) > 0 && words[0] == "AND" {
			next()
			more, fine := one()
			found, ok = append(found, more...), ok && fine
		}
		return found, ok
	}
	either = func() ([]string, bool) {
		found, ok := both()
		for len(words) > 0 && words[0] == "OR" {
			next()
			if other, fine := both(); fine && (!ok || slices.Equal(other, []string{"MIT"})) {
				found, ok = other, true
			}
		}
		return found, ok
	}
	found, ok := either()
	return found, ok && len(words) == 0
}

// recognize names the license of a Go module, which says it only with its text. Anything unusual stays unknown.
func recognize(text string) string {
	plain := strings.ToLower(strings.Join(strings.Fields(text), " "))
	for _, trap := range []string{"gnu ", "commons clause", "business source", "server side public", "non-commercial", "noncommercial", "mozilla public"} {
		if strings.Contains(plain, trap) {
			return ""
		}
	}
	var found []string
	for _, known := range []struct{ name, words string }{
		{"Apache-2.0", "apache license version 2.0, january 2004"},
		{"BSD-3-Clause", "used to endorse or promote products derived from this software without specific prior written permission"},
		{"ISC", "permission to use, copy, modify, and distribute this software for any purpose with or without fee is hereby granted"},
		{"ISC", "permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted"},
		{"MIT", "permission is hereby granted, free of charge, to any person obtaining a copy of this software and associated documentation files"},
	} {
		if strings.Contains(plain, known.words) {
			found = append(found, known.name)
		}
	}
	return strings.Join(found, " AND ")
}

var licenseFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|copyright|notice|unlicense)`)

// textsIn reads the license files of a package, in the order of their names.
func textsIn(folder string) (names, texts []string, err error) {
	files, err := os.ReadDir(folder)
	if err != nil {
		return nil, nil, err
	}
	for _, file := range files {
		if file.IsDir() || !licenseFile.MatchString(file.Name()) {
			continue
		}
		text, err := os.ReadFile(filepath.Join(folder, file.Name()))
		if err != nil {
			return nil, nil, err
		}
		names, texts = append(names, file.Name()), append(texts, tidy(string(text)))
	}
	return names, texts, nil
}

func tidy(text string) string {
	return strings.Trim(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

func ask(name string, args ...string) ([]byte, error) {
	command := exec.Command(name, args...)
	command.Stderr = os.Stderr
	answer, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return answer, nil
}

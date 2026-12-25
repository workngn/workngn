package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// goParts lists Go itself and every module that the packages use.
func goParts(packages ...string) ([]part, error) {
	root, err := ask("go", "env", "GOROOT", "GOVERSION")
	if err != nil {
		return nil, err
	}
	folder, version, _ := strings.Cut(strings.TrimSpace(string(root)), "\n")
	lines := []string{"Go\t" + strings.TrimPrefix(version, "go") + "\t" + folder}
	const form = `{{with .Module}}{{if not .Main}}{{.Path}}{{"\t"}}{{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}`
	list, err := ask("go", append([]string{"list", "-deps", "-f", form}, packages...)...)
	if err != nil {
		return nil, err
	}
	modules := strings.FieldsFunc(string(list), func(r rune) bool { return r == '\n' })
	slices.Sort(modules)
	var parts []part
	for _, line := range append(lines, slices.Compact(modules)...) {
		field := strings.Split(line, "\t")
		_, texts, err := textsIn(field[2])
		if err != nil {
			return nil, err
		}
		parts = append(parts, part{name: field[0], version: field[1], license: recognize(strings.Join(texts, "\n")), texts: texts})
	}
	return parts, nil
}

// pageParts lists what Vite really packed into the page.
func pageParts() ([]part, error) {
	content, err := os.ReadFile("web/dist/.vite/licenses.json")
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New(`build the page first: "pnpm vite build" in web/`)
	} else if err != nil {
		return nil, err
	}
	var packages []struct{ Name, Version, Identifier, Text string }
	if err := json.Unmarshal(content, &packages); err != nil {
		return nil, err
	}
	if len(packages) == 0 {
		return nil, errors.New("Vite's list of packages is empty")
	}
	var parts []part
	for _, p := range packages {
		found := part{name: p.Name, version: p.Version, license: p.Identifier}
		if text := tidy(p.Text); text != "" {
			found.texts = []string{text}
		}
		parts = append(parts, found)
	}
	return parts, nil
}

// fontParts lists the fonts, which lie in our own folder with their licenses.
func fontParts() ([]part, error) {
	const folder = "web/src/design/fonts"
	files, err := filepath.Glob(folder + "/*-LICENSE.txt")
	if err != nil {
		return nil, err
	}
	fonts, err := filepath.Glob(folder + "/*.woff2")
	if err != nil {
		return nil, err
	}
	if len(files) == 0 || len(files) != len(fonts) {
		return nil, fmt.Errorf("%s has %d fonts, and %d licenses", folder, len(fonts), len(files))
	}
	var parts []part
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		found := part{name: "The font " + strings.TrimSuffix(filepath.Base(file), "-LICENSE.txt"), texts: []string{tidy(string(text))}}
		if strings.Contains(string(text), "SIL OPEN FONT LICENSE Version 1.1") {
			found.license = "OFL-1.1"
		}
		parts = append(parts, found)
	}
	return parts, nil
}

// Some crates name their license, but don't bring its text.
//
//go:embed texts
var standard embed.FS

// rustParts lists the crates of the desktop app for this computer's system, without those that only build it.
func rustParts() ([]part, error) {
	about, err := ask("rustc", "-vV")
	if err != nil {
		return nil, err
	}
	_, system, _ := strings.Cut(string(about), "host: ")
	system, _, _ = strings.Cut(system, "\n")
	content, err := ask("cargo", "metadata", "--manifest-path", "desktop/Cargo.toml", "--format-version", "1", "--locked", "--filter-platform", system)
	if err != nil {
		return nil, err
	}
	var all struct {
		Packages []crate
		Resolve  struct {
			Root  string
			Nodes []struct {
				ID   string
				Deps []struct {
					Pkg   string
					Kinds []struct{ Kind *string } `json:"dep_kinds"`
				}
			}
		}
	}
	if err := json.Unmarshal(content, &all); err != nil {
		return nil, err
	}
	needs := map[string][]string{}
	for _, node := range all.Resolve.Nodes {
		for _, dep := range node.Deps {
			for _, kind := range dep.Kinds {
				if kind.Kind == nil { // not "build" or "dev"
					needs[node.ID] = append(needs[node.ID], dep.Pkg)
				}
			}
		}
	}
	inside, todo := map[string]bool{}, []string{all.Resolve.Root}
	for len(todo) > 0 {
		id := todo[0]
		todo = todo[1:]
		if !inside[id] {
			inside[id] = true
			todo = append(todo, needs[id]...)
		}
	}
	var parts []part
	for _, c := range all.Packages {
		if !inside[c.ID] || c.ID == all.Resolve.Root {
			continue
		}
		found, err := c.part()
		if err != nil {
			return nil, err
		}
		parts = append(parts, found)
	}
	if len(parts) == 0 {
		return nil, errors.New("cargo's list of crates is empty")
	}
	return parts, nil
}

type crate struct {
	ID, Name, Version, License string
	Authors                    []string
	Manifest                   string `json:"manifest_path"`
}

func (c crate) part() (part, error) {
	found := part{name: c.Name, version: c.Version, license: c.License}
	if strings.Contains(c.License, "MPL-2.0") {
		found.source = fmt.Sprintf("https://static.crates.io/crates/%s/%s-%s.crate", c.Name, c.Name, c.Version)
	}
	names, texts, err := textsIn(filepath.Dir(c.Manifest))
	if err != nil {
		return part{}, err
	}
	// Whoever may choose MIT doesn't need the long text of the other license.
	chosen, onlyMIT := need(c.License, []string{"MIT"})
	for i, name := range names {
		if !onlyMIT || strings.Contains(strings.ToUpper(name), "MIT") {
			found.texts = append(found.texts, texts[i])
		}
	}
	if found.texts != nil || texts != nil {
		if found.texts == nil {
			found.texts = texts
		}
		return found, nil
	}
	if !onlyMIT {
		chosen = []string{c.License}
	}
	text, err := standard.ReadFile("texts/" + chosen[0] + ".txt")
	if errors.Is(err, os.ErrNotExist) {
		return found, nil // the check names it
	} else if err != nil {
		return part{}, err
	}
	by := strings.Join(c.Authors, ", ")
	if by == "" {
		by = "its authors"
	}
	found.texts = []string{"Copyright (c) " + by + "\n\n" + tidy(string(text))}
	return found, nil
}

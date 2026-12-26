package srt

import (
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"

	"workbench/internal/runner/area"
	"workbench/internal/runner/tool"
)

// BesideScript starts a program in Sandbox Runtime with one more rule, see there.
//
//go:embed area.mjs
var BesideScript []byte

// Beside returns the arguments for Node that start this program beside a Workngn on this computer. The script goes
// into folder, which no agent may be able to change. The error is ErrMissing if the library isn't there.
func Beside(local area.Local, library, settings, folder string, program ...string) ([]string, error) {
	if _, err := os.Stat(library); err != nil {
		return nil, ErrMissing
	}
	script := filepath.Join(folder, "area.mjs")
	if err := os.WriteFile(script, BesideScript, 0o600); err != nil {
		return nil, err
	}
	return append([]string{script, library, settings, asJSON(local.PortRules()), asJSON(local.Probe())}, program...), nil
}

func asJSON(of any) string {
	text, _ := json.Marshal(of) // only texts, so it never fails
	return string(text)
}

// LibraryOf returns the part of Sandbox Runtime that other programs can use. It lies beside its program.
func LibraryOf(program string) string {
	return filepath.Join(filepath.Dir(tool.Spelled(program)), "index.js")
}

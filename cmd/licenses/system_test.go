package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSystemParts(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "installed")
	const known = "C:Q1\nP:busybox\nV:1.38.0-r9\nL:GPL-2.0-only\no:busybox\nc:abc\nF:bin\n\nP:readline\nV:8\nL:GPL-3.0-or-later\no:readline\nc:abc\n\n"
	const strange = "P:new\nV:1\nL:MIT\no:new\nc:abc\n\nP:zlib\nV:2\nL:Changed\no:zlib\nc:abc\n\n"
	if err := os.WriteFile(file, []byte(known+strange), 0o600); err != nil {
		t.Fatal(err)
	}
	parts, err := systemParts(file, []string{"MIT", "GPL-2.0-only", "GPL-3.0-or-later"})
	if err != nil {
		t.Fatal(err)
	}
	got := string(write("image", "1.2.3", parts))
	for _, want := range []string{
		"Workngn's Docker image, version 1.2.3",
		"== busybox 1.38.0-r9 (GPL-2.0-only)\n   Its source: https://github.com/alpinelinux/aports/tree/abc/main/busybox\n\nCopyright (C) the authors of BusyBox",
		"== The license itself (GPL-2.0)\n", "Version 2, June 1991",
		"== The license itself (GPL-3.0)\n", "Version 3, 29 June 2007",
		"== new 1 (MIT)\n", "/main/zlib\n\n" + missing, // no notices, and a license that changed
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing", want)
		}
	}
	if strings.Contains(got, "(MPL-2.0)") {
		t.Error("a license that nobody needs")
	}
	if err := os.WriteFile(file, []byte("something else"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := systemParts(file, nil); err == nil {
		t.Error("it takes any file")
	}
}

// scripts/image.sh refuses to publish an image whose list has these words.
func TestTheImageLooksForWhatIsMissing(t *testing.T) {
	t.Parallel()
	script, err := os.ReadFile("../../scripts/image.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, words, _ := strings.Cut(string(script), `grep -B 3 "`)
	words, _, _ = strings.Cut(words, `"`)
	if words == "" || !strings.Contains(missing, words) {
		t.Errorf("scripts/image.sh looks for %q", words)
	}
}

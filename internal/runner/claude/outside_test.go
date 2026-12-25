package claude

import (
	"path/filepath"
	"testing"
)

// A pattern can spell ".." in many ways. Whether the real Glob follows them, only a real run can show.
func TestPatternsThatLeave(t *testing.T) {
	t.Parallel()
	copy := filepath.Join(t.TempDir(), "copy")
	for pattern, want := range map[string]bool{
		".{.,x}/**": true, "{.,x}./**": true, "src/.{.,}/.{.,}/*": true, "[.][.]/**": true, ".?/**": true, "?(.)./**": true, "+(.)/**": true, "@(..)/**": true,
		"{a,{b,.}.}/x": true, "{.,[.]}./x": true, ".*/**": true, "a/{b,~/x}": true, "[.": true, "{a,b": true,
		"**/*.go": false, "*.*": false, "**": false, "src/**/*.{ts,tsx}": false, "{src,web}/**/*.test.ts": false, ".github/**": false, "**/.env*": false,
		"[a-z]*.go": false, "app/[id]/page.tsx": false, "?.go": false, "a...b": true, "{web,api}/{a,b}/*.go": false,
	} {
		if got := leaves(copy, pattern); got != want {
			t.Errorf("%s: %v", pattern, got)
		}
	}
	long := ""
	for range 40 {
		long += "{a,b}"
	}
	if !leaves(copy, long) {
		t.Error("nobody can look at so many")
	}
}

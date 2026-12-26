// Package testenv gives runner tests private settings. Only test binaries use it.
package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run belongs after dispatch to child programs. They must keep the environment
// the runner gave them, including the home directory under test.
func Run(m *testing.M, setup ...func()) int {
	home, err := os.MkdirTemp("", "runner Café ")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
		panic(err)
	}
	// Some tests build a program. Without these, Go would look for its caches in the new home, and get every module again.
	if out, err := exec.Command("go", "env", "GOCACHE", "GOMODCACHE").Output(); err == nil {
		if caches := strings.Split(strings.TrimSpace(string(out)), "\n"); len(caches) == 2 {
			os.Setenv("GOCACHE", caches[0])
			os.Setenv("GOMODCACHE", caches[1])
		}
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "GIT_") || strings.HasPrefix(name, "XDG_") ||
			name == "CLAUDE_CONFIG_DIR" || name == "CODEX_HOME" || name == "KIMI_CODE_HOME" ||
			name == "PERL5OPT" || name == "PERL5LIB" || name == "NODE_OPTIONS" || name == "NODE_PATH" ||
			strings.HasPrefix(name, "BASH_FUNC_") || strings.HasPrefix(name, "LC_") {
			if err := os.Unsetenv(name); err != nil {
				panic(err)
			}
		}
	}
	for name, value := range map[string]string{
		"HOME": home, "GIT_CONFIG_GLOBAL": filepath.Join(home, ".gitconfig"),
		"GIT_CONFIG_NOSYSTEM": "1", "LANG": "C", "LC_ALL": "C", "LANGUAGE": "C",
		"GIT_ATTR_NOSYSTEM": "1", "GIT_TERMINAL_PROMPT": "0",
		"SHELL": "/bin/sh", "ENV": "", "BASH_ENV": "", "CDPATH": "", "ZDOTDIR": home,
		"USERPROFILE": home, "APPDATA": home, "LOCALAPPDATA": home,
	} {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}
	for _, prepare := range setup {
		prepare()
	}
	return m.Run()
}

// Need checks only programs used by this test.
func Need(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := exec.LookPath(name); err != nil {
			Missing(t, name, err)
		}
	}
}

func Missing(t *testing.T, name string, err error) {
	t.Helper()
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		t.Fatalf("need %s: %v", name, err)
	}
	t.Skipf("need %s: %v", name, err)
}

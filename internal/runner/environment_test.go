//go:build darwin || linux

package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateRunnerHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || os.Getenv("GIT_CONFIG_NOSYSTEM") != "1" || os.Getenv("GIT_CONFIG_GLOBAL") != filepath.Join(home, ".gitconfig") {
		t.Fatal("runner tests need private home and Git settings")
	}
	if !strings.Contains(filepath.Base(home), "Café ") {
		t.Error("the home name needs a space and an accent")
	}
	for _, name := range []string{"GIT_DIR", "GIT_CONFIG_COUNT", "XDG_CONFIG_HOME", "BASH_ENV", "ENV", "CDPATH"} {
		if os.Getenv(name) != "" {
			t.Errorf("%s reached a test", name)
		}
	}
}

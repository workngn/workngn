package deploy

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Somebody new follows this text step by step, so each command in it has to exist.
func TestContributingMakeCommands(t *testing.T) {
	guide, err := os.ReadFile("../CONTRIBUTING.md")
	if err != nil {
		t.Fatal(err)
	}
	makefile, err := os.ReadFile("../Makefile")
	if err != nil {
		t.Fatal(err)
	}

	commands := regexp.MustCompile("(?m)(?:^|`)make ([a-z0-9-]+)").FindAllStringSubmatch(string(guide), -1)
	if len(commands) < 5 {
		t.Fatalf("found only %d commands, so the guide writes them in another way now", len(commands))
	}
	for _, found := range commands {
		if !strings.Contains(string(makefile), "\n"+found[1]+":") {
			t.Errorf("CONTRIBUTING.md names make %s, and the Makefile has no such command", found[1])
		}
	}
}

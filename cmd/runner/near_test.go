package main

import "testing"

func TestNear(t *testing.T) {
	for _, word := range []string{"folder", "folderss", "foldars", "foldres", "folders"} {
		if !near(word, "folders") || !near("folders", word) {
			t.Error(word)
		}
	}
	for _, word := range []string{"fold", "folderxy", "folxerss", "solderf", ""} {
		if near(word, "folders") {
			t.Error(word)
		}
	}
}

package files

import (
	"os"
	"testing"
)

// ForgetPlace shows what the server keeps of a picture.
func ForgetPlace(t *testing.T, content []byte) []byte {
	name := t.TempDir() + "/picture"
	if err := os.WriteFile(name, content, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := forgetPlace(file); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

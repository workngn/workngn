package files

import (
	"os"
	"testing"
)

// ForgetPlace shows what the server keeps of a picture.
func ForgetPlace(t *testing.T, content []byte) []byte {
	t.Helper()
	got, err := TryForgetPlace(t, content)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TryForgetPlace also shows why a picture is refused.
func TryForgetPlace(t *testing.T, content []byte) ([]byte, error) {
	t.Helper()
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
		return nil, err
	}
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return got, nil
}

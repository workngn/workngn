//go:build darwin || linux

package keychain

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/apikey"
	"workbench/internal/runner/testenv"
)

const key = "sk-ant-api03-made-up_KEY-0123456789"

// The real macOS security program needs the hosted runner's own Keychain.
var hostedHome string

// The test program also plays security. The name says how it behaves.
func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "security":
		os.Exit(pretend(os.Args[1:]))
	case "forgetful": // it says that all is well, but saves nothing
		if os.Args[1] == "-i" {
			os.Exit(0)
		}
		os.Exit(pretend(os.Args[1:]))
	case "locked":
		fmt.Println(key)
		fmt.Fprintln(os.Stderr, key)
		os.Exit(36)
	case "silent": // it waits for a password that nobody types
		time.Sleep(time.Minute)
	}
	if os.Getenv("WORKNGN_REAL_KEYCHAIN") == "yes" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" {
		hostedHome = os.Getenv("HOME")
	}
	os.Exit(testenv.Run(m))
}

// pretend does what security does with these words. The entry lies in a file beside it.
func pretend(words []string) int {
	file := filepath.Join(filepath.Dir(os.Args[0]), "entry")
	name := []string{"-s", "a-test", "-a", account}
	switch {
	case slices.Equal(words, []string{"-i"}):
		lines := bufio.NewScanner(os.Stdin)
		for lines.Scan() {
			added, ours := strings.CutPrefix(lines.Text(), `add-generic-password -U -s a-test -a `+account+` -l "`+label+`" -w `)
			if !ours || strings.Contains(added, " ") || os.WriteFile(file, []byte(added), 0o600) != nil {
				return 2
			}
		}
		return 0
	case len(words) >= 5 && words[0] == "find-generic-password" && slices.Equal(words[1:5], name):
		saved, err := os.ReadFile(file)
		if err != nil {
			return missing
		}
		if len(words) == 6 && words[5] == "-w" {
			fmt.Println(string(saved))
		} else {
			fmt.Println(`keychain: "/Users/ana/Library/Keychains/login.keychain-db"`)
		}
		return 0
	case len(words) == 5 && words[0] == "delete-generic-password" && slices.Equal(words[1:], name):
		if os.Remove(file) != nil {
			return missing
		}
		return 0
	}
	return 2
}

func open(t *testing.T, name string) Keychain {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.Symlink(self, path); err != nil {
		t.Fatal(err)
	}
	return at(path, "a-test")
}

// saveReplaceDelete is what a person does with a key.
func saveReplaceDelete(t *testing.T, k Keychain) {
	t.Helper()
	if there, err := k.Has(t.Context()); there || err != nil {
		t.Errorf("at first: %v, %v", there, err)
	}
	if got, err := apikey.Read(t.Context(), k); got != "" || !errors.Is(err, apikey.ErrNoKey) {
		t.Errorf("at first: %q, %v", got, err)
	}
	for _, one := range []string{key, key + "-newer"} {
		if err := apikey.Save(t.Context(), k, one); err != nil {
			t.Fatal(err)
		}
		if got, err := apikey.Read(t.Context(), k); got != one || err != nil {
			t.Errorf("%q, %v", got, err)
		}
	}
	if there, err := k.Has(t.Context()); !there || err != nil {
		t.Errorf("saved: %v, %v", there, err)
	}
	if err := apikey.Delete(t.Context(), k); err != nil {
		t.Fatal(err)
	}
	if err := apikey.Delete(t.Context(), k); !errors.Is(err, apikey.ErrNoKey) {
		t.Errorf("deleted twice: %v", err)
	}
}

func TestSaveReplaceDelete(t *testing.T) {
	t.Parallel()
	saveReplaceDelete(t, open(t, "security"))
}

// Whatever goes wrong, it never looks like success or like a missing key, and no error holds the key.
func TestWhatGoesWrong(t *testing.T) {
	t.Parallel()
	if err := apikey.Save(t.Context(), open(t, "forgetful"), key); !errors.Is(err, apikey.ErrUnread) {
		t.Errorf("nothing was saved, but: %v", err)
	}
	for _, name := range []string{"locked", "silent"} {
		k := open(t, name)
		if name == "silent" {
			k.limit = 200 * time.Millisecond
		}
		got, readErr := k.Read(t.Context())
		there, hasErr := k.Has(t.Context())
		for _, err := range []error{readErr, hasErr, k.Save(t.Context(), key), k.Delete(t.Context())} {
			if !errors.Is(err, apikey.ErrUnread) || errors.Is(err, apikey.ErrNoKey) || strings.Contains(err.Error(), key) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if got != "" || there {
			t.Errorf("%s: %q, %v", name, got, there)
		}
	}
}

// No test gets the person's Keychain, whatever it asks for.
func TestNeverTheRealOne(t *testing.T) {
	t.Parallel()
	if place := New("workngn-runner"); place != nil {
		t.Error("a test got the real Keychain")
	}
}

// Only on a computer of GitHub, which is thrown away afterwards: the real program and a real Keychain, with a made-up key.
func TestARealKeychain(t *testing.T) {
	if os.Getenv("WORKNGN_REAL_KEYCHAIN") != "yes" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Skip("only on GitHub's computers")
	}
	if !filepath.IsAbs(hostedHome) {
		t.Fatal("missing home for the hosted Keychain test")
	}
	t.Setenv("HOME", hostedHome)
	k := at(real, "a-test-"+strings.ToLower(rand.Text()[:8]))
	defer k.Delete(t.Context())
	saveReplaceDelete(t, k)
}

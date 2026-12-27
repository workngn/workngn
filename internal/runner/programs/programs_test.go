//go:build darwin || linux

package programs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/process"
	"workbench/internal/runner/testenv"
)

// The test program also plays the helper and every tool. The tool's name says what it does.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "helper" {
		os.Exit(process.Helper())
	}
	switch filepath.Base(os.Args[0]) {
	case "git":
		fmt.Println("git version 2.50.1 (Apple Git-155)")
	case "stranger":
		fmt.Println("hello from ana@example.com")
	case "broken":
		fmt.Fprintln(os.Stderr, "ana@example.com")
		os.Exit(3)
	case "endless":
		for {
			fmt.Println(strings.Repeat("x", 1000))
		}
	case "hangs", "parent":
		child := exec.Command("/bin/sleep", "60")
		if err := child.Start(); err != nil {
			panic(err)
		}
		os.WriteFile(os.Getenv("CHILD"), fmt.Append(nil, child.Process.Pid), 0o600)
		if filepath.Base(os.Args[0]) == "hangs" {
			time.Sleep(time.Minute)
		}
		fmt.Println("done")
	default:
		os.Exit(testenv.Run(m))
	}
	os.Exit(0)
}

func self(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// tool returns the path of a pretend tool.
func tool(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.Symlink(self(t), path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAsk(t *testing.T) {
	t.Parallel()
	helper := []string{self(t), "helper"}
	if out, err := Ask(t.Context(), helper, nil, tool(t, "git"), "--version"); err != nil || !strings.HasPrefix(out, "git version") {
		t.Errorf("%q, %v", out, err)
	}
	// What a program prints can name a person, so no error repeats it.
	out, err := Ask(t.Context(), helper, nil, tool(t, "broken"))
	if !errors.Is(err, ErrFailed) || out != "" || strings.Contains(err.Error(), "ana@") {
		t.Errorf("%q, %v", out, err)
	}
	if out, err := Ask(t.Context(), helper, nil, tool(t, "endless")); err == nil || len(out) > mostOutput {
		t.Errorf("%d bytes, %v", len(out), err)
	}
	if _, err := Ask(t.Context(), nil, nil, tool(t, "git")); err == nil {
		t.Error("it started a program without a helper")
	}
}

// Nothing goes on running, whether the program hangs or leaves another one behind.
func TestNothingGoesOnRunning(t *testing.T) {
	t.Parallel()
	for name, hangs := range map[string]bool{"hangs": true, "parent": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			defer cancel()
			file := filepath.Join(t.TempDir(), "child")
			if hangs { // our patience ends once the other program runs
				go func() {
					for text, _ := os.ReadFile(file); len(text) == 0 && ctx.Err() == nil; text, _ = os.ReadFile(file) {
						time.Sleep(20 * time.Millisecond)
					}
					cancel()
				}()
			}
			_, err := Ask(ctx, []string{self(t), "helper"}, []string{"CHILD=" + file}, tool(t, name))
			if hangs != (err != nil) || hangs && !errors.Is(err, ErrNoAnswer) {
				t.Errorf("%v", err)
			}
			var child int
			text, _ := os.ReadFile(file)
			if fmt.Sscan(string(text), &child); child < 2 {
				t.Fatal("it never started another program")
			}
			for start := time.Now(); syscall.Kill(child, 0) == nil; time.Sleep(20 * time.Millisecond) {
				if time.Since(start) > 20*time.Second {
					t.Fatal("the other program goes on running")
				}
			}
		})
	}
}

func TestGit(t *testing.T) {
	t.Parallel()
	helper := []string{self(t), "helper"}
	at := func(path string) func(string) (string, error) {
		return func(string) (string, error) { return path, nil }
	}
	missing := func(string) (string, error) { return "", exec.ErrNotFound }
	if version, tooOld, err := Git(t.Context(), helper, at(tool(t, "git"))); err != nil || tooOld || version != "2.50.1" {
		t.Error(version, tooOld, err)
	}
	if _, _, err := Git(t.Context(), helper, missing); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	for _, name := range []string{"stranger", "broken"} {
		if _, _, err := Git(t.Context(), helper, at(tool(t, name))); err == nil || errors.Is(err, exec.ErrNotFound) || strings.Contains(err.Error(), "ana@") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestGitVersion(t *testing.T) {
	t.Parallel()
	for printed, want := range map[string]struct {
		version string
		tooOld  bool
	}{
		"git version 2.33.8": {"2.33.8", true}, "git version 1.99.0": {"1.99.0", true}, "git version 2.34.0": {"2.34.0", false},
		"git version 2.50.1 (Apple Git-155)": {"2.50.1", false}, "git version 3.0": {"3.0", false}, "git version 2.40.0.windows.1": {"2.40.0", false},
	} {
		if version, tooOld, err := GitVersion(printed); err != nil || version != want.version || tooOld != want.tooOld {
			t.Errorf("%s: %s %v %v", printed, version, tooOld, err)
		}
	}
	// The page and the desktop app have their own sentences.
	for _, file := range []string{"../../../web/src/readiness.ts", "../../../desktop/src/setup.rs"} {
		if text, err := os.ReadFile(file); err != nil || !strings.Contains(string(text), "Agents need "+OldestGit+" or newer.") {
			t.Errorf("%s doesn't name %s: %v", file, OldestGit, err)
		}
	}
}

// On a Mac without Git, starting /usr/bin/git opens a window. So nothing may start it.
func TestTheMacsPlaceholderIsNeverStarted(t *testing.T) {
	t.Parallel()
	apples := t.TempDir()
	for name, ask := range map[string]func(string, ...string) (string, error){
		"nothing installed": func(string, ...string) (string, error) { return "", ErrFailed },
		"deleted since":     func(string, ...string) (string, error) { return apples + "\n", nil },
	} {
		_, err := behindPlaceholder(func(path string, words ...string) (string, error) {
			if path != "/usr/bin/xcode-select" {
				t.Errorf("%s: it started %s", name, path)
			}
			return ask(path, words...)
		})
		if !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	real := filepath.Join(apples, "usr/bin/git")
	os.MkdirAll(filepath.Dir(real), 0o700)
	os.WriteFile(real, nil, 0o700)
	if path, err := behindPlaceholder(func(string, ...string) (string, error) { return apples + "\n", nil }); path != real || err != nil {
		t.Errorf("%q, %v", path, err)
	}
}

func TestWiderPath(t *testing.T) {
	t.Parallel()
	for before, want := range map[string]string{
		"/usr/bin:/bin":          "/usr/bin:/bin:/home/ana/.local/bin:/opt/homebrew/bin:/usr/local/bin",
		"/usr/local/bin:/my/bin": "/usr/local/bin:/my/bin:/home/ana/.local/bin:/opt/homebrew/bin",
		"":                       "/home/ana/.local/bin:/opt/homebrew/bin:/usr/local/bin",
	} {
		if got := WiderPath(before, "/home/ana"); got != want {
			t.Errorf("%q: %q", before, got)
		}
	}
}

// Of several versions of Node, the newest that has a program counts, by number and not by letter.
func TestProgramsFromNvm(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	node := filepath.Join(home, ".nvm/versions/node")
	if path := WiderPath("/bin", home); strings.Contains(path, ".nvm") {
		t.Errorf("without nvm: %s", path)
	}
	for version, file := range map[string]string{"v9.11.2": "claude", "v20.9.0": "claude", "v20.10.0": "claude", "v24.1.0": "node", "system": "claude"} {
		if err := os.MkdirAll(filepath.Join(node, version, "bin"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(node, version, "bin", file), nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if Beside(home, "kimi") {
		t.Error("Kimi isn't there")
	}
	for version, file := range map[string]string{"v22.3.0": "codex", "v18.1.0": "kimi"} {
		if err := os.MkdirAll(filepath.Join(node, version, "bin"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(node, version, "bin", file), nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	path := WiderPath("/bin", home)
	if !strings.HasPrefix(path, "/bin:") || !strings.HasSuffix(path, ":"+filepath.Join(node, "v20.10.0/bin")+":"+filepath.Join(node, "v22.3.0/bin")) || !Beside(home, "kimi") {
		t.Errorf("%s", path)
	}

}

func TestProgramsFromFnm(t *testing.T) {
	t.Parallel()
	for _, root := range []string{".local/share/fnm", "Library/Application Support/fnm"} {
		home := t.TempDir()
		if path := WiderPath("", home); strings.Contains(path, root) {
			t.Fatalf("without fnm: %s", path)
		}
		install := func(folder, tool string) string {
			t.Helper()
			bin := filepath.Join(home, folder, "bin")
			if err := os.MkdirAll(bin, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bin, tool), nil, 0o700); err != nil {
				t.Fatal(err)
			}
			return bin
		}
		fnm := func(version, tool string) string {
			return install(filepath.Join(root, "node-versions", version, "installation"), tool)
		}
		fnm("v20.9.0", "codex")
		codex := fnm("v20.10.0", "codex")
		fnm("v24.0.0", "node")
		fnm("v21.0.0", "kimi")
		if !Beside(home, "kimi") {
			t.Error("missing Kimi in fnm")
		}
		fnm("v99.0.0:extra", "codex")
		if path := WiderPath("", home); !strings.HasSuffix(path, ":"+codex) || strings.Count(path, root) != 1 {
			t.Errorf("from fnm: %s", path)
		}
		claude := install(".nvm/versions/node/v18.0.0", "claude")
		fnm("v22.0.0", "claude")
		if path := WiderPath("/bin", home); !strings.HasPrefix(path, "/bin:") || !strings.HasSuffix(path, ":"+claude+":"+codex) {
			t.Errorf("with nvm: %s", path)
		}
	}
}

package main

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/testenv"
)

// The desktop app crashes, so both pipes close at once. The runner still tells the server no, and
// ends by itself.
func TestTheAppCrashes(t *testing.T) {
	testenv.Need(t, "go")
	answers := make(chan string, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, _ := io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/answer"):
			answers <- string(text)
			w.WriteHeader(204)
		case r.Method == "POST":
			w.WriteHeader(201)
			io.WriteString(w, `{"code":"BKTM-WRZD","secondsLeft":600}`)
		default:
			io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(server.Close)
	program := filepath.Join(t.TempDir(), "workngn-runner")
	if text, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s", text)
	}
	runner := exec.Command(program, "connect", "--app", server.URL)
	runner.Env = []string{"HOME=" + t.TempDir()} // never the real settings folder
	in, err := runner.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := runner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(20*time.Second, func() { runner.Process.Kill() })
	defer timer.Stop()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || !strings.Contains(line, `"code":"BKTM-WRZD"`) {
		t.Fatalf("%q %v", line, err)
	}
	out.Close()
	in.Close()
	if err := runner.Wait(); err != nil {
		t.Errorf("it didn't end by itself: %v", err)
	}
	select {
	case answer := <-answers:
		if !strings.Contains(answer, "false") {
			t.Error(answer)
		}
	default:
		t.Error("the server heard nothing")
	}
}

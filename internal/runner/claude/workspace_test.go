//go:build darwin || linux

package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"workbench/internal/runner/tool"
)

func workspaceJob(t *testing.T, task string) tool.Job {
	job := pretendJob(t, task)
	job.Workspace = &tool.Server{Name: "ours", Command: []string{"/our/program", "tools", "/a/socket"}, Tools: []string{"look", "comment"}}
	return job
}

func TestSettingsForOurTools(t *testing.T) {
	t.Parallel()
	job := workspaceJob(t, "x")
	arguments, err := work{Job: job}.write("/Users/ana")
	if err != nil {
		t.Fatal(err)
	}
	at := slices.Index(arguments, "--mcp-config")
	if at < 0 || !slices.Contains(arguments, "--strict-mcp-config") {
		t.Fatalf("%q", arguments)
	}
	if text, _ := os.ReadFile(arguments[at+1]); string(text) != `{"mcpServers":{"ours":{"args":["tools","/a/socket"],"command":"/our/program","type":"stdio"}}}` {
		t.Errorf("%s", text)
	}
	s := work{Job: job}.settings("/Users/ana")
	if !slices.Contains(s.Permissions.Allow, "mcp__ours__look") || !slices.Contains(s.Permissions.Allow, "mcp__ours__comment") || len(s.Sandbox.Network.AllowUnixSockets) > 0 || s.Sandbox.Network.AllowAllUnixSockets {
		t.Errorf("%+v", s)
	}
}

func TestOnlyOurTools(t *testing.T) {
	t.Parallel()
	all := `"Bash","Read","Edit","Write","mcp__ours__look","mcp__ours__comment"`
	for name, one := range map[string]struct {
		first string
		good  bool
		note  bool
	}{
		"all":             {`{"mcp_servers":[{"name":"ours","status":"connected"}],"tools":[` + all + `]}`, true, false},
		"didn't start":    {`{"mcp_servers":[{"name":"ours","status":"failed"}]}`, true, true},
		"isn't named":     {`{}`, true, true},
		"a second server": {`{"mcp_servers":[{"name":"ours"},{"name":"x"}],"tools":[` + all + `]}`, false, false},
		"another server":  {`{"mcp_servers":[{"name":"x"}]}`, false, false},
		"one tool more":   {`{"mcp_servers":[{"name":"ours"}],"tools":[` + all + `,"mcp__ours__delete"]}`, false, false},
		"one tool less":   {`{"mcp_servers":[{"name":"ours"}],"tools":["Bash","Read","Edit","Write","mcp__ours__look"]}`, false, false},
		"tools of nobody": {`{"tools":[` + all + `]}`, false, false},
		"another's tools": {`{"mcp_servers":[{"name":"ours"}],"tools":["Bash","Read","Edit","Write","mcp__x__look","mcp__x__comment"]}`, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := workspaceJob(t, "first "+one.first)
			events, end := play(t, job)
			if good := end.State == tool.Finished; good != one.good || !good && end.Reason != tool.WrongStart {
				t.Errorf("%+v", end)
			}
			if noted := slices.ContainsFunc(events, func(e tool.Event) bool { return strings.Contains(e.Text, "without them") }); noted != one.note {
				t.Errorf("%+v", events)
			}
			if _, err := os.Stat(filepath.Join(job.Copy, "acted")); (err == nil) != one.good {
				t.Errorf("acted: %v", err)
			}
		})
	}
}

// What our server answered never goes into the log, because its readers may be others.
func TestOurToolsInTheLog(t *testing.T) {
	t.Parallel()
	events, end := play(t, workspaceJob(t, "looks-up"))
	if end.State != tool.Finished {
		t.Fatalf("%+v", end)
	}
	for _, e := range events {
		if strings.Contains(e.Text, "from a channel") || e.Kind == tool.Changed || e.Kind == tool.Output {
			t.Errorf("%+v", e)
		}
	}
	_, end = play(t, pretendJob(t, "looks-up")) // without the tools, it may not even try
	if end.State != tool.Failed || end.Reason != tool.WrongStart {
		t.Errorf("%+v", end)
	}
}

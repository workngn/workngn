//go:build darwin || linux

package claude

import (
	"encoding/json"
	"testing"

	"workbench/internal/runner/tool/tooltest"
)

// Claude Code passes the tests that every coding tool must pass.
func TestLikeEveryTool(t *testing.T) {
	t.Parallel()
	result := func(text string) string {
		line, _ := json.Marshal(object{"result": text})
		return "result " + string(line)
	}
	tasks := map[tooltest.Scene]string{
		tooltest.Good: "good", tooltest.Asks: result("Changed: a\n" + tooltest.Question), tooltest.Repeats: "repeat " + tooltest.Secret,
		tooltest.Garbage: "garbage", tooltest.Long: "huge", tooltest.NoCost: `result {"total_cost_usd":null}`, tooltest.Leaves: "left",
		tooltest.Fails: `result {"is_error":true,"result":"It broke."}`, tooltest.NoResult: "no-result",
		tooltest.NoSignIn: "api-error authentication_failed", tooltest.NoUsage: "api-error rate_limit",
		tooltest.Overspends: `result {"subtype":"error_max_budget_usd","is_error":true,"total_cost_usd":10.1}`,
		tooltest.Works:      "work", tooltest.Stubborn: "stubborn",
		tooltest.OtherFolder: `first {"cwd":"/tmp"}`, tooltest.NoSandbox: `first {"sandbox_enabled":false}`,
		tooltest.Plugin: `first {"plugins":[{"name":"x","path":"/x","source":"x@y"}]}`,
		tooltest.Looks:  "looks", tooltest.LooksOutside: `outside Read {"file_path":"/etc/hosts"}`, tooltest.Changes: "uses Write", tooltest.Hears: "listens during",
	}
	tooltest.All(t, Tool{}, tooltest.Pretend{
		Program: self(t), Helper: []string{self(t), "helper"}, Task: func(scene tooltest.Scene) string { return tasks[scene] },
	})
}

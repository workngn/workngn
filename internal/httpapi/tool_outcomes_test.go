package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/connectedtest"
	"workbench/internal/runner/workspace"
)

func TestConnectedCallOutcomes(t *testing.T) {
	const (
		short   = 400 * time.Millisecond
		success = `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"Listed errors"}]}}`
		unknown = "There was no clear answer, so nobody knows if this happened. Check before you try it again. If you can't check, go on without trying again."
		failure = "The tool says that it didn't work: "
		done    = "Listed errors"
	)
	for _, test := range []struct {
		name    string
		state   api.ToolCallState
		words   string
		timeout bool
	}{
		{"silent", api.ToolCallUnknown, unknown, true},
		{"late", api.ToolCallUnknown, unknown, true},
		{"cut off", api.ToolCallUnknown, unknown, false},
		{"endless stream", api.ToolCallUnknown, unknown, true},
		{"too long", api.ToolCallUnknown, unknown, false},
		{"wrong kind", api.ToolCallUnknown, unknown, false},
		{"null result", api.ToolCallUnknown, unknown, false},
		{"refused", api.ToolCallFailed, failure + "Project archived", false},
		{"action gone", api.ToolCallFailed, failure + "No such action", false},
		{"new field", api.ToolCallFailed, failure + "Missing project", false},
		{"removed", api.ToolCallDone, done, false},
		{"stopped", api.ToolCallDone, done, false},
		{"twenty", api.ToolCallDone, done, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := newCallers(t)
			c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
			c.starts(c.bo)
			c.opens(`"state":"ready"`)
			tool := c.ana.tool
			limit := 4 * time.Second
			if test.timeout {
				limit = short
			}
			c.ana.tools.SetCallLimitForTest(limit)
			count := 1
			if test.name == "twenty" {
				count = 20
			}
			entered := make(chan struct{}, count)
			finished := make(chan struct{})
			finish := sync.OnceFunc(func() { close(finished) })
			release := make(chan struct{})
			free := sync.OnceFunc(func() { close(release) })
			var calls sync.WaitGroup
			defer calls.Wait()
			defer free()
			hold := func() {
				select {
				case entered <- struct{}{}:
				case <-release:
				}
				<-release
			}
			switch test.name {
			case "action gone":
				tool.Offer(connectedtest.Action("close_error", "Closes an error."))
				tool.Does = tool.CheckCall
			case "new field":
				action := connectedtest.Action("list_errors", "Lists the newest errors.")
				schema := action["inputSchema"].(map[string]any)
				schema["properties"].(map[string]any)["project"] = map[string]any{"type": "string"}
				schema["required"] = []string{"id", "project"}
				tool.Offer(action)
				tool.Does = tool.CheckCall
			case "twenty":
				tool.Does = func(_ string, fields map[string]any) any {
					hold()
					return connectedtest.Text(fmt.Sprint(done, " ", fields["id"]))
				}
			default:
				tool.Reply = func(w http.ResponseWriter, r *http.Request) {
					if test.timeout {
						defer finish()
					}
					w.Header().Set("Content-Type", "application/json")
					switch test.name {
					case "silent":
						select {
						case <-r.Context().Done():
						case <-time.After(10 * short):
							t.Error("connection stayed open")
						}
						return
					case "late":
						time.Sleep(3 * short)
					case "cut off":
						w.Header().Set("Content-Length", fmt.Sprint(len(success)))
						io.WriteString(w, success[:len(success)/2])
						return
					case "endless stream":
						w.Header().Set("Content-Type", "text/event-stream")
						tick := time.NewTicker(10 * time.Millisecond)
						defer tick.Stop()
						stop := time.After(10 * short)
						for {
							select {
							case <-r.Context().Done():
								return
							case <-stop:
								t.Error("stream stayed open")
								return
							case <-tick.C:
								io.WriteString(w, ": still working\n\n")
								w.(http.Flusher).Flush()
							}
						}
					case "too long":
						io.WriteString(w, strings.Replace(success, "Listed", strings.Repeat("more ", 1<<20), 1))
						return
					case "wrong kind":
						io.WriteString(w, "<html>Please sign in</html>")
						return
					case "null result":
						io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":null}`)
						return
					case "refused":
						io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[{"type":"text","text":"Project archived"}]}}`)
						return
					case "removed", "stopped":
						hold()
					}
					io.WriteString(w, success)
				}
			}

			c.laptop.client.Timeout = limit + 5*time.Second
			for i := 1; i <= count; i++ {
				calls.Go(func() {
					body := strings.Replace(c.call(i, "list_errors"), "E-1", fmt.Sprintf("E-%d", i), 1)
					start := time.Now()
					reply, err := c.laptop.try("POST", c.path("/calls"), body)
					took := time.Since(start)
					if took > limit+3*time.Second || test.timeout && took < short {
						t.Errorf("call %d took %v", i, took)
					}
					var answer api.ToolCallAnswer
					if err != nil || !strings.HasPrefix(reply, "200 ") || json.Unmarshal([]byte(reply[4:]), &answer) != nil {
						t.Errorf("call %d: no answer from server: %v", i, err)
						return
					}
					want := test.words
					if count > 1 {
						want += fmt.Sprintf(" E-%d", i)
					}
					heard, ok := workspace.Say("Sentry", answer)
					if answer.State != test.state || ok != (test.state == api.ToolCallDone) || !strings.HasSuffix(heard, want) {
						t.Errorf("call %d: state %s, agent heard %.200q", i, answer.State, heard)
					}
				})
			}
			if test.name == "removed" || test.name == "stopped" || count > 1 {
				until := time.After(limit)
				for range count {
					select {
					case <-entered:
					case <-until:
						t.Fatal("calls did not overlap at the tool")
					}
				}
				if test.name == "removed" {
					c.ana.expect("DELETE", c.one()+"?now=true", "", 204, "")
				}
				if test.name == "stopped" {
					c.bo.expect("POST", c.acme+"/runs/"+c.run+"/stop", "", 204, "")
				}
				free()
			}
			calls.Wait()
			// Even after a late success, the log must agree with the agent.
			if test.timeout {
				select {
				case <-finished:
				case <-time.After(12 * short):
					t.Fatal("tool still waiting after the call ended")
				}
			}
			log := c.bo.read("GET", c.acme+"/runs/"+c.run+"/calls", "")
			var list api.ToolCallList
			if !strings.HasPrefix(log, "200 ") || json.Unmarshal([]byte(log[4:]), &list) != nil || len(list.Calls) != count {
				t.Fatal("missing calls on ticket")
			}
			sent := tool.Calls()
			if len(sent) != count {
				t.Errorf("sent %d calls, want %d", len(sent), count)
			}
			all := strings.Join(sent, "\n")
			for i, row := range list.Calls {
				fields := fmt.Sprintf(`{"id":"E-%d"}`, i+1)
				if row.Number != i+1 || row.Tool != "Sentry" || row.Action != "list_errors" || row.Fields != fields || row.State != test.state || row.Reason != nil {
					t.Errorf("wrong ticket entry: %+v", row)
				}
				if strings.Count(all, `"arguments":`+fields) != 1 {
					t.Errorf("expected exactly one call for %s", fields)
				}
			}
		})
	}
}

package connectedtest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ProgramCommand is the first argument that makes a test program play a tool on a person's computer.
const ProgramCommand = "pretend-tool"

// Program plays such a tool on its input and output, until the input ends. The first word says how it behaves:
//
//	newest   it speaks the newest version of the protocol
//	older    it wants a greeting first
//	silent   it speaks an older version, and says nothing to a question that it doesn't know
//	key      it ends, because it has no key
//	child    like newest, but it starts another program that would work for long
//
// The second one is a file. Every call gets a line there, and so does the number of that other program.
func Program(args []string) {
	how, log := args[0], args[1]
	note := func(line string) {
		file, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintln(file, line)
			file.Close()
		}
	}
	switch how {
	case "key":
		fmt.Fprintln(os.Stderr, "Error: PRETEND_API_KEY is required")
		os.Exit(1)
	case "child":
		child := exec.Command("/bin/sleep", "600")
		child.Start()
		note(fmt.Sprint("child ", child.Process.Pid))
		how = "newest"
	}
	greeted := how == "newest"
	lines := bufio.NewScanner(os.Stdin)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var ask struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name   string          `json:"name"`
				Fields json.RawMessage `json:"arguments"`
				Meta   map[string]any  `json:"_meta"`
			} `json:"params"`
		}
		json.Unmarshal(lines.Bytes(), &ask)
		answer := func(what string, value any) {
			text, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *ask.ID, what: value})
			fmt.Println(string(text))
		}
		switch {
		case ask.Method == "notifications/initialized":
			greeted = true
		case ask.ID == nil:
		case ask.Method == "server/discover" && how == "newest":
			fmt.Println("a line of its log, in the wrong place")
			answer("result", map[string]any{"supportedVersions": []string{"2026-07-28"}, "capabilities": map[string]any{}})
		case ask.Method == "initialize" && how != "newest":
			answer("result", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "x", "version": "1"}})
		case !greeted || how == "newest" && ask.Params.Meta["io.modelcontextprotocol/protocolVersion"] != "2026-07-28":
			if how != "silent" {
				answer("error", map[string]any{"code": -32600, "message": "greet me first"})
			}
		case ask.Method == "tools/list":
			answer("result", map[string]any{"tools": []any{Action("read_note", "Reads a note."), Action("write_note", "Writes a note."), Action("hang", "Never answers.")}})
		case ask.Method == "tools/call":
			note(ask.Params.Name + " " + string(ask.Params.Fields))
			if ask.Params.Name == "hang" {
				time.Sleep(time.Hour)
			}
			answer("result", Text("did "+ask.Params.Name+" in "+strings.Join(os.Environ(), " ")))
		default:
			answer("error", map[string]any{"code": -32601, "message": "no"})
		}
	}
}

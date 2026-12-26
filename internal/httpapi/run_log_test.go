package httpapi

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner"
	"workbench/internal/runner/tool"
)

// Write both streams together. Only their individual orders are defined.
func noisyTool(out, problems *io.PipeWriter) {
	defer out.Close()
	go func() {
		defer problems.Close()
		fmt.Fprintln(problems, "warning one")
		fmt.Fprint(problems, "warning two")
	}()
	fmt.Fprint(out, "caf\xc3")
	fmt.Fprint(out, "\xa9\n")
	fmt.Fprintln(out, strings.Repeat("x", 1_000_000)+"END")
	fmt.Fprintln(out, strings.Repeat("busy\r", 1000)+"\x1b[2K\x1b[32mready\x1b[0m")
	time.Sleep(10 * time.Minute)
	fmt.Fprintln(out, "after the pause")
	for i := range 400 {
		fmt.Fprintf(out, "%032768d\n", i)
	}
	fmt.Fprint(out, "why it ended")
}

func TestLogFromToolToPage(t *testing.T) {
	var log runner.RunLog
	// Let the pretend program be silent for ten minutes without slowing the test.
	synctest.Test(t, func(t *testing.T) {
		stdout, out := io.Pipe()
		stderr, problems := io.Pipe()
		go noisyTool(out, problems)
		read := func(from io.Reader, kind tool.Kind) {
			reader := bufio.NewReader(from)
			hide := tool.NewHider("")
			for {
				line, long, err := tool.ReadLine(reader)
				if err == io.EOF {
					return
				}
				if err != nil || long {
					t.Errorf("reading %s: long %v, %v", kind, long, err)
					return
				}
				log.Append(hide.Event(kind, string(line), ""))
			}
		}
		go read(stderr, tool.Note)
		read(stdout, tool.Output)
	})
	ana, bo, acme, general := twoInAcme(t)
	laptop := bo.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	project := ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := acme + "/tickets/" + ana.createTicket(acme+"/projects/"+project, `{"id":"`+newID()+`","title":"Check the log","status":"backlog"}`).Id
	bo.expect("PATCH", ticket, `{"agentId":"`+claude.Id+`"}`, 200, "")
	bo.expect("PATCH", ticket, `{"status":"todo"`+bo.yes(ticket)+`}`, 200, "")
	laptop.expect("PUT", runnerFolders, folderList(approvalOne, project, "app"), 200, "")
	claim := fmt.Sprintf(`{"question":{"start":1,"count":1},"claim":"%s","projects":["%s"],"places":1}`, messageID(7), project)
	laptop.expect("POST", "/api/v1/runner/claims", claim, 200, `"open":true`)
	id := bo.runs(ticket)[0].Id
	attempts := 0
	post := func(batch api.NewRunLog) error {
		attempts++
		if attempts == 3 || attempts == 10 {
			return io.ErrUnexpectedEOF
		}
		data, err := json.Marshal(batch)
		if err != nil {
			t.Fatal(err)
		}
		laptop.expect("POST", "/api/v1/runner/runs/"+id+"/log", string(data), 204, "")
		if attempts == 6 { // saved, but the reply was lost
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	for range 3 {
		if err := log.Send(post); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("attempt %d: %v", attempts, err)
		}
	}
	if err := log.Send(post); err != nil {
		t.Fatal(err)
	}
	var live []api.RunLogLine
	read := func() {
		for {
			path := acme + "/runs/" + id + "/log"
			if len(live) > 0 {
				path += fmt.Sprintf("?after=%d", len(live))
			}
			var page api.RunLog
			if err := json.Unmarshal([]byte(strings.TrimPrefix(ana.read("GET", path, ""), "200 ")), &page); err != nil {
				t.Fatal(err)
			}
			for _, line := range page.Lines {
				if line.Number != len(live)+1 {
					t.Fatal("out of order", line.Number)
				}
				live = append(live, line)
			}
			if !page.More {
				return
			}
			if len(page.Lines) == 0 {
				t.Fatal("empty page with more to come")
			}
		}
	}
	read()
	if len(live) < 200 {
		t.Fatal("missing live lines", len(live))
	}
	log.Finish()
	if err := log.Send(post); err != nil {
		t.Fatal(err)
	}
	read()
	var outputs, warnings []string
	for _, line := range live[:6] {
		if line.Kind == "note" {
			warnings = append(warnings, line.Text)
		} else {
			outputs = append(outputs, line.Text)
		}
	}
	if strings.Join(warnings, "|") != "warning one|warning two" || strings.Join(outputs, "|") != "café|[967235 bytes left out]\n"+strings.Repeat("x", 32765)+"END|ready|after the pause" {
		t.Fatal("wrong tool output")
	}
	next, missing := 0, 0
	for _, line := range live[6 : len(live)-1] {
		if strings.HasPrefix(line.Text, "The log is almost full.") {
			continue
		}
		if line.Kind == "note" {
			if _, err := fmt.Sscanf(line.Text, "%d lines left out because the log is full.", &missing); err != nil {
				t.Fatal(err)
			}
			next += missing
		} else {
			if line.Text != fmt.Sprintf("%032768d", next) {
				t.Fatalf("wrong output at %d", line.Number)
			}
			next++
		}
	}
	if next != 400 || missing == 0 || live[len(live)-1].Text != "why it ended" {
		t.Fatalf("through %d, missing %d", next, missing)
	}
	saved := live
	live = nil
	read()
	if !slices.Equal(live, saved) {
		t.Fatal("reload differs from live log")
	}
}

// Command pretend stands in for the runner in the desktop app's tests. It speaks the same messages,
// but it connects nothing. A test writes down what it should do, and reads what it was asked.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Each command has a list of steps. A step is a message to say, or one of these words:
// "answer" waits for the answer, "hear" for any message, "key" for the made-up key, "stay" waits until it should stop, and
// "crash" ends without a word.
type plan map[string][]json.RawMessage

// Not in one piece, so that a search for the whole key finds only a copy that somebody made.
var madeUp = strings.Join([]string{"sk-ant-api03", "made", "up", "0123456789"}, "-")

// private says what a line is worth in the log. A key never stands there, only whether it is the right one.
func private(line string) string {
	var message struct{ Kind, Key string }
	if json.Unmarshal([]byte(line), &message) != nil || message.Kind != "key" {
		return line
	}
	switch message.Key {
	case "":
		return "no key"
	case madeUp:
		return "the right key"
	}
	return "another key"
}

func main() {
	// When the app is killed, nobody reads our messages. Without this line, writing one would end us at once.
	signal.Ignore(syscall.SIGPIPE)
	folder, err := os.UserConfigDir()
	if err != nil {
		panic(err)
	}
	folder = filepath.Join(folder, "ai.workngn.desktop-test")
	note := func(what string) {
		file, err := os.OpenFile(filepath.Join(folder, "runner.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			panic(err)
		}
		defer file.Close()
		fmt.Fprintln(file, what)
	}
	text, err := os.ReadFile(filepath.Join(folder, "runner.json"))
	if err != nil {
		os.Exit(2) // like a runner that doesn't know --app
	}
	var steps plan
	if err := json.Unmarshal(text, &steps); err != nil {
		panic(err)
	}
	note(fmt.Sprint(os.Args[1:]))

	heard := make(chan string)
	go func() {
		lines := bufio.NewScanner(os.Stdin)
		for lines.Scan() {
			note(private(lines.Text()))
			heard <- lines.Text()
		}
		note("closed")
		close(heard)
	}()
	stop := func() {
		fmt.Println(`{"kind":"ended","reason":"stopped","text":"Stopped."}`)
		time.Sleep(200 * time.Millisecond) // the app must wait for this
		note("stopped in order")
		os.Exit(0)
	}
	command := os.Args[1]
	if os.Args[len(os.Args)-1] == "--delete" {
		command += " --delete"
	}
	for _, step := range steps[command] {
		switch string(step) {
		case `"crash"`:
			os.Exit(3)
		case `"stay"`:
			<-heard
			stop()
		case `"hear"`:
			if line, open := <-heard; !open || line == `{"kind":"stop"}` {
				stop()
			}
		case `"key"`:
			line, open := <-heard
			if !open || line == `{"kind":"stop"}` {
				stop()
			}
			switch private(line) {
			case "no key":
				fmt.Println(`{"kind":"ended","reason":"refused","text":"Nothing was changed."}`)
				os.Exit(1)
			case "another key":
				fmt.Println(`{"kind":"ended","reason":"badKey","text":"This isn't an API key. Nothing was changed."}`)
				os.Exit(1)
			}
		case `"answer"`:
			if line, open := <-heard; !open || line == `{"kind":"stop"}` {
				stop()
			} else if line != `{"kind":"answer","yes":true}` {
				fmt.Println(`{"kind":"ended","reason":"refused","text":"Nothing was connected."}`)
				os.Exit(1)
			}
		default:
			fmt.Println(string(step))
		}
	}
}

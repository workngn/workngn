// Command pretend stands in for the runner in the desktop app's tests, and for the server on this computer. It speaks the same messages,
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
// "slow" takes 4 seconds, "answer" waits for the answer, "hear" for any message, "key" for the made-up key, "stay" waits until it should stop, and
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

// The test app's name, which desktop/build.sh sets. Every copy of the project has another one.
var name string

func main() {
	if name == "" {
		panic("only desktop/build.sh can build this")
	}
	// When the app is killed, nobody reads our messages. Without this line, writing one would end us at once.
	signal.Ignore(syscall.SIGPIPE)
	folder, err := os.UserConfigDir()
	if err != nil {
		panic(err)
	}
	folder = filepath.Join(folder, name)
	files := "runner"
	if len(os.Args) > 1 && os.Args[1] == "local" {
		files = "local"
	}
	note := func(what string) {
		file, err := os.OpenFile(filepath.Join(folder, files+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			panic(err)
		}
		defer file.Close()
		fmt.Fprintln(file, what)
	}
	text, err := os.ReadFile(filepath.Join(folder, files+".json"))
	if err != nil {
		os.Exit(2) // like a runner that doesn't know --app
	}
	var steps plan
	if err := json.Unmarshal(text, &steps); err != nil {
		panic(err)
	}
	command := os.Args[1]
	if files == "local" {
		// Each start can have steps of its own, such as "local 2".
		before, _ := os.ReadFile(filepath.Join(folder, "local.log"))
		if again := fmt.Sprint("local ", strings.Count(string(before), "[local ")+1); steps[again] != nil {
			command = again
		}
		note(fmt.Sprint(os.Args[1 : len(os.Args)-1])) // without the folder, which is different on each computer
	} else {
		note(fmt.Sprint(os.Args[1:]))
	}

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
	if command == "coding-tools" && os.Args[2] != "--app" {
		command += " " + os.Args[2] // connect or disconnect
	}
	if command == "opencode" && os.Args[2] == "key" {
		command += " key"
	}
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
		case `"until the end"`:
			// Closes its output first, like a server that is slow to end.
			for !exists(filepath.Join(folder, "local.end")) {
				time.Sleep(20 * time.Millisecond)
			}
			note("ended")
			os.Stdout.Close()
			time.Sleep(2 * time.Second)
			os.Exit(3)
		case `"slow"`:
			time.Sleep(4 * time.Second)
		case `"until the link"`:
			for !exists(filepath.Join(folder, "local.end")) {
				time.Sleep(20 * time.Millisecond)
			}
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

func exists(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}

package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"workbench/internal/prices"
	"workbench/internal/runner/claude"
	"workbench/internal/runner/process"
)

// The desktop app starts this program too. It gets messages instead of sentences, one JSON object
// on each line, and answers in the same way. No message from here contains a key. The person's API key only comes in.

// ending is an error with a reason that the app can tell apart. The text is for a terminal.
type ending struct{ reason, text string }

func (e ending) Error() string { return e.text }

// What the app shows for each reason. Any other error has the reason "error" and its own text.
var endings = map[string]string{
	"done":             "Done.",
	"stopped":          "The runner was stopped.",
	"refused":          "Nothing was connected.",
	"codeExpired":      "The code no longer works. Nothing was connected.",
	"notConnected":     "This computer isn't connected to a workspace.",
	"alreadyConnected": "This computer already belongs to a workspace.",
	"unfinished":       "A server didn't answer the last yes, so we don't know whether this computer is connected. To find out, connect to it again",
	"alreadyOpen":      "The runner is already open on this computer, perhaps in a terminal.",
	"disconnected":     "This computer was disconnected.",
	"notMember":        "This computer was disconnected, because you aren't in its workspace any more. To connect it again, join with a new invite link first.",
	"takenOver":        "This computer went online somewhere else. If you don't know why, disconnect it.",
	"unsupported":      "Agents can't work on this system yet, only on macOS and Linux. Everything else in this app works.",
	"wrongVersion":     "This app and the server don't understand each other. Update the older one.",
}

type fields map[string]any

// tell sends the app a message. In a terminal it does nothing, as say does nothing for the app.
func (r *Runner) tell(kind string, message fields) {
	if r.app == nil {
		return
	}
	if message == nil {
		message = fields{}
	}
	message["kind"] = kind
	json.NewEncoder(r.out).Encode(message) // ends the line. If the app is gone, listen notices
}

// tellWork sends the whole list of what agents work on: tickets, or a question in a channel. Before quitting, the app asks if there are any.
func (r *Runner) tellWork(tickets ...string) {
	r.tell("work", fields{"tickets": append([]string{}, tickets...)}) // never null
}

// app is what the runner hears from the app.
type app struct {
	challenge string        // binds a local Codex answer to this prompt
	asking    chan struct{} // holds something while a question waits
	answers   chan bool

	askingKey chan struct{} // the same for the API key
	keys      chan string

	askingRules chan struct{} // the same for the rules of a project
	rules       chan typedRules

	askingLimits chan struct{} // the same for the limits of this computer
	limits       chan typedLimits

	askingService chan struct{} // the same for the AI service of OpenCode
	service       chan aiService

	but string // what didn't work, although the command is done
}

// ForApp runs a command for the app. Except after status, its last message says why it ended. The
// words are what follows the command. An error means that it neither worked nor was stopped by the app.
func (r *Runner) ForApp(ctx context.Context, command string, words ...string) error {
	// Without this, the system would end this program at once if the app is gone and we still write.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	r.app = &app{asking: make(chan struct{}, 1), answers: make(chan bool, 1), askingKey: make(chan struct{}, 1), keys: make(chan string, 1),
		askingRules: make(chan struct{}, 1), rules: make(chan typedRules, 1),
		askingLimits: make(chan struct{}, 1), limits: make(chan typedLimits, 1),
		askingService: make(chan struct{}, 1), service: make(chan aiService, 1)}
	if command == "codex-approve" || command == "codex-forget" {
		r.app.challenge = codexChallenge()
	}
	go r.app.listen(r.in, stop)

	err := notHere(command, claude.System())
	if err != nil {
		command = ""
	}
	switch command {
	case "":
	case "status":
		if err = r.Status(); err == nil {
			return nil
		}
	case "run":
		err = r.Run(ctx)
	case "connect":
		err = r.Connect(ctx, words[0], false)
	case "allow":
		err = r.Allow(ctx, words[0], words[1])
	case "folders":
		err = r.Folders(ctx)
	case "forbid":
		err = r.Forbid(ctx, words[0])
	case "rules":
		if len(words) == 0 {
			err = r.Limits(ctx, true)
		} else {
			err = r.Rules(ctx, words[0], true)
		}
	case "check":
		err = r.Check(ctx)
	case "key":
		if len(words) > 0 {
			err = r.DeleteKey(ctx)
		} else {
			err = r.EnterKey(ctx)
		}
	case "kimi": // the words are key, and perhaps --delete
		if len(words) > 1 {
			err = r.DeleteKimiKey(ctx)
		} else {
			err = r.EnterKimiKey(ctx)
		}
	case "opencode": // the words are nothing, --delete, or key with a company or --delete
		switch {
		case len(words) == 0:
			err = r.openCodeAIForApp(ctx)
		case len(words) == 1:
			err = r.ForgetOpenCodeAI(ctx)
		case words[1] == "--delete":
			err = r.DeleteCompanyKey(ctx)
		default:
			err = r.EnterCompanyKey(ctx, prices.Company(words[1]))
		}
	case "codex-approve", "codex-forget":
		err = r.appCodex(ctx, command, words)
	case "coding-tools":
		switch {
		case len(words) == 0:
			err = r.CodingTools(ctx)
		case words[0] == "connect":
			err = r.ConnectCodingTools(ctx, words[1:]...)
		default:
			err = r.DisconnectCodingTool(ctx, words[1])
		}
	default:
		err = errors.New("the app can't use this command")
	}
	var known ending
	if !errors.As(err, &known) {
		known.reason = "error"
	}
	if err == nil && command != "run" && command != "connect" {
		known.reason = "done" // also if the app stopped it a moment too late
	} else if err == nil || ctx.Err() != nil && (known.reason == "refused" || known.reason == "error") {
		known.reason, err = "stopped", nil
	}
	text := endings[known.reason]
	if text == "" {
		text = Sentence(err)
	}
	if known.reason == "refused" && command == "allow" {
		text = "Nothing was allowed."
	}
	if known.reason == "refused" && (command == "codex-approve" || command == "codex-forget" || command == "key" || command == "kimi" || command == "opencode") {
		text = "Nothing was changed."
	}
	if known.reason == "done" && r.app.but != "" {
		text += " " + r.app.but
	}
	if computer, _ := r.store.load(); known.reason == "unfinished" && computer != nil {
		text += ": " + computer.Server
	}
	if errors.Is(err, errNoHTTPS) {
		text = "This address has no https, so others on the network could read this computer's secret key."
	}
	r.tell("ended", fields{"reason": known.reason, "text": text})
	return err
}

// notHere refuses what is no use on a system where agents can't work at all, such as Windows. So the app never
// connects such a computer, and says why. The check has an answer of its own.
func notHere(command string, system error) error {
	if errors.Is(system, process.ErrNotHere) && command != "check" {
		return ending{"unsupported", process.ErrNotHere.Error()}
	}
	return nil
}

// Sentence makes an error's text ready to show.
func Sentence(err error) string {
	text := err.Error()
	return strings.ToUpper(text[:1]) + text[1:] + "."
}

// listen reads what the app sends. When the app stops the runner, or is gone, it calls stop. It
// ignores what it doesn't know, because a newer app may send more.
func (a *app) listen(in io.Reader, stop func()) {
	defer stop()
	lines := bufio.NewReader(in)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			return // half a line at the end doesn't count
		}
		var message struct {
			Kind      string       `json:"kind"`
			Challenge string       `json:"challenge"`
			Yes       bool         `json:"yes"`
			Key       string       `json:"key"`
			Rules     *typedRules  `json:"rules"`
			Limits    *typedLimits `json:"limits"`
			Service   *aiService   `json:"service"`
		}
		if json.Unmarshal(line, &message) != nil {
			continue
		}
		switch message.Kind {
		case "stop":
			return
		case "answer":
			select {
			case <-a.asking:
				a.answers <- message.Yes && message.Challenge == a.challenge
			default: // nobody asked
			}
		case "rules":
			if message.Rules == nil {
				continue
			}
			select {
			case <-a.askingRules:
				a.rules <- *message.Rules
			default: // nobody asked
			}
		case "limits":
			if message.Limits == nil {
				continue
			}
			select {
			case <-a.askingLimits:
				a.limits <- *message.Limits
			default: // nobody asked
			}
		case "service":
			if message.Service == nil {
				continue
			}
			select {
			case <-a.askingService:
				a.service <- *message.Service
			default: // nobody asked
			}
		case "key":
			select {
			case <-a.askingKey:
				a.keys <- message.Key
			default: // nobody asked
			}
		}
	}
}

// askApp sends a question and waits for the app's answer.
func (r *Runner) askApp(ctx context.Context, kind string, question fields) bool {
	r.app.asking <- struct{}{}
	r.tell(kind, question)
	select {
	case <-ctx.Done():
		return false
	case yes := <-r.app.answers:
		return yes && ctx.Err() == nil
	}
}

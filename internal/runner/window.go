package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"workbench/internal/visible"
)

// window asks the person questions. Nothing typed before a question can count as its answer.
//
// A terminal keeps what was typed until someone reads it. So the window empties it at each
// question, and reads only afterwards. Other input can't be emptied, so the window reads it from
// the start, and remembers what is older than the question.
type window struct {
	in       io.Reader
	out      io.Writer
	terminal *os.File // nil for other input. Then the rest is needed

	mu         sync.Mutex
	line       []byte // what was typed since the last Enter
	early      bool   // a part of the line is older than the question
	asking     bool
	ended      bool // no more answers possible
	redirected bool

	answers chan string // closed when the input ends
}

const longest = 1024 // characters in one line. A terminal on a Mac takes no more either

func openWindow(in io.Reader, out io.Writer) *window {
	w := &window{in: in, out: out, answers: make(chan string, 1)}
	// A program may exchange questions and answers over two live pipes.
	// Never ask someone at a keyboard to answer a question they can't see.
	if file, ok := out.(*os.File); ok && columns(file) == 0 && !(pipe(in) && pipe(out)) {
		w.redirected = true
		return w
	}
	if file, ok := in.(*os.File); ok && forgetTyped(file) {
		w.terminal = file
	} else {
		go w.read()
	}
	return w
}

func pipe(stream any) bool {
	file, ok := stream.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&(os.ModeNamedPipe|os.ModeSocket) != 0
}

func (w *window) read() {
	defer close(w.answers)
	typed := make([]byte, 256)
	for {
		n, err := w.in.Read(typed)
		w.mu.Lock()
		for _, char := range typed[:n] {
			if char != '\n' {
				if len(w.line) < longest {
					w.line = append(w.line, char)
				}
				continue
			}
			if w.asking {
				answer := string(w.line)
				if w.early {
					answer = ""
				}
				w.asking = false
				w.answers <- answer
			}
			w.line, w.early = nil, false
		}
		w.mu.Unlock()
		if err != nil {
			return // half a line at the end is no answer
		}
	}
}

// settle is how long something typed before a question may take to arrive here.
const settle = 50 * time.Millisecond

// isYes asks a question and waits for the answer. Anything but yes is a no: another word, an empty
// line, closed input, or a line that began before the question.
//
// First it shows the question, and throws away what still arrives. Only then does it ask for the
// yes. So whatever counts was typed when the question was already there.
func (w *window) isYes(ctx context.Context, question string) bool {
	answer, ok := w.answer(ctx, question, " Type yes to continue, or press Enter to cancel: ")
	return ok && strings.EqualFold(strings.TrimSpace(answer), "yes")
}

// answer asks in the same way, and returns the line. It returns false if the input or ctx ended.
func (w *window) answer(ctx context.Context, question, prompt string) (string, bool) {
	if w.redirected {
		w.ended = true
		fmt.Fprintln(w.out, "Can't ask here. The output isn't a terminal.")
		return "", false
	}
	if cols := screenWidth(w.out); cols > 0 {
		var used int
		question, used = onScreen(question, cols)
		if strings.HasPrefix(prompt, " ") && used+len(prompt) > cols {
			prompt = "\n" + prompt[1:]
		}
	}
	fmt.Fprint(w.out, question)
	time.Sleep(settle)
	answers := w.answers
	if w.terminal != nil {
		forgetTyped(w.terminal) // also half a line
		answers = make(chan string, 1)
		go func() {
			defer close(answers)
			if line, whole := readLine(w.terminal); whole {
				answers <- line
			}
		}()
	} else {
		w.mu.Lock()
		w.early, w.asking = len(w.line) > 0, true
		w.mu.Unlock()
	}
	fmt.Fprint(w.out, prompt)
	select {
	case <-ctx.Done():
	case answer, ok := <-answers:
		if ctx.Err() == nil {
			w.ended = !ok
			return answer, ok
		}
	}
	fmt.Fprintln(w.out, "\nInterrupted. The answer is no.")
	return "", false
}

// cancelled distinguishes a missing answer from a deliberate no.
func (w *window) cancelled(err error) error {
	if w.redirected {
		return fmt.Errorf("output is redirected, so %w. Run the command again in a terminal", err)
	}
	if w.ended {
		return fmt.Errorf("input ended before Enter, so %w. Run the command again and answer in the terminal", err)
	}
	return fmt.Errorf("%w. Run the command again when you are ready", err)
}

// readLine returns the next line from a terminal, which passes on one line at a time. Input that
// ends without Enter is no answer.
func readLine(terminal *os.File) (string, bool) {
	typed := make([]byte, longest)
	n, _ := terminal.Read(typed)
	return strings.CutSuffix(string(typed[:n]), "\n")
}

// quoted shows a name from someone else. The quotes show where it ends, so whatever it says can't
// look like something that we say. It is short enough to stay on its line. A longer one keeps its
// beginning and its end, because names often differ only there.
func quoted(name string) string {
	runes := []rune(visible.Text(name))
	if len(runes) > 30 {
		runes = slices.Concat(runes[:18], []rune("…"), runes[len(runes)-11:])
	}
	return fmt.Sprintf("%q", string(runes))
}

// showEmail shows unusual letters as codes, because some look exactly like normal ones.
func showEmail(email string) string {
	var shown strings.Builder
	for _, r := range email {
		if r > ' ' && r < 0x7f {
			shown.WriteRune(r)
		} else {
			fmt.Fprintf(&shown, "\\u%04x", r)
		}
	}
	return shown.String()
}

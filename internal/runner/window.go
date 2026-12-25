package runner

import (
	"context"
	"fmt"
	"io"
	"os"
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

	mu     sync.Mutex
	line   []byte // what was typed since the last Enter
	early  bool   // a part of the line is older than the question
	asking bool

	answers chan string // closed when the input ends
}

const longest = 1024 // characters in one line. A terminal on a Mac takes no more either

func openWindow(in io.Reader, out io.Writer) *window {
	w := &window{in: in, out: out, answers: make(chan string, 1)}
	if file, ok := in.(*os.File); ok && forgetTyped(file) {
		w.terminal = file
	} else {
		go w.read()
	}
	return w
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
	answer, ok := w.answer(ctx, question, " Type yes: ")
	return ok && strings.EqualFold(strings.TrimSpace(answer), "yes")
}

// answer asks in the same way, and returns the line. It is empty after closed input or a line that began
// before the question. It returns false if ctx ended.
func (w *window) answer(ctx context.Context, question, prompt string) (string, bool) {
	fmt.Fprint(w.out, question)
	time.Sleep(settle)
	answers := w.answers
	if w.terminal != nil {
		forgetTyped(w.terminal) // also half a line
		answers = make(chan string, 1)
		go func() { answers <- readLine(w.terminal) }()
	} else {
		w.mu.Lock()
		w.early, w.asking = len(w.line) > 0, true
		w.mu.Unlock()
	}
	fmt.Fprint(w.out, prompt)
	select {
	case <-ctx.Done():
		return "", false
	case answer := <-answers:
		return answer, true
	}
}

// readLine returns the next line from a terminal, which passes on one line at a time. Input that
// ends without Enter is no answer.
func readLine(terminal *os.File) string {
	typed := make([]byte, longest)
	n, _ := terminal.Read(typed)
	line, whole := strings.CutSuffix(string(typed[:n]), "\n")
	if !whole {
		return ""
	}
	return line
}

// quoted shows a name from someone else. The quotes show where it ends, so whatever it says can't
// look like something that we say. It is short enough to stay on its line.
func quoted(name string) string {
	runes := []rune(visible.Text(name))
	if len(runes) > 30 {
		runes = append(runes[:29:29], '…')
	}
	return fmt.Sprintf("%q", string(runes))
}

// showEmail shows unusual letters as codes, because some look exactly like normal ones. Of a long
// address, it shows the start and the end, so it stays on its line.
func showEmail(email string) string {
	var shown strings.Builder
	for _, r := range email {
		if r > ' ' && r < 0x7f {
			shown.WriteRune(r)
		} else {
			fmt.Fprintf(&shown, "\\u%04x", r)
		}
	}
	text := shown.String()
	if len(text) > 60 {
		text = text[:28] + "..." + text[len(text)-29:]
	}
	return text
}

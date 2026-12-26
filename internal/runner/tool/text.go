package tool

import (
	"bufio"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"workbench/internal/visible"
)

const (
	mostText   = 32 << 10 // how much of a text an event shows
	mostRead   = 1 << 20  // how much of a text we look at. More would take too long
	mostLine   = 16 << 20 // the longest message. Longer ones are skipped
	mostErrors = 4 << 10
)

// Event makes an event of a text: clean, without our word for a question, and only its end if it's too long.
func (h *Hider) Event(kind Kind, text, word string) Event {
	e := Event{Kind: kind}
	if kind == Said {
		text, _ = TakeQuestion(text, word)
	}
	text, e.Cut = h.last(strings.NewReader(text), mostRead, mostText)
	e.Text = strings.TrimRight(text, "\n\t ")
	return e
}

// Short makes one line of a text from outside.
func Short(text string) string {
	const most = 300
	text = visible.Text(text)
	if runes := []rune(text); len(runes) > most {
		text = string(runes[:most]) + "…"
	}
	return text
}

func lastPart(text string, most int) (string, bool) {
	if len(text) <= most {
		return text, false
	}
	text = text[len(text)-most:]
	for len(text) > 0 && !utf8.RuneStart(text[0]) {
		text = text[1:]
	}
	return text, true
}

// ReadLine reads one line of what a tool writes. If it's far too long, the line is left out.
func ReadLine(from *bufio.Reader) (line []byte, tooLong bool, err error) {
	return readLine(from, mostLine)
}

func readLine(from *bufio.Reader, most int) (line []byte, tooLong bool, err error) {
	line, tooLong, err = readPrefix(from, most)
	if tooLong {
		line = nil
	}
	return line, tooLong, err
}

// ReadLinePrefix keeps the start of an oversized line so a server can find the request ID.
// It still reads through the end of the line.
func ReadLinePrefix(from *bufio.Reader) (line []byte, tooLong bool, err error) {
	return readPrefix(from, mostLine)
}

func readPrefix(from *bufio.Reader, most int) (line []byte, tooLong bool, err error) {
	for {
		part, err := from.ReadSlice('\n')
		if len(line)+len(part) > most {
			part, tooLong = part[:most-len(line)], true
		}
		line = append(line, part...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil && (len(line) == 0 && !tooLong || err != io.EOF) {
			return nil, false, err
		}
		if tooLong {
			return line, true, nil
		}
		return []byte(strings.TrimSpace(string(line))), false, nil
	}
}

const mostCommands = 5

// Count notes a command that ran to its end.
func (d *Did) Count(text string, failed bool) {
	d.Ran++
	d.ChangedAfter = false
	d.Commands = append(slices.DeleteFunc(d.Commands, func(c Command) bool { return c.Text == text }), Command{text, failed})
	d.Commands = d.Commands[max(0, len(d.Commands)-mostCommands):]
}

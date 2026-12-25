package tool

import (
	"encoding/json"
	"strings"
)

// An agent never waits for a person, because then its tool would cost time and could lose its work. If
// it needs an answer, it ends with one last line: the word of this start, which nobody else can know, and
// the question as JSON. An answer starts it again later. It asks for a command in the same way.

const (
	mostAsked   = 2000 // characters. The server keeps no more either
	mostChoices = 4
	mostChoice  = 200
)

// TakeQuestion takes the question out of the agent's last message. rest is what people read, without the word.
// If the last line isn't a proper question, there is none, and people read the line as it is.
func TakeQuestion(text, word string) (rest string, asked *Question) {
	if word == "" || !strings.Contains(text, word) {
		return text, nil
	}
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.Trim(lines[i], "` \t\r")
		if line == "" {
			continue // also the end of a block of code
		}
		found, ours := strings.CutPrefix(line, word)
		var body struct {
			Question string   `json:"question"`
			Choices  []string `json:"choices"`
			Command  string   `json:"command"`
			Reason   string   `json:"reason"`
		}
		ours = ours && json.Unmarshal([]byte(found), &body) == nil
		if command := strings.TrimSpace(body.Command); ours && command != "" {
			// Never cut: what people see must be what would run. Whoever asks them refuses a long one.
			asked = &Question{Text: atMost(body.Reason, mostAsked), Command: command}
			lines = lines[:i]
		} else if ours && strings.TrimSpace(body.Question) != "" {
			asked = &Question{Text: atMost(body.Question, mostAsked)}
			for _, choice := range body.Choices[:min(len(body.Choices), mostChoices)] {
				asked.Choices = append(asked.Choices, atMost(choice, mostChoice))
			}
			lines = lines[:i]
		}
		break
	}
	return strings.ReplaceAll(strings.Join(lines, "\n"), word, ""), asked
}

func atMost(text string, most int) string {
	runes := []rune(strings.TrimSpace(text))
	return string(runes[:min(len(runes), most)])
}

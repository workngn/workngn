package main

import (
	"strings"
	"testing"
)

func answerFor(t *testing.T, want int, args ...string) string {
	t.Helper()
	var out, problems strings.Builder
	code := run(t.Context(), args, nil, &out, &problems)
	answer, other := out.String(), problems.String()
	if want == 2 {
		answer, other = other, answer
	}
	if code != want || other != "" {
		t.Fatalf("%v: code %d or wrong output stream", args, code)
	}
	for line := range strings.Lines(answer) {
		if len(strings.TrimSuffix(line, "\n")) > 80 {
			t.Errorf("%v: long line %q", args, line)
		}
	}
	return answer
}

func TestEveryCommandHasHelp(t *testing.T) {
	commands := strings.Fields("connect run allow forbid folders check rules coding-tools tools copies status disconnect version help")
	list := answerFor(t, 0, "help")
	rows := map[string]string{}
	name := ""
	for line := range strings.Lines(list) {
		if !strings.HasPrefix(line, "  ") {
			name = ""
			continue
		}
		if line[2] != ' ' {
			name = strings.Fields(line)[0]
		}
		rows[name] += line
	}
	if len(rows) != len(commands) {
		t.Errorf("unexpected command list: %v", rows)
	}
	for _, command := range commands {
		got := answerFor(t, 0, "help", command)
		if got == "" || got != rows[command] {
			t.Errorf("wrong help for %s", command)
		}
	}
}

func TestOnlyRelevantUsage(t *testing.T) {
	if !strings.Contains(answerFor(t, 0, "help", "forbid"), "folder") {
		t.Error("forbid needs to explain what it takes back")
	}
	for _, args := range [][]string{{"allow", "APP"}, {"tools", "show"}, {"rules", "APP", "extra"}, {"help", "allow", "extra"}} {
		got := answerFor(t, 2, args...)
		usage := answerFor(t, 0, "help", args[0])
		reason, ok := strings.CutPrefix(got, usage)
		if !ok || strings.TrimSpace(reason) == "" || strings.Count(reason, "\n") != 1 {
			t.Errorf("%s: expected its help then the reason", args[0])
		}
	}
	answerFor(t, 2, "key", "extra")
}

func TestLostCommands(t *testing.T) {
	const unknown = "unknown command\nusage: workngn-runner help  (full list)\n"
	for _, row := range []string{
		"connect connecr conect connnect conenct list",
		"run rum rn runn urn start",
		"allow alliw alow alloww alolw login",
		"forbid forbit forbi forbidd frobid stop",
		"folders foldars folder folderss foldres list",
		"check checl chek checkk cehck start",
		"rules riles rule ruless rulse list",
		"coding-tools coding-tooks codingtools coding-toolss codign-tools login",
		"tools toils tool toolss toosl list",
		"copies copues copie copiess copise list",
		"status statis stats statuss stauts start",
		"disconnect disconnecr disconect disconnnect disconenct stop",
		"version versiom versio versionn vesrion --version",
		"help helq hep helpp hlep list",
	} {
		words := strings.Fields(row)
		for i, word := range words[1:] {
			want := unknown
			if i < 4 {
				want += "Did you mean " + words[0] + "?\n"
			}
			if got := answerFor(t, 2, word); got != want {
				t.Errorf("%s: wrong answer", word)
			}
		}
	}
	for _, word := range []string{"run@", "run:", "run.", "run/", "run1", "run_", "https://example.com", "opencode", "kimi", "key", "list"} {
		if got := answerFor(t, 2, "help", word); got != unknown {
			t.Errorf("unexpected help for %s", word)
		}
	}
	if got := answerFor(t, 2, "help", "folder"); got != unknown+"Did you mean folders?\n" {
		t.Error("missing suggestion for help")
	}
}

// Package models knows which AI models and thinking levels a person can choose for an agent. That depends on
// its coding tool. An empty name always means the coding tool's own choice.
package models

import (
	"regexp"
	"slices"
	"strings"
)

// Short are the names that Claude Code documents. Each stands for the newest model of its kind. Its other
// ones, such as "best", could be any model, so nobody could say if we got the right one.
var Short = []string{"fable", "opus", "sonnet", "haiku"}

// forCodex are OpenAI's newest ones of each size. All have a price in our list, because Codex never says what a run
// cost. So nobody can type another name.
var forCodex = []string{"gpt-6.3-astra", "gpt-6.2-sol", "gpt-6.1-terra", "gpt-6-luna"}

// forKimi are those of Moonshot AI with a price in our list, for the same reason.
var forKimi = []string{"kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "kimi-k3"}

var levels = []string{"low", "medium", "high", "xhigh", "max"}

// The name becomes an argument of a program, so it can't be another argument or have a space.
var full = regexp.MustCompile(`^claude-[a-z0-9][a-z0-9.-]{0,90}$`)

// Good says if this can be the name of a model for a coding tool.
func Good(tool, name string) bool {
	return Offered(tool, name) || tool == "claude" && full.MatchString(name)
}

// Offered says if everyone who starts an agent with this tool can choose the model for one run.
func Offered(tool, name string) bool {
	return name == "" || tool == "claude" && slices.Contains(Short, name) || tool == "codex" && slices.Contains(forCodex, name) ||
		tool == "kimi" && slices.Contains(forKimi, name)
}

// GoodLevel says if the tool has this thinking level. We can't choose one for OpenCode or Kimi yet. The model of
// OpenCode is also only the one that the owner of the computer chose there.
func GoodLevel(tool, level string) bool {
	return level == "" || slices.Contains(levels, level) && (tool == "claude" || tool == "codex" && level != "max")
}

var day = regexp.MustCompile(`^-\d{8}$`)

// Is says if the model that was used is the one that was asked for. A full name may come back with its day.
func Is(asked, used string) bool {
	if asked == "" {
		return true
	}
	used = strings.TrimSuffix(used, "[1m]") // the same model with more room
	if slices.Contains(Short, asked) {
		return strings.HasPrefix(used, "claude-") && slices.Contains(strings.Split(used, "-"), asked)
	}
	rest, same := strings.CutPrefix(used, asked)
	return same && (rest == "" || day.MatchString(rest))
}

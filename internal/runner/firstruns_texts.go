package runner

import "workbench/internal/api"

// These are only for the program claude/firstruns. The first real runs should show what an agent
// makes of the words that it will really get, so that program doesn't have words of its own.

// FirstRunsTask returns the rules for an agent and its task, as for a run from the server. remembers and
// word are as in forAgent. The agent may ask for a command.
func FirstRunsTask(run api.RunForRunner, remembers bool, word string, skills ...FirstRunsSkill) (instructions, task string, err error) {
	return forAgent(run, remembers, word, ruling{MayAsk: true}, skills, nil)
}

// FirstRunsSkill is a skill that the owner of the agent gave it.
type FirstRunsSkill = skill

// FirstRunsMessage returns what an agent gets if someone writes to it while it works.
func FirstRunsMessage(author, text string) (string, error) {
	return forWorking(api.RunMessageForAgent{Author: author, Text: text})
}

// FirstRunsAnswerRules are the rules for an agent that answers in a channel and only reads.
const FirstRunsAnswerRules = readingRules

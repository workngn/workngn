package runner

import (
	"context"
	"errors"
	"strings"
)

// typedRules are the rules as the person writes them in the app's own window, with commas as in the terminal.
type typedRules struct {
	From     string `json:"from"`
	Prepare  string `json:"prepare"`
	Commands string `json:"commands"`
	Read     string `json:"read"`
	Websites string `json:"websites"`
	Show     bool   `json:"show"`
	Approve  bool   `json:"approve"`
	OpenCode bool   `json:"openCode"`
	Codex    bool   `json:"codex"`
	Kimi     bool   `json:"kimi"`
}

// offers names the coding tools that need a yes of their own and that this program may start. The app asks only for
// these. It uses the names of typedRules.
func (r *Runner) offers() []string {
	all := []string{}
	if r.codexOn {
		all = append(all, "codex")
	}
	if r.openCodeOn {
		all = append(all, "openCode")
	}
	if r.kimiOn {
		all = append(all, "kimi")
	}
	return all
}

func (now rules) typed() typedRules {
	return typedRules{now.From, now.Prepare, strings.Join(now.Commands, ", "), strings.Join(now.Read, ", "), strings.Join(now.Websites, ", "), now.Show, now.Approve, now.OpenCode, now.Codex, now.Kimi}
}

// after keeps what the person has typed since they saw the first rules, and takes the newest for everything else.
func (typed typedRules) after(shown, now typedRules) typedRules {
	tick := func(shown, typed, now bool) bool {
		if typed == shown {
			return now
		}
		return typed
	}
	return typedRules{
		changedMeanwhile(shown.From, typed.From, now.From), changedMeanwhile(shown.Prepare, typed.Prepare, now.Prepare),
		changedMeanwhile(shown.Commands, typed.Commands, now.Commands), changedMeanwhile(shown.Read, typed.Read, now.Read), changedMeanwhile(shown.Websites, typed.Websites, now.Websites),
		tick(shown.Show, typed.Show, now.Show), tick(shown.Approve, typed.Approve, now.Approve), tick(shown.OpenCode, typed.OpenCode, now.OpenCode), tick(shown.Codex, typed.Codex, now.Codex),
		tick(shown.Kimi, typed.Kimi, now.Kimi),
	}
}

// otherLines are the lines that differ, as they are now.
func (now rules) otherLines(before rules) []ruleLine {
	other := []ruleLine{}
	old := map[string]string{}
	for _, line := range before.lines("") {
		old[line.Label] = line.Value
	}
	for _, line := range now.lines("") {
		if old[line.Label] != line.Value {
			other = append(other, ruleLine{Label: line.Label, Value: line.Value})
		}
		delete(old, line.Label)
	}
	for _, name := range []string{"Answers in chat", "OpenCode", "Codex", "Kimi"} { // a no has no line
		if _, had := old[name]; had {
			other = append(other, ruleLine{Label: name, Value: "no"})
		}
	}
	return other
}

// rulesNow are the rules as the app shows them: without the folders that can't be read any more, which are in left.
// A project without rules gets a suggestion.
func (r *Runner) rulesNow(mine approval) (now rules, left []string) {
	left = []string{}
	if mine.Rules == nil {
		return *r.suggest(mine.Folder.Path), left
	}
	now = *mine.Rules
	for _, folder := range now.Read {
		if real, err := r.mayRead(folder, mine.Folder.Path); err != nil || real != folder {
			left = append(left, folder)
		}
	}
	now.Read = r.readable(now.Read, mine.Folder.Path)
	return now, left
}

// rulesForApp sends the rules to the app, or a suggestion. The person changes them there as often as they like.
// Only a yes to the question, which shows the checked rules and their risks, saves them.
func (r *Runner) rulesForApp(ctx context.Context, computer saved, mine approval) error {
	now, left := r.rulesNow(mine)
	form := func(typed typedRules) fields {
		return fields{"prefix": mine.Prefix, "project": mine.Project, "suggested": mine.Rules == nil, "left": left, "offers": r.offers(), "rules": typed}
	}
	kind, message := "rules", form(now.typed())
	for {
		r.app.askingRules <- struct{}{}
		r.tell(kind, message)
		var wish typedRules
		select {
		case <-ctx.Done():
			return ending{"refused", "nothing was changed"}
		case wish = <-r.app.rules:
		}
		// Whatever the app can't ask for stays as it is.
		chosen := rules{From: strings.TrimSpace(wish.From), Prepare: strings.TrimSpace(wish.Prepare), Commands: parts(wish.Commands), Read: parts(wish.Read),
			Websites: parts(strings.ToLower(wish.Websites)), Show: wish.Show, Approve: wish.Approve, Answers: now.Answers, OpenCode: now.OpenCode, Codex: now.Codex, Kimi: now.Kimi}
		for _, name := range r.offers() { // a yes that nobody was asked for doesn't count
			switch name {
			case "codex":
				chosen.Codex = wish.Codex
			case "openCode":
				chosen.OpenCode = wish.OpenCode
			case "kimi":
				chosen.Kimi = wish.Kimi
			}
		}
		kind, message = "rulesAgain", fields{"text": ""}
		if err := r.checkRules(mine.Folder.Path, &chosen); err != nil {
			message["text"] = Sentence(err)
			continue
		}
		chosen.asks = r.openCodeAsks()
		if r.askApp(ctx, "rulesQuestion", fields{"lines": chosen.lines(r.limitsLine()), "risks": alwaysRisks}) {
			err := r.saveRules(ctx, computer, mine, chosen)
			if changed, is := errors.AsType[changedRules](err); is {
				before := now
				mine = changed.now // what the person agrees to replace with the next yes
				now, left = r.rulesNow(mine)
				kind, message = "rules", form(wish.after(before.typed(), now.typed()))
				message["text"] = "The rules were changed in the meantime, so nothing was saved. What you typed is still here. The other fields show what counts now. This is new:"
				message["lines"] = now.otherLines(before)
				continue
			}
			if err != nil {
				return err
			}
			r.app.but = rulesTiming
			return nil
		}
		if ctx.Err() != nil {
			return ending{"refused", "nothing was changed"}
		}
	}
}

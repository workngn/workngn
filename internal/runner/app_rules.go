package runner

import (
	"context"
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
	return all
}

// rulesForApp sends the rules to the app, or a suggestion. The person changes them there as often as they like.
// Only a yes to the question, which shows the checked rules and their risks, saves them.
func (r *Runner) rulesForApp(ctx context.Context, computer saved, mine approval) error {
	now, left := mine.Rules, []string{}
	if now == nil {
		now = r.suggest(mine.Folder.Path)
	} else {
		for _, folder := range now.Read {
			if real, err := r.mayRead(folder, mine.Folder.Path); err != nil || real != folder {
				left = append(left, folder)
			}
		}
		now.Read = r.readable(now.Read, mine.Folder.Path)
	}
	kind, message := "rules", fields{"prefix": mine.Prefix, "project": mine.Project, "suggested": mine.Rules == nil, "left": left, "offers": r.offers(), "rules": typedRules{
		now.From, now.Prepare, strings.Join(now.Commands, ", "), strings.Join(now.Read, ", "), strings.Join(now.Websites, ", "), now.Show, now.Approve, now.OpenCode, now.Codex,
	}}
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
			Websites: parts(strings.ToLower(wish.Websites)), Show: wish.Show, Approve: wish.Approve, Answers: now.Answers, OpenCode: now.OpenCode, Codex: now.Codex}
		for _, name := range r.offers() { // a yes that nobody was asked for doesn't count
			switch name {
			case "codex":
				chosen.Codex = wish.Codex
			case "openCode":
				chosen.OpenCode = wish.OpenCode
			}
		}
		kind, message = "rulesAgain", fields{"text": ""}
		if err := r.checkRules(mine.Folder.Path, &chosen); err != nil {
			message["text"] = Sentence(err)
			continue
		}
		chosen.asks = r.openCodeAsks()
		if r.askApp(ctx, "rulesQuestion", fields{"lines": chosen.lines(r.limitsLine()), "risks": alwaysRisks}) {
			if err := r.saveRules(ctx, computer, mine, chosen); err != nil {
				return err
			}
			r.app.but = "The rules count from the next run on."
			return nil
		}
		if ctx.Err() != nil {
			return ending{"refused", "nothing was changed"}
		}
	}
}

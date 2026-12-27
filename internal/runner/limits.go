package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// limits say how much agents may use on this computer. Only its owner chooses them, here in a terminal or in
// the app's own window. They
// count for all projects, because the money of a day does. The server hears those for one run, to name them in
// the question before a start. It can ask for less, and never for more.
type limits struct {
	Minutes int `json:"minutes"` // for a run
	Cost    int `json:"cost"`    // for a run, in US$
	Day     int `json:"day"`     // for everything that starts on one day, in US$
}

var (
	usualLimits = limits{Minutes: 60, Cost: 10, Day: 50}
	mostLimits  = limits{Minutes: 240, Cost: 50, Day: 200}
)

// limitRisks stand in every question about the limits.
func (r *Runner) limitRisks() []string {
	all := []string{
		"They count for every project, and for everyone who can use an agent on this computer.",
		"",
	}
	bills := []string{"Anthropic"}
	if r.codexOn && r.real {
		all = append(all, planRisk)
	} else if r.codexOn {
		bills, all = append(bills, "OpenAI"), append(all, codexCostRisk)
	}
	if company := r.openCodeAsks(); r.openCodeOn && company != "" {
		all = append(all, "With OpenCode, too: "+openCodeCostRisk)
		if !slices.Contains(bills, company) {
			bills = append(bills, company)
		}
	}
	if r.kimiOn {
		bills, all = append(bills, "Moonshot AI"), append(all, "With Kimi, too: "+openCodeCostRisk)
	}
	all[1] = "The costs are estimates. Your bill from " + oneOf(bills) + " can differ."
	return all
}

// oneOf puts "or" between names.
func oneOf(names []string) string {
	last := len(names) - 1
	if last < 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

func (l limits) String() string {
	return fmt.Sprintf("%d minutes and US$%d for a run, US$%d a day for all runs on this computer", l.Minutes, l.Cost, l.Day)
}

// good also needs a day that has room for one run. Otherwise no agent could ever start.
func (l limits) good() bool {
	return l.Minutes >= 1 && l.Minutes <= mostLimits.Minutes && l.Cost >= 1 && l.Cost <= mostLimits.Cost && l.Day >= l.Cost && l.Day <= mostLimits.Day
}

// limitsPath is beside what was counted, and stays as long.
func (s *spending) limitsPath() string { return filepath.Join(filepath.Dir(s.path), "limits.json") }

// limits returns what the owner chose, or the usual ones.
func (s *spending) limits() (limits, error) {
	text, err := os.ReadFile(s.limitsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return usualLimits, nil
	}
	var now limits
	if err == nil {
		err = json.Unmarshal(text, &now)
	}
	if err == nil && !now.good() {
		err = errors.New("these limits aren't possible")
	}
	if err != nil {
		return limits{}, fmt.Errorf("the file %s can't be read, so nobody knows what agents may cost: %w. To go back to the usual limits, delete it", s.limitsPath(), err)
	}
	return now, nil
}

func (s *spending) setLimits(now limits) error {
	if !now.good() {
		return errors.New("these limits aren't possible")
	}
	text, err := json.Marshal(now)
	if err != nil {
		return err
	}
	return replaceFile(s.limitsPath(), text)
}

// changeLimits saves new limits, if the ones that the person was shown still count. Otherwise it saves nothing, and
// returns those that count now: nobody has agreed to replace them.
func (r *Runner) changeLimits(ctx context.Context, shown, chosen limits) (now limits, saved bool, err error) {
	unlock, err := r.store.lockFolders(ctx) // also makes the folder
	if err != nil {
		return limits{}, false, err
	}
	defer unlock()
	if now, err = r.spending().limits(); err != nil || now != shown {
		return now, false, err
	}
	return chosen, true, r.spending().setLimits(chosen)
}

// watch says when the limits have changed.
func (s *spending) watch(ctx context.Context, every time.Duration) <-chan struct{} {
	return watchFile(ctx, s.limitsPath(), every)
}

// watchFile says when a file has changed, appeared or gone. Another window, or the app, can change what the owner chose
// while the computer is online, and it couldn't tell us otherwise.
func watchFile(ctx context.Context, path string, every time.Duration) <-chan struct{} {
	changed := make(chan struct{}, 1)
	before, _ := os.ReadFile(path)
	go func() {
		look := time.NewTicker(every)
		defer look.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-look.C:
			}
			now, _ := os.ReadFile(path)
			if string(now) == string(before) {
				continue
			}
			before = now
			select {
			case changed <- struct{}{}:
			default: // it will look anyway
			}
		}
	}()
	return changed
}

// Limits shows how much agents may use on this computer. With change, it asks for new limits, and saves them
// after a yes.
func (r *Runner) Limits(ctx context.Context, change bool) error {
	spent := r.spending()
	now, err := spent.limits()
	if err != nil {
		return err
	}
	if r.app != nil {
		return r.limitsForApp(ctx, now)
	}
	r.say("Limits  %s\n", now)
	if !change {
		r.say("\nTo choose others, run: %s rules --change\nFor what an agent may do in a project, name it: %s rules <project>\n", ProgramName(), ProgramName())
		return nil
	}
	r.say("\nPress Enter to keep what is shown above.\n")
	shown := now
	w := openWindow(r.in, r.out)
	for _, one := range []struct {
		question string
		what     string
		number   *int
		least    func() int
		most     int
	}{
		{"How many minutes may one run work?", "minutes for a run", &now.Minutes, func() int { return 1 }, mostLimits.Minutes},
		{"How many US$ may one run cost, as Claude Code estimates it?", "US$ for a run", &now.Cost, func() int { return 1 }, mostLimits.Cost},
		{"How many US$ may all runs together cost on one day?", "US$ a day", &now.Day, func() int { return now.Cost }, mostLimits.Day},
	} {
		if err := r.chooseNumber(ctx, w, one.question, one.what, one.number, one.least(), one.most); err != nil {
			return err
		}
	}
	r.say("\nThe new limits  %s\n\n- %s\n", now, strings.Join(r.limitRisks(), "\n- "))
	if !w.isYes(ctx, "Save these limits?") {
		r.say("\n")
		return w.cancelled(errors.New("nothing was changed"))
	}
	newest, saved, err := r.changeLimits(ctx, shown, now)
	if err != nil {
		return err
	}
	if !saved {
		return fmt.Errorf("the limits were changed in the meantime, so nothing was saved. Now they are %s", newest)
	}
	r.say("\nSaved. The limits count from the next run on.\n")
	return nil
}

// The app and terminal both name the field and explain why the number was refused.
func limitProblem(what string, most int, belowRun bool) string {
	if belowRun {
		return "A day can't have less than one run. Otherwise, no agent could ever start."
	}
	return fmt.Sprintf("The %s must be a whole number from 1 to %d.", what, most)
}

// chooseNumber changes a whole number. Enter keeps it, if it's still possible.
func (r *Runner) chooseNumber(ctx context.Context, w *window, question, what string, number *int, least, most int) error {
	question = fmt.Sprintf("\n%s Now %d. At least %d. At most %d.", question, *number, least, most)
	for try := 1; ; try++ {
		typed, ok := w.answer(ctx, question, "\n> ")
		if !ok {
			return w.cancelled(errors.New("nothing was changed"))
		}
		chosen, err := *number, error(nil)
		if typed = strings.TrimSpace(typed); typed != "" {
			chosen, err = strconv.Atoi(typed)
		}
		if err == nil && chosen >= least && chosen <= most {
			*number = chosen
			return nil
		}
		problem := limitProblem(what, most, err == nil && chosen >= 1 && chosen < least)
		if try == 3 {
			return fmt.Errorf("%s Run the command again and enter a number from %d to %d", problem, least, most)
		}
		r.warn("%s\n", problem)
	}
}

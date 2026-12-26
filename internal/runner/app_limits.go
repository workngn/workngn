package runner

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// typedLimits are the limits as the person writes them in the app's own window.
type typedLimits struct {
	Minutes string `json:"minutes"`
	Cost    string `json:"cost"`
	Day     string `json:"day"`
}

func (l limits) typed() typedLimits {
	return typedLimits{strconv.Itoa(l.Minutes), strconv.Itoa(l.Cost), strconv.Itoa(l.Day)}
}

// changedMeanwhile keeps what the person has typed, and takes what counts now wherever they left what was shown.
func changedMeanwhile(shown, typed, now string) string {
	if strings.TrimSpace(typed) == strings.TrimSpace(shown) {
		return now
	}
	return typed
}

// limitsForApp sends the limits to the app until it gets possible ones back. The app shows what they mean above
// the button that sends them, so what comes back is the person's yes.
func (r *Runner) limitsForApp(ctx context.Context, now limits) error {
	kind, message := "limits", fields{"limits": now.typed(), "most": mostLimits.typed(), "risks": r.limitRisks()}
	for {
		r.app.askingLimits <- struct{}{}
		r.tell(kind, message)
		var wish typedLimits
		select {
		case <-ctx.Done():
			return ending{"refused", "nothing was changed"}
		case wish = <-r.app.limits:
		}
		var chosen limits
		var problem string
		for _, one := range []struct {
			typed  string
			number *int
			what   string
			most   int
		}{
			{wish.Minutes, &chosen.Minutes, "minutes for a run", mostLimits.Minutes},
			{wish.Cost, &chosen.Cost, "US$ for a run", mostLimits.Cost},
			{wish.Day, &chosen.Day, "US$ a day", mostLimits.Day},
		} {
			number, err := strconv.Atoi(strings.TrimSpace(one.typed))
			if (err != nil || number < 1 || number > one.most) && problem == "" {
				problem = fmt.Sprintf("The %s must be a whole number from 1 to %d.", one.what, one.most)
			}
			*one.number = number
		}
		if problem == "" && chosen.Day < chosen.Cost {
			problem = "A day can't have less than one run. Otherwise, no agent could ever start."
		}
		if problem != "" {
			kind, message = "limitsAgain", fields{"text": problem}
			continue
		}
		newest, saved, err := r.changeLimits(ctx, now, chosen)
		if err != nil {
			return err
		}
		if !saved {
			shown, is := now.typed(), newest.typed()
			now = newest // what the person agrees to replace with the next yes
			kind, message = "limits", fields{"most": mostLimits.typed(), "risks": r.limitRisks(),
				"limits": typedLimits{changedMeanwhile(shown.Minutes, wish.Minutes, is.Minutes), changedMeanwhile(shown.Cost, wish.Cost, is.Cost), changedMeanwhile(shown.Day, wish.Day, is.Day)},
				"text":   fmt.Sprintf("The limits were changed in the meantime, so nothing was saved. Now they are %s. What you typed is still here. The other fields show what counts now.", now)}
			continue
		}
		r.app.but = "The limits count from the next run on."
		return nil
	}
}

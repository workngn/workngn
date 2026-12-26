package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"workbench/internal/api"
	"workbench/internal/prices"
	"workbench/internal/runner/apikey"
	"workbench/internal/runner/kimi"
)

// The person's own API key of OpenAI or Google, for OpenCode, and one of Moonshot AI, for Kimi. Each lies apart from the one for Claude Code, and goes only
// to the company that it belongs to. It's only in the memory of this program, whose relay adds it to each request.
// The coding tool and its commands never get it, because every program of this person could read it in their start settings.

// keyUser is a coding tool with a key of another company, and where that key lies.
type keyUser struct {
	tool    string
	place   apikey.Place // nil if there is none yet
	command string
	may     []prices.Company
	first   string // what the person must read before everything else, or empty
}

func (r *Runner) forOpenCode() keyUser {
	return keyUser{"OpenCode", r.otherKeys, ProgramName() + " opencode key", []prices.Company{prices.OpenAI, prices.Google}, ""}
}

func (r *Runner) forKimi() keyUser {
	return keyUser{"Kimi", r.kimiKeys, ProgramName() + " kimi key", []prices.Company{prices.Moonshot},
		kimi.Training + " Only a key of the Kimi Open Platform works here, not one of a Kimi subscription. "}
}

// kimiKey returns the key for Kimi. Call it once, right before a run. The errors are those of APIKey.
func (r *Runner) kimiKey(ctx context.Context) (string, error) {
	of, key, err := apikey.ReadOther(ctx, r.kimiKeys)
	if err == nil && of != prices.Moonshot {
		return "", apikey.ErrUnread // someone else changed it
	}
	if err == nil {
		r.usedKeys.add(key)
	}
	return key, err
}

func noKimiKey() error {
	return errors.New("there is no API key of Moonshot AI for Kimi on this computer. Its owner can enter one there: " + ProgramName() + " kimi key")
}

// keyForKimi returns the key for a run. A program for tests, which can't reach the company, takes one that opens nothing.
func (r *Runner) keyForKimi(ctx context.Context) (string, error) {
	if r.kimiKeys == nil && kimi.Pretend() {
		r.usedKeys.add(madeUpKey)
		return madeUpKey, nil
	}
	key, err := r.kimiKey(ctx)
	if errors.Is(err, apikey.ErrNoKey) {
		err = noKimiKey()
	}
	return key, err
}

// stateOfKimiKey is for the app. It looks without reading the key.
func (r *Runner) stateOfKimiKey(ctx context.Context) api.KeyState { return lookForKey(ctx, r.kimiKeys) }

// hasKimiKey looks without reading the key.
func (r *Runner) hasKimiKey(ctx context.Context) bool {
	if r.kimiKeys == nil {
		return kimi.Pretend()
	}
	there, err := r.kimiKeys.Has(ctx)
	return err == nil && there
}

// companyKey returns the key and whose it is. Call it once, right before a run. The errors are those of APIKey.
func (r *Runner) companyKey(ctx context.Context) (prices.Company, string, error) {
	of, key, err := apikey.ReadOther(ctx, r.otherKeys)
	if err == nil {
		r.usedKeys.add(key)
	}
	return of, key, err
}

// noCompanyKey says that the key of this company is missing. In the app, the person can enter it right there.
type noCompanyKey struct{ of prices.Company }

func (missing noCompanyKey) Error() string {
	name, _, _ := apikey.NameOf(missing.of)
	return fmt.Sprintf("there is no API key of %s on this computer. Its owner can enter one there: %s opencode key %s", name, ProgramName(), missing.of)
}

// keyOf returns the key of this company, or says why there is none. A key of another company doesn't count.
func (r *Runner) keyOf(ctx context.Context, wanted prices.Company) (string, error) {
	of, key, err := r.companyKey(ctx)
	if errors.Is(err, apikey.ErrNoKey) || err == nil && of != wanted {
		return "", noCompanyKey{wanted}
	}
	return key, err
}

// hasKeyFor says whether the AI service can be asked, without reading the key. Whose key it is shows only at a start.
func (r *Runner) hasKeyFor(ctx context.Context, service aiService) bool {
	if r.openCode(service).Company() == "" {
		return true
	}
	if r.otherKeys == nil {
		return false
	}
	there, err := r.otherKeys.Has(ctx)
	return err == nil && there
}

// EnterCompanyKey asks for the key, in the terminal or in the app's own window, and keeps it, in the place of an older one.
func (r *Runner) EnterCompanyKey(ctx context.Context, of prices.Company) error {
	if !slices.Contains(r.forOpenCode().may, of) {
		return errors.New("OpenCode can use a key of openai or google")
	}
	if err := r.enterFor(ctx, r.forOpenCode(), of); err != nil {
		return err
	}
	if now, err := r.openCodeAI(); err != nil || r.openCode(now).Company() != of {
		name, _, _ := apikey.NameOf(of)
		r.say("OpenCode doesn't ask %s yet. To choose that, run: %s opencode <address> <model>\n", name, ProgramName())
		if r.app != nil {
			r.app.but = "OpenCode doesn't ask " + name + " yet. Choose it as the AI service."
		}
	}
	r.tellTools(ctx)
	return nil
}

// EnterKimiKey asks for the key, in the terminal or in the app's own window, and keeps it, in the place of an older one.
func (r *Runner) EnterKimiKey(ctx context.Context) error {
	if err := r.enterFor(ctx, r.forKimi(), prices.Moonshot); err != nil {
		return err
	}
	r.tellTools(ctx)
	return nil
}

func (r *Runner) enterFor(ctx context.Context, user keyUser, of prices.Company) error {
	if user.place == nil {
		return errNoPlace
	}
	name, page, _ := apikey.NameOf(of)
	about := fmt.Sprintf("%sAgents with %s on this computer will use your API key of %s. Every run costs money on it, also a run that someone else starts with an agent you share. "+
		"We recommend a key only for this, with a spending limit, from %s. The key never leaves this computer, except to %s. %s", user.first, user.tool, name, page, name, user.place.Where())
	r.say("%s\n", about)
	if before, _, err := apikey.ReadOther(ctx, user.place); err == nil {
		old, _, _ := apikey.NameOf(before)
		r.say("There is a key of %s already. A new one takes its place.\n", old)
	}
	var key string
	var err error
	if r.app != nil {
		saved := lookForKey(ctx, user.place)
		key, err = r.askAppForKey(ctx, fields{"saved": saved, "text": r.replaces(ctx, user, saved) + about})
	} else {
		key, err = r.typedKey(ctx)
	}
	if err != nil {
		return err
	}
	if key = strings.TrimSpace(key); key == "" {
		return ending{"refused", "nothing was changed"}
	}
	err = apikey.SaveFor(ctx, user.place, of, key)
	if errors.Is(err, apikey.ErrOtherKey) {
		return ending{"badKey", "this isn't an API key of " + name + ". Nothing was changed"}
	}
	if err != nil {
		return err
	}
	r.say("The key is saved. %s To delete it, run: %s --delete\n", user.place.Where(), user.command)
	return nil
}

// replaces says in the app what a new key takes away, if keys of several companies share one place.
func (r *Runner) replaces(ctx context.Context, user keyUser, saved api.KeyState) string {
	if len(user.may) < 2 || saved == api.KeyMissing {
		return ""
	}
	old := "the one that is saved now, also if that is of another company"
	if of, _, err := apikey.ReadOther(ctx, user.place); err == nil {
		name, _, _ := apikey.NameOf(of)
		old = "the key of " + name + " that is saved now"
	}
	return "A new key replaces " + old + ". " + user.tool + " has room for only one. "
}

// DeleteCompanyKey removes OpenCode's key from this computer.
func (r *Runner) DeleteCompanyKey(ctx context.Context) error {
	return r.deleteFor(ctx, r.forOpenCode())
}

// DeleteKimiKey removes Kimi's key from this computer.
func (r *Runner) DeleteKimiKey(ctx context.Context) error { return r.deleteFor(ctx, r.forKimi()) }

// deleteFor also works if nobody can say whose key it is.
func (r *Runner) deleteFor(ctx context.Context, user keyUser) error {
	if user.place == nil {
		return errNoPlace
	}
	of, key, unread := apikey.ReadOther(ctx, user.place)
	if unread == nil {
		r.usedKeys.add(key)
	}
	if err := apikey.Delete(ctx, user.place); errors.Is(err, apikey.ErrNoKey) {
		return fmt.Errorf("there is no API key for %s on this computer", user.tool)
	} else if err != nil {
		return err
	}
	r.say("The key is deleted from this computer.\n")
	still := "It still works until you delete it at its company too."
	if name, page, _ := apikey.NameOf(of); unread == nil {
		still = fmt.Sprintf("It still works at %s until you delete it there too: %s", name, page)
	}
	r.say("%s\n", still)
	if r.app != nil {
		r.app.but = strings.TrimSuffix(still, ".") + "."
	}
	r.tellTools(ctx)
	return nil
}

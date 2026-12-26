package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"workbench/internal/prices"
	"workbench/internal/runner/apikey"
)

// The person's own API key of OpenAI or Google, for OpenCode. It lies apart from the one for Claude Code, and goes only
// to the company that it belongs to. It's only in the memory of this program, whose relay adds it to each request.
// OpenCode and its commands never get it, because every program of this person could read it in their start settings.

// companyKey returns the key and whose it is. Call it once, right before a run. The errors are those of APIKey.
func (r *Runner) companyKey(ctx context.Context) (prices.Company, string, error) {
	of, key, err := apikey.ReadOther(ctx, r.otherKeys)
	if err == nil {
		r.usedKeys.add(key)
	}
	return of, key, err
}

// keyOf returns the key of this company, or says why there is none. A key of another company doesn't count.
func (r *Runner) keyOf(ctx context.Context, wanted prices.Company) (string, error) {
	name, _, _ := apikey.NameOf(wanted)
	of, key, err := r.companyKey(ctx)
	if errors.Is(err, apikey.ErrNoKey) || err == nil && of != wanted {
		return "", fmt.Errorf("there is no API key of %s on this computer. Its owner can enter one there: %s opencode key %s", name, ProgramName(), wanted)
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

// EnterCompanyKey asks for the key in the terminal and keeps it, in the place of an older one.
func (r *Runner) EnterCompanyKey(ctx context.Context, of prices.Company) error {
	name, page, ok := apikey.NameOf(of)
	if !ok {
		return errors.New("OpenCode can use a key of openai or google")
	}
	if r.otherKeys == nil {
		return errNoPlace
	}
	r.say("Agents with OpenCode on this computer will use your API key of %s. Every run costs money on it, also a run that someone else starts with an agent you share. "+
		"We recommend a key only for this, with a spending limit, from %s. The key never leaves this computer, except to %s. %s\n", name, page, name, r.otherKeys.Where())
	if before, _, err := r.companyKey(ctx); err == nil {
		old, _, _ := apikey.NameOf(before)
		r.say("There is a key of %s already. A new one takes its place.\n", old)
	}
	key, err := r.typedKey(ctx)
	if err != nil {
		return err
	}
	if key = strings.TrimSpace(key); key == "" {
		return ending{"refused", "nothing was changed"}
	}
	err = apikey.SaveFor(ctx, r.otherKeys, of, key)
	if errors.Is(err, apikey.ErrOtherKey) {
		return ending{"badKey", "this isn't an API key of " + name + ". Nothing was changed"}
	}
	if err != nil {
		return err
	}
	r.say("The key is saved. %s To delete it, run: %s opencode key --delete\n", r.otherKeys.Where(), ProgramName())
	if now, err := r.openCodeAI(); err != nil || r.openCode(now).Company() != of {
		r.say("OpenCode doesn't ask %s yet. To choose that, run: %s opencode <address> <model>\n", name, ProgramName())
	}
	r.tellTools(ctx)
	return nil
}

// DeleteCompanyKey removes the key from this computer. It also works if nobody can say whose it is.
func (r *Runner) DeleteCompanyKey(ctx context.Context) error {
	if r.otherKeys == nil {
		return errNoPlace
	}
	of, _, unread := r.companyKey(ctx)
	if err := apikey.Delete(ctx, r.otherKeys); errors.Is(err, apikey.ErrNoKey) {
		return errors.New("there is no API key for OpenCode on this computer")
	} else if err != nil {
		return err
	}
	r.say("The key is deleted from this computer.\n")
	if name, page, _ := apikey.NameOf(of); unread == nil {
		r.say("It still works at %s until you delete it there too: %s\n", name, page)
	} else {
		r.say("It still works until you delete it at its company too.\n")
	}
	r.tellTools(ctx)
	return nil
}

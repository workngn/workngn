package apikey

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"workbench/internal/prices"
)

// A key of another company lies in a Place of its own, never in the one for Claude Code. The company's name and the
// key are one text there. So whatever fails while one is replaced, a key never stands beside the name of another company.

// ErrOtherKey is for a key that doesn't look like one of the company that the person named.
var ErrOtherKey = errors.New("this isn't an API key of that company")

type company struct {
	name string
	page string // where people make a key, and delete it
	form *regexp.Regexp
}

// Keys for managing an organization (sk-admin) and those of Anthropic (sk-ant) look similar, and the forms refuse them.
// Google has two kinds, and gives out the second one since 2026. So does Moonshot (sk-ms). The keys of its subscription have
// no price for a request, and the form refuses the ones that name it.
var others = map[prices.Company]company{
	prices.OpenAI:   {"OpenAI", "https://platform.openai.com/api-keys", regexp.MustCompile(`^sk-((proj|svcacct)-[A-Za-z0-9_-]{20,300}|[A-Za-z0-9]{20,100})$`)},
	prices.Google:   {"Google", "https://aistudio.google.com/apikey", regexp.MustCompile(`^(AIza[A-Za-z0-9_-]{35}|AQ\.[A-Za-z0-9_.-]{20,300})$`)},
	prices.Moonshot: {"Moonshot AI", "https://platform.kimi.ai/console/api-keys", regexp.MustCompile(`^sk-(ms-[A-Za-z0-9_-]{20,300}|[A-Za-z0-9]{20,100})$`)},
}

// NameOf returns a company's name for people and its page for keys. ok is false if we keep no key for it here.
func NameOf(of prices.Company) (name, page string, ok bool) {
	one, ok := others[of]
	return one.name, one.page, ok
}

// SaveFor is Save for the key of another company, in the place of an older one, whoever that was for.
func SaveFor(ctx context.Context, place Place, of prices.Company, key string) error {
	if place == nil {
		return ErrNoPlace
	}
	one, ok := others[of]
	if !ok {
		return ErrOtherKey
	}
	if !one.form.MatchString(key) {
		return fmt.Errorf("%w: %s", ErrOtherKey, one.name)
	}
	if err := place.Save(ctx, string(of)+" "+key); err != nil {
		return unread(err)
	}
	if savedOf, saved, err := ReadOther(ctx, place); err != nil || savedOf != of || saved != key {
		return ErrUnread
	}
	return nil
}

// ReadOther returns the key and whose it is, or an error that is ErrNoKey or ErrUnread.
func ReadOther(ctx context.Context, place Place) (prices.Company, string, error) {
	if place == nil {
		return "", "", ErrNoPlace
	}
	text, err := place.Read(ctx)
	if err != nil {
		return "", "", unread(err)
	}
	of, key, _ := strings.Cut(text, " ")
	if one, ok := others[prices.Company(of)]; !ok || !one.form.MatchString(key) { // someone else changed it
		return "", "", ErrUnread
	}
	return prices.Company(of), key, nil
}

package opencode

import (
	"errors"
	"strings"
	"time"

	"workbench/internal/prices"
	"workbench/internal/runner/relay"
)

// companies are the ones with OpenAI's format and prices in our list. The key goes only to these addresses.
var companies = map[string]prices.Company{
	"https://api.openai.com/v1":                               prices.OpenAI,
	"https://generativelanguage.googleapis.com/v1beta/openai": prices.Google,
}

// Choice is an AI service that a person may choose.
type Choice struct {
	Address string         // as we use it
	Company prices.Company // empty for a program on this computer
	Price   prices.Price   // empty for that one too
}

// Check says whether a person may choose this AI service: a company in our list, with a model whose price we know, or
// a program on this computer.
func (t Tool) Check() (Choice, error) {
	if !relay.IsModel(t.Model) {
		return Choice{}, errors.New("this can't be the name of a model")
	}
	if company := t.Company(); company != "" {
		service, err := relay.ServiceFor(t.Address, t.Model, t.known(), time.Now())
		return Choice{service.Address, company, service.Price}, err
	}
	at, err := relay.OnThisComputer(strings.TrimRight(t.Address, "/"))
	if err != nil { // without the address, because one can hold a password
		return Choice{}, errors.New("the address must be one of a program on this computer, such as http://127.0.0.1:11434/v1, or of OpenAI (https://api.openai.com/v1) " +
			"or Google (https://generativelanguage.googleapis.com/v1beta/openai)")
	}
	return Choice{Address: at}, nil
}

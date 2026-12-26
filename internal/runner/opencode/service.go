package opencode

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"workbench/internal/prices"
	"workbench/internal/runner/tool"
)

// service is who answers OpenCode: a company, or a program on this computer.
type service struct {
	address string // without a slash at the end
	model   string
	company prices.Company // empty for this computer
	price   prices.Price
	free    bool // it runs on this computer
}

// companies are the ones with OpenAI's format and prices in our list. The key goes only to these addresses.
var companies = map[string]prices.Company{
	"https://api.openai.com/v1":                               prices.OpenAI,
	"https://generativelanguage.googleapis.com/v1beta/openai": prices.Google,
}

// Names such as gpt-6.2-sol, qwen/qwen3-coder and llama3:8b.
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,199}$`)

func serviceFor(address, model string, known map[string]prices.Company, at time.Time) (service, error) {
	if !modelName.MatchString(model) {
		return service{}, errors.New("OpenCode needs the name of a model")
	}
	address = strings.TrimRight(address, "/")
	if company, ok := known[address]; ok {
		price, ok := prices.Listed(company, model, at)
		if !ok {
			return service{}, fmt.Errorf("nobody knows what the model %s costs, so its limit would be empty", tool.Short(model))
		}
		return service{address: address, model: model, company: company, price: price}, nil
	}
	address, err := onThisComputer(address)
	return service{address: address, model: model, free: true}, err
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
	if !modelName.MatchString(t.Model) {
		return Choice{}, errors.New("this can't be the name of a model")
	}
	if company := t.Company(); company != "" {
		service, err := serviceFor(t.Address, t.Model, t.known(), time.Now())
		return Choice{service.address, company, service.price}, err
	}
	at, err := onThisComputer(strings.TrimRight(t.Address, "/"))
	if err != nil { // without the address, because one can hold a password
		return Choice{}, errors.New("the address must be one of a program on this computer, such as http://127.0.0.1:11434/v1, or of OpenAI (https://api.openai.com/v1) " +
			"or Google (https://generativelanguage.googleapis.com/v1beta/openai)")
	}
	return Choice{Address: at}, nil
}

var addressPath = regexp.MustCompile(`^(/[A-Za-z0-9_~-][A-Za-z0-9_~.-]*)*$`)

// onThisComputer accepts only an address that can't lead anywhere else.
func onThisComputer(text string) (string, error) {
	wrong := errors.New("OpenCode needs the address of a company that we know, or of a program on this computer, such as http://127.0.0.1:11434/v1")
	address, err := url.Parse(text)
	if err != nil || address.Scheme != "http" || address.User != nil || strings.ContainsAny(text, "?#") || !addressPath.MatchString(address.EscapedPath()) {
		return "", wrong
	}
	name := address.Hostname()
	if name == "localhost" {
		name = "127.0.0.1" // a name could be changed
	}
	ip, err := netip.ParseAddr(name)
	if err != nil || !ip.IsLoopback() || ip.Zone() != "" {
		return "", wrong
	}
	port := address.Port()
	if port == "" {
		port = "80"
	}
	return "http://" + net.JoinHostPort(ip.String(), port) + address.Path, nil
}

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

// Local checks the AI service that a person chose, and returns its address as we use it. For now it must be a program
// on this computer, because there is no place for a second key yet.
func Local(address, model string) (string, error) {
	if !modelName.MatchString(model) {
		return "", errors.New("this can't be the name of a model")
	}
	at, err := onThisComputer(strings.TrimRight(address, "/"))
	if err != nil { // without the address, because one can hold a password
		return "", errors.New("the address must be one of a program on this computer, such as http://127.0.0.1:11434/v1")
	}
	return at, nil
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

package relay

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

// Service is who answers a coding tool: a company, or a program on this computer.
type Service struct {
	Address string // without a slash at the end
	Model   string
	Company prices.Company // empty for this computer
	Price   prices.Price
	Free    bool // it runs on this computer
	// Pictures is what the pictures of one request can cost at most.
	Pictures prices.Money
	// Tell hears what the relay changed or refused, and what each request cost. It never hears a text of the
	// conversation or a key. Only the program for the first real runs uses it, see claude/firstruns.
	Tell func(string)
}

func (s Service) tell(format string, values ...any) {
	if s.Tell != nil {
		s.Tell(fmt.Sprintf(format, values...))
	}
}

// Names such as gpt-6.2-sol, qwen/qwen3-coder and llama3:8b.
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,199}$`)

// IsModel says whether this can be the name of a model.
func IsModel(name string) bool { return modelName.MatchString(name) }

// ServiceFor finds who answers at this address. Known are the companies that a coding tool may ask, and only they get a key.
func ServiceFor(address, model string, known map[string]prices.Company, at time.Time) (Service, error) {
	if !modelName.MatchString(model) {
		return Service{}, errors.New("the coding tool needs the name of a model")
	}
	address = strings.TrimRight(address, "/")
	if company, ok := known[address]; ok {
		price, ok := prices.Listed(company, model, at)
		if !ok {
			return Service{}, fmt.Errorf("nobody knows what the model %s costs, so its limit would be empty", tool.Short(model))
		}
		return Service{Address: address, Model: model, Company: company, Price: price}, nil
	}
	address, err := OnThisComputer(address)
	return Service{Address: address, Model: model, Free: true}, err
}

var addressPath = regexp.MustCompile(`^(/[A-Za-z0-9_~-][A-Za-z0-9_~.-]*)*$`)

// OnThisComputer accepts only an address that can't lead anywhere else.
func OnThisComputer(text string) (string, error) {
	wrong := errors.New("the coding tool needs the address of a company that we know, or of a program on this computer, such as http://127.0.0.1:11434/v1")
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

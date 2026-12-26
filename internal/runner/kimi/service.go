package kimi

import (
	"time"

	"workbench/internal/prices"
	"workbench/internal/runner/relay"
)

// Training is what people read before they let Kimi work or enter a key for it.
const Training = "What you send may be used to improve and train the services of Moonshot AI."

// real is the Kimi Open Platform for the whole world. China has another one, with keys and prices of its own. The
// subscription has one too, and no price for a request, so we couldn't keep a cost limit there.
const real = "https://api.moonshot.ai/v1"

// address is another one only in a program for tests, so that nothing there can reach the company, not even by mistake:
//
//	go build -ldflags "-X workbench/internal/runner/kimi.address=http://127.0.0.1:1/v1" ./cmd/runner
var address = real

// Pretend says whether this program was built for tests.
func Pretend() bool { return address != real }

// Model is for agents without a model of their own. It's in our list of prices.
const Model = "kimi-k3.1-pro"

// Service is who answers Kimi. It's always the company, and only with a model whose price we know.
func Service(model string, at time.Time) (relay.Service, error) { return serviceAt(address, model, at) }

func serviceAt(address, model string, at time.Time) (relay.Service, error) {
	return relay.ServiceFor(address, model, map[string]prices.Company{address: prices.Moonshot}, at)
}

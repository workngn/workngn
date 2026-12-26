package kimi

import (
	"time"

	"workbench/internal/prices"
	"workbench/internal/runner/relay"
)

// Training is what people read before they let Kimi work or enter a key for it.
const Training = "What you send may be used to improve and train the services of Moonshot AI."

// address is the Kimi Open Platform for the whole world. China has another one, with keys and prices of its own. The
// subscription has one too, and no price for a request, so we couldn't keep a cost limit there.
const address = "https://api.moonshot.ai/v1"

// Service is who answers Kimi. It's always the company, and only with a model whose price we know.
func Service(model string, at time.Time) (relay.Service, error) { return serviceAt(address, model, at) }

func serviceAt(address, model string, at time.Time) (relay.Service, error) {
	return relay.ServiceFor(address, model, map[string]prices.Company{address: prices.Moonshot}, at)
}

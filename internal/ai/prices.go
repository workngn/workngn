package ai

import "workbench/internal/prices"

// The list of prices is in a package of its own, because the runner needs it too.
type (
	Money  = prices.Money
	Price  = prices.Price
	tokens = prices.Tokens
)

const (
	Dollar     = prices.Dollar
	PricesFrom = prices.From
	mostPrice  = prices.Most
)

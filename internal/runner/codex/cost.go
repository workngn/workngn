package codex

import (
	"time"

	"workbench/internal/prices"
)

// tokens is what Codex counts. The repeated part of the input is in Input too.
type tokens struct {
	Input  int64 `json:"inputTokens"`
	Kept   int64 `json:"cacheWriteInputTokens"`
	Output int64 `json:"outputTokens"` // with what the model thinks
}

// bill estimates what a run costs. Codex doesn't say it, so we take its tokens and OpenAI's prices. We know no
// lower price for repeated text, so the estimate is rather too high.
type bill struct {
	at      func() time.Time
	price   prices.Price
	total   tokens // of the whole session, until the last request
	started bool
	cost    prices.Money
	unclear bool // our prices don't hold for one of the requests, or Codex may have left one out
}

// model changes the price for what follows. It's false if nobody knows it.
func (b *bill) model(name string) (known bool) {
	b.price, known = prices.Listed(prices.OpenAI, name, b.at())
	return known
}

// before takes the count of the session's earlier runs.
func (b *bill) before(total tokens) { b.started, b.total = true, total }

// add counts one request more. The total also has the earlier runs of a session, and it catches a request that
// we never heard of.
func (b *bill) add(total, last tokens) {
	if !b.started {
		b.started, b.total = true, tokens{total.Input - last.Input, total.Kept - last.Kept, total.Output - last.Output}
	}
	used := prices.Tokens{Input: total.Input - b.total.Input, Remembered: total.Kept - b.total.Kept, Output: total.Output - b.total.Output}
	if min(used.Input, used.Remembered, used.Output) < 0 || last.Input > prices.LongestInput {
		b.unclear = true
	}
	b.total = total
	b.cost += b.price.Cost(prices.Tokens{Input: max(used.Input, 0), Remembered: max(used.Remembered, 0), Output: max(used.Output, 0)})
}

// sum is in US$. It isn't known if nothing was counted.
func (b *bill) sum() (cost float64, known bool) {
	return float64(b.cost) / float64(prices.Dollar), b.started && b.cost > 0 && !b.unclear
}

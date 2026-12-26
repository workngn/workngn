package prices

import "cmp"

// Kept is what one request to Anthropic used. Its price depends on what the company kept of the text. The first four
// together are the whole text that we sent.
type Kept struct {
	New    int64 // read for the first time, and not kept
	Short  int64 // kept for five minutes
	Long   int64 // kept for an hour
	Known  int64 // still kept from an earlier request
	Output int64
}

// Input is the length of the whole text that we sent.
func (k Kept) Input() int64 { return k.New + k.Short + k.Long + k.Known }

// knownShare says which part of the normal price Anthropic asks for text that it still has: one of so many. For all
// others it's one of ten.
var knownShare = map[string]Money{
	"claude-fable-5-2": 40, "claude-mythos-5-2": 40, "claude-fable-5-1": 40, "claude-mythos-5-1": 40,
	"claude-opus-5-6": 20, "claude-opus-5-5": 20, "claude-sonnet-5-6": 20, "claude-sonnet-5-5": 20,
}

// mostPicture is how many tokens one picture has at most, for any model. Anthropic makes larger ones smaller. Compared
// on 2026-12-26 with https://platform.claude.com/docs/en/build-with-claude/vision
const mostPicture = 4784

// PicturesAtMost is what so many pictures in one request can cost at most: as if Anthropic kept them for an hour.
func (p Price) PicturesAtMost(model string, pictures int) Money {
	if model == "claude-haiku-5-5" {
		p = p.long() // the text beside them may be long
	}
	return Money(pictures) * mostPicture * p.Input * 2
}

// long is the price of Haiku 5.5 above LongestInput.
func (p Price) long() Price { return Price{Input: 5 * p.Input, Output: 5 * p.Output} }

// CostKept is what one request to Anthropic cost. The price is the listed one of this model.
func (p Price) CostKept(model string, used Kept) Money {
	if model == "claude-haiku-5-5" && used.Input() > LongestInput {
		p = p.long() // for the whole request, also for what was kept
	}
	share := cmp.Or(knownShare[model], 10)
	return Money(used.New)*p.Input + (Money(used.Short)*p.Input*5+3)/4 + Money(used.Long)*p.Input*2 +
		(Money(used.Known)*p.Input+share-1)/share + Money(used.Output)*p.Output
}

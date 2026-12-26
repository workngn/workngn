// Package prices has the list of what AI companies ask for their models. The server counts with it, and so
// does the runner for coding tools that name only their tokens.
package prices

import (
	"fmt"
	"time"
)

// Money is a whole number of billionths of a dollar, so adding up never rounds.
type Money int64

const (
	Cent   Money = 10_000_000
	Dollar Money = 100 * Cent
)

// Company is who asks for the money.
type Company string

const (
	Anthropic Company = "anthropic"
	OpenAI    Company = "openai"
	Google    Company = "google"
	Moonshot  Company = "moonshot" // it makes Kimi
)

// Up writes the money in dollars and cents. Part of a cent becomes a whole one.
func (m Money) Up() string { return (m + Cent - 1).Down() }

// Down is like Up, but leaves out part of a Cent.
func (m Money) Down() string { return fmt.Sprintf("$%d.%02d", m/Dollar, m%Dollar/Cent) }

// Price is what one token costs. A token is the small piece of text that companies charge for.
// One billionth of a dollar for a token is a thousandth of a dollar for a million of them, which
// is how the companies write their prices: 4000 is $4.00.
type Price struct {
	Input  Money // for what we send
	Output Money // for the answer, and for what the model thinks before it
}

// Most is $10,000 for a million tokens. Far more than anyone asks, and small enough to count with.
const Most Money = 10_000_000

// Tokens is what one request used.
type Tokens struct {
	Input, Output int64
	Remembered    int64 // the part of the input that the company kept for the next request, for a quarter more
}

// Cost is what one request cost.
func (p Price) Cost(used Tokens) Money {
	return Money(used.Input)*p.Input + (Money(used.Remembered)*p.Input+3)/4 + Money(used.Output)*p.Output
}

// LongestInput is in tokens. For a longer text, some models cost more than the list says.
const LongestInput = 100_000

// From is the day on which the list below was compared with the companies' own pages:
//
//	Anthropic: https://platform.claude.com/docs/en/about-claude/pricing (compared again two days later)
//	           https://platform.claude.com/docs/en/about-claude/model-deprecations (the names of the models)
//	OpenAI:    https://developers.openai.com/api/docs/pricing
//	Google:    https://aistudio.google.com/docs/pricing
//	Moonshot:  https://platform.kimi.ai/docs/pricing/chat (compared two days later)
//
// These are the normal prices for text. A model that costs more for a long text has the price for
// up to LongestInput tokens, so nobody may use it for a longer one. A name that a page doesn't show isn't
// here, even if a similar one is: OpenAI's dated versions once had other prices. An owner
// enters those, and also corrects a price if their account pays another one, for example 10% more
// for regional processing.
const From = "2026-12-24"

var prices = map[Company]map[string]Price{
	Anthropic: {
		"claude-fable-5-2":          {8000, 40000},
		"claude-mythos-5-2":         {8000, 40000},
		"claude-fable-5-1":          {10000, 50000},
		"claude-mythos-5-1":         {10000, 50000},
		"claude-fable-5":            {10000, 50000},
		"claude-mythos-5":           {10000, 50000},
		"claude-opus-5-6":           {4000, 20000},
		"claude-opus-5-5":           {4000, 20000},
		"claude-opus-5":             {5000, 25000},
		"claude-opus-4-8":           {5000, 25000},
		"claude-opus-4-7":           {5000, 25000},
		"claude-opus-4-6":           {5000, 25000},
		"claude-opus-4-5-20251101":  {5000, 25000},
		"claude-sonnet-5-6":         {2000, 10000},
		"claude-sonnet-5-5":         {2000, 10000},
		"claude-sonnet-5":           {2000, 10000},
		"claude-sonnet-4-6":         {3000, 15000},
		"claude-haiku-5-5":          {100, 500}, // five times as much above 100,000 tokens
		"claude-haiku-4-5-20251001": {1000, 5000},
	},
	OpenAI: {
		"gpt-6.3-astra": {8000, 40000},
		"gpt-6.2-astra": {8000, 40000},
		"gpt-6-astra":   {10000, 50000},
		"gpt-6.2-sol":   {2000, 10000},
		"gpt-6.1-sol":   {2000, 10000},
		"gpt-6-sol":     {2000, 10000},
		"gpt-6.1-terra": {1000, 5000},
		"gpt-6-luna":    {100, 500},
		"gpt-5.6-sol":   {5000, 30000},
		"gpt-5.6-terra": {2000, 12000},
		"gpt-5.6-luna":  {200, 1200},
		"gpt-5.5":       {5000, 30000},
		"gpt-5.5-pro":   {30000, 180000},
		"gpt-5.4":       {2500, 15000},
		"gpt-5.4-pro":   {30000, 180000},
		"gpt-5.4-mini":  {750, 4500},
		"gpt-5.4-nano":  {200, 1250},
		"gpt-5.2":       {1750, 14000},
		"gpt-5.2-pro":   {21000, 168000},
		"gpt-5.1":       {1250, 10000},
		"gpt-4.1":       {2000, 8000},
		"gpt-4.1-mini":  {400, 1600},
		"gpt-4o":        {2500, 10000},
		"gpt-4o-mini":   {150, 600},
	},
	Google: {
		"gemini-4-carbon":        {4000, 20000},
		"gemini-4-neon":          {3000, 15000},
		"gemini-4-hydrogen":      {1500, 7500},
		"gemini-helium":          {1500, 7500},
		"gemini-3.8-flash":       {750, 3750}, // see laterPrices
		"gemini-3.6-flash":       {750, 3750}, // see laterPrices
		"gemini-3.5-flash-lite":  {300, 2500},
		"gemini-3.1-flash-lite":  {250, 1500},
		"gemini-3.1-pro-preview": {2000, 12000},
		"gemini-3-flash-preview": {500, 3000},
		"gemini-2.5-flash-lite":  {100, 400},
	},
	Moonshot: { // kimi-k3.2-flash isn't sold to everyone yet
		"kimi-k3.1-pro":           {2000, 10000},
		"kimi-k3.1-pro-highspeed": {4000, 20000},
		"kimi-k3":                 {3000, 15000},
	},
}

// laterPrices are the ones that a page announces. They start at midnight in UTC. That is before
// midnight in America, so we rather count too much for some hours than too little.
var laterPrices = []struct {
	company Company
	model   string
	from    time.Time
	price   Price
}{
	{Google, "gemini-3.8-flash", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Price{1500, 7500}},
	{Google, "gemini-3.6-flash", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Price{1500, 7500}},
}

// Span returns the lowest and the highest prices of a company in our list at one moment. They can be of different models.
func Span(company Company, at time.Time) (least, most Price) {
	for model := range prices[company] {
		price, _ := Listed(company, model, at)
		if least == (Price{}) {
			least = price
		}
		least = Price{min(least.Input, price.Input), min(least.Output, price.Output)}
		most = Price{max(most.Input, price.Input), max(most.Output, price.Output)}
	}
	return least, most
}

// Listed returns the price from our list at one moment, and whether we know one.
func Listed(company Company, model string, at time.Time) (Price, bool) {
	price, known := prices[company][model]
	for _, later := range laterPrices {
		if later.company == company && later.model == model && !at.Before(later.from) {
			price, known = later.price, true
		}
	}
	return price, known
}

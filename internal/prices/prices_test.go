package prices

import (
	"testing"
	"time"
)

func TestPricesFromTheList(t *testing.T) {
	t.Parallel()
	today := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	newYear := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		company Company
		model   string
		at      time.Time
		want    Price
		known   bool
	}{
		{Anthropic, "claude-opus-5-6", today, Price{4000, 20000}, true},
		{OpenAI, "gpt-6-luna", today, Price{100, 500}, true},
		{Google, "gemini-3.8-flash", newYear.Add(-time.Second), Price{750, 3750}, true},
		{Google, "gemini-3.8-flash", newYear, Price{1500, 7500}, true},
		{Google, "gemini-3.6-flash", newYear.In(time.FixedZone("", -8*3600)), Price{1500, 7500}, true},
		{Google, "gemini-helium", newYear, Price{1500, 7500}, true},
		{OpenAI, "gpt-4o-2024-05-13", today, Price{}, false}, // nobody confirmed it
		{Google, "gpt-6-luna", today, Price{}, false},
		{Moonshot, "kimi-k3.1-pro", today, Price{2000, 10000}, true},
		{Moonshot, "kimi-k3.2-flash", today, Price{}, false}, // not sold to everyone
		{"compatible", "gpt-6-luna", today, Price{}, false},  // someone else runs it, at their own price
	} {
		if got, known := Listed(tt.company, tt.model, tt.at); got != tt.want || known != tt.known {
			t.Errorf("%s %s: %v %v", tt.company, tt.model, got, known)
		}
	}
	for company, models := range prices {
		least, most := Span(company, newYear)
		for model := range models {
			if price, _ := Listed(company, model, newYear); min(price.Input, least.Input) != least.Input || max(price.Input, most.Input) != most.Input || price.Output < least.Output || price.Output > most.Output {
				t.Errorf("%s %s: %v isn't between %v and %v", company, model, price, least, most)
			}
		}
		for model, price := range models {
			if model == "" || price.Input <= 0 || price.Output < price.Input || price.Output > Most {
				t.Errorf("%s %s: %v", company, model, price)
			}
		}
	}
}

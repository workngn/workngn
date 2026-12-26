package prices

import (
	"testing"
	"time"
)

func TestCostKept(t *testing.T) {
	t.Parallel()
	const million = 1_000_000
	for _, test := range []struct {
		model string
		used  Kept
		want  Money
	}{
		{"claude-opus-5-6", Kept{New: 10_000, Known: 40_000}, 4*Cent + 8*Cent/10}, // the example on Anthropic's page
		{"claude-opus-5-6", Kept{Short: million}, 5 * Dollar},
		{"claude-opus-5-6", Kept{Long: million}, 8 * Dollar},
		{"claude-opus-5-6", Kept{Output: million}, 20 * Dollar},
		{"claude-opus-5", Kept{Known: million}, 50 * Cent},
		{"claude-fable-5-2", Kept{Known: million}, 20 * Cent},
		{"claude-haiku-4-5-20251001", Kept{Known: million}, 10 * Cent},
		{"claude-haiku-5-5", Kept{New: 60_000, Known: 40_000, Output: 1000}, 600*Cent/1000 + 40*Cent/1000 + 50*Cent/1000},
		{"claude-haiku-5-5", Kept{New: 60_001, Known: 40_000, Output: 1000}, 5 * (60_001*100 + 40_000*10 + 1000*500)},
	} {
		price, known := Listed(Anthropic, test.model, time.Now())
		if got := price.CostKept(test.model, test.used); !known || got != test.want {
			t.Errorf("%s %+v: %d, not %d", test.model, test.used, got, test.want)
		}
	}
}

package kimi

import (
	"testing"
	"time"

	"workbench/internal/prices"
)

func TestService(t *testing.T) {
	t.Parallel()
	got, err := Service("kimi-k3", time.Now())
	if err != nil || got.Company != prices.Moonshot || got.Free || got.Address != "https://api.moonshot.ai/v1" || got.Price != (prices.Price{Input: 3000, Output: 15000}) {
		t.Errorf("%+v %v", got, err)
	}
	for _, model := range []string{"", "kimi-for-coding", "kimi-k3.2-flash", "gpt-6-sol"} { // no price, so no limit
		if _, err := Service(model, time.Now()); err == nil {
			t.Errorf("%q", model)
		}
	}
}

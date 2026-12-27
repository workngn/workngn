package codex

import (
	"encoding/json"
	"testing"
)

func TestIncompleteUsage(t *testing.T) {
	for _, field := range []string{"total", "last"} {
		for _, missing := range []string{"", "inputTokens", "outputTokens", "cacheWriteInputTokens", "cachedInputTokens"} {
			full := func() map[string]any {
				return map[string]any{"inputTokens": 100, "outputTokens": 50, "cacheWriteInputTokens": 0, "cachedInputTokens": 0}
			}
			usage := map[string]map[string]any{"total": full(), "last": full()}
			delete(usage[field], missing)
			raw, err := json.Marshal(map[string]any{"params": map[string]any{"tokenUsage": usage}})
			var m message
			if err != nil || json.Unmarshal(raw, &m) != nil {
				t.Fatal("can't read usage")
			}
			var b bill
			ok := b.add(m.Params.Usage.Total, m.Params.Usage.Last)
			if missing == "" {
				if !ok || b.tokens() == nil || b.tokens().Output != 50 {
					t.Error("an explicit zero was treated as missing")
				}
				continue
			}
			if ok || b.tokens() != nil || !b.unclear {
				t.Errorf("%s without %s counted as %+v", field, missing, b.tokens())
			}
		}
	}
}

package connected

import (
	"slices"
	"strconv"
	"strings"

	"workbench/internal/known"
	"workbench/internal/mcp"
	"workbench/internal/secrets"
)

// What a tool can do, and what an agent may do with it.
type (
	Level  = mcp.Level
	Action = mcp.Action
	Field  = mcp.Field
)

const (
	Allowed       = mcp.Allowed
	NeedsApproval = mcp.NeedsApproval
	Blocked       = mcp.Blocked
)

// repeats says whether a tool sent our key back, in any form that we know.
func repeats(actions []mcp.RawAction, key secrets.Text) bool {
	if key.Reveal() == "" {
		return false
	}
	looking := known.New(key.Reveal())
	return slices.ContainsFunc(actions, func(one mcp.RawAction) bool {
		return holds(looking, []any{one.Name, one.Title, one.Description, one.Schema})
	})
}

// holds looks at each text by itself. As JSON, a line break inside the key would hide it.
func holds(looking *known.Known, value any) bool {
	switch value := value.(type) {
	case string:
		found, err := looking.In(strings.NewReader(value))
		return found || err != nil
	case []any:
		return slices.ContainsFunc(value, func(inner any) bool { return holds(looking, inner) })
	case map[string]any:
		for name, inner := range value {
			if holds(looking, name) || holds(looking, inner) {
				return true
			}
		}
	case float64: // a key can be a number
		return holds(looking, strconv.FormatFloat(value, 'f', -1, 64))
	}
	return false
}

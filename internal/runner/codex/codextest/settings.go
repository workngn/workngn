package codextest

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
)

var tomlLine = regexp.MustCompile(`^([a-z_]+) = (.*)$`)

// ReadSettings reads only the part of TOML that we write: one value in each line, and tables in { }.
func ReadSettings(path string) object {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	all := object{}
	for line := range strings.Lines(string(text)) {
		found := tomlLine.FindStringSubmatch(strings.TrimSpace(line))
		if found == nil {
			return nil
		}
		var value any
		if json.Unmarshal([]byte(asJSON(found[2])), &value) != nil {
			return nil
		}
		all[found[1]] = value
	}
	return all
}

// asJSON replaces = between a name and its value by :, outside of texts.
func asJSON(value string) string {
	var out strings.Builder
	inText, escaped := false, false
	for _, r := range value {
		switch {
		case escaped:
			escaped = false
		case inText && r == '\\':
			escaped = true
		case r == '"':
			inText = !inText
		case !inText && r == '=':
			r = ':'
		}
		out.WriteRune(r)
	}
	return out.String()
}

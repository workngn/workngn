package journal

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"unicode/utf16"
)

const instead = `\ufffd` // the usual sign for a letter that can't be shown

// clean puts an event on one line, and replaces what the server's database can't keep: broken UTF-8,
// the zero character, and halves of a character. One such event would hold up all events after it.
func clean(event []byte) ([]byte, error) {
	var parts map[string]any // this also refuses numbers that are too large
	if len(event) > mostEvent {
		return nil, errors.New("this event is too long for a log")
	}
	event = bytes.ToValidUTF8(event, []byte("\ufffd"))
	if err := json.Unmarshal(event, &parts); err != nil || parts == nil {
		return nil, errors.New("an event in a log must be a JSON object")
	}
	var short bytes.Buffer
	if err := json.Compact(&short, event); err != nil {
		return nil, err
	}
	event = cleanEscapes(short.Bytes())
	if len(event) > mostEvent {
		return nil, errors.New("this event is too long for a log")
	}
	return event, nil
}

// cleanEscapes looks at every \u in valid JSON.
func cleanEscapes(event []byte) []byte {
	if !bytes.Contains(event, []byte(`\u`)) {
		return event
	}
	// after returns the character of a \u at a place, or -1.
	after := func(at int) rune {
		if at+6 > len(event) || event[at] != '\\' || event[at+1] != 'u' {
			return -1
		}
		number, err := strconv.ParseUint(string(event[at+2:at+6]), 16, 16)
		if err != nil {
			return -1
		}
		return rune(number)
	}
	out := make([]byte, 0, len(event))
	for at := 0; at < len(event); {
		size := 1
		if event[at] == '\\' {
			size = 2 // such as \n, or \\ before a plain u
		}
		if one := after(at); one >= 0 {
			size = 6
			if utf16.IsSurrogate(one) && utf16.DecodeRune(one, after(at+6)) != '\ufffd' {
				size = 12
			} else if one == 0 || utf16.IsSurrogate(one) {
				out = append(out, instead...)
				at += size
				continue
			}
		}
		out = append(out, event[at:at+size]...)
		at += size
	}
	return out
}

// Package known finds and hides values that we know, such as keys. The runner and the server both use it.
package known

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
)

// shortestKnown is the shortest value that we look for. Hiding "a" everywhere would leave nothing to read.
const shortestKnown = 6

// Known finds values that we know, such as the person's API key. It also finds their base64, hex and URL
// forms, and all of them with spaces or line breaks in between, because programs break long lines. An agent
// that wants to can still write a value in a form that nobody thought of.
type Known struct {
	forms   [][]byte
	longest int
}

func New(values ...string) *Known {
	k := &Known{}
	for _, value := range values {
		k.Add(value)
	}
	return k
}

// CanHide says if a value is long enough to be looked for. Spaces don't count, see squeeze.
func CanHide(value string) bool {
	short, _ := squeeze([]byte(value), false)
	return len(short) >= shortestKnown
}

// Add also looks for this value from now on.
func (k *Known) Add(value string) {
	if len(value) < shortestKnown {
		return
	}
	plain := hex.EncodeToString([]byte(value))
	var percent strings.Builder
	for _, one := range []byte(value) {
		fmt.Fprintf(&percent, "%%%02x", one)
	}
	// With \n for the end of a line, as in JSON, in a file .env and in most code, and with \" for a quote.
	inOneLine := strings.NewReplacer("\r\n", `\n`, "\n", `\n`).Replace(value)
	inJSON, _ := json.Marshal(value) // a text never fails. This one also writes & and < in another way
	var plainJSON strings.Builder
	to := json.NewEncoder(&plainJSON)
	to.SetEscapeHTML(false)
	_ = to.Encode(value)
	unquoted := func(text string) string { text = strings.TrimSpace(text); return text[1 : len(text)-1] }
	forms := []string{value, inOneLine, strings.ReplaceAll(strings.ReplaceAll(value, "\r", `\r`), "\n", `\n`), unquoted(string(inJSON)), unquoted(plainJSON.String()), plain, strings.ToUpper(plain), percent.String(), strings.ToUpper(percent.String()), url.QueryEscape(value), url.PathEscape(value)}
	for before := range 3 {
		// In base64, a text looks different after 0, 1 or 2 other bytes. The first and the last letter can
		// also stand for a part of what is beside it, so only those between them are always the same.
		bytes := append(make([]byte, before), value...)
		from, to := (before*8+5)/6, len(bytes)*8/6
		forms = append(forms, base64.RawStdEncoding.EncodeToString(bytes)[from:to], base64.RawURLEncoding.EncodeToString(bytes)[from:to])
	}
	for _, form := range forms {
		short, _ := squeeze([]byte(form), false)
		if len(short) < shortestKnown || slices.ContainsFunc(k.forms, func(one []byte) bool { return bytes.Equal(one, short) }) {
			continue
		}
		k.forms = append(k.forms, short)
		k.longest = max(k.longest, len(short))
	}
}

// squeeze leaves out spaces, line breaks and zero bytes. The last ones make a text in UTF-16 look like any
// other. With places, it also says where each byte was.
func squeeze(text []byte, places bool) (short []byte, at []int) {
	short = make([]byte, 0, len(text))
	for i, one := range text {
		switch one {
		case ' ', '\t', '\r', '\n', 0:
			continue
		}
		short = append(short, one)
		if places {
			at = append(at, i)
		}
	}
	return short, at
}

func (k *Known) holds(short []byte) bool {
	return slices.ContainsFunc(k.forms, func(form []byte) bool { return bytes.Contains(short, form) })
}

// In says if a text or a file holds a value. It never keeps the whole in memory.
func (k *Known) In(from io.Reader) (bool, error) {
	if len(k.forms) == 0 {
		return false, nil
	}
	var kept []byte // the end of what came before, because a value can lie across two parts
	part := make([]byte, 256<<10)
	for {
		n, err := from.Read(part)
		short, _ := squeeze(part[:n], false)
		if kept = append(kept, short...); k.holds(kept) {
			return true, nil
		}
		kept = slices.Clone(kept[max(0, len(kept)-k.longest+1):])
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
}

// Hide puts [hidden] in the place of each value.
func (k *Known) Hide(text string) string {
	if len(k.forms) == 0 {
		return text
	}
	if short, _ := squeeze([]byte(text), false); !k.holds(short) {
		return text
	}
	short, at := squeeze([]byte(text), true)
	gone := make([]bool, len(short))
	for _, form := range k.forms {
		for from := 0; ; {
			i := bytes.Index(short[from:], form)
			if i < 0 {
				break
			}
			for j := range form {
				gone[from+i+j] = true
			}
			from += i + 1
		}
	}
	var clean strings.Builder
	done := 0
	for i := 0; i < len(gone); i++ {
		if !gone[i] {
			continue
		}
		last := i
		for last+1 < len(gone) && gone[last+1] {
			last++
		}
		clean.WriteString(text[done:at[i]] + "[hidden]")
		done, i = at[last]+1, last
	}
	return clean.String() + text[done:]
}

package tool

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf16"
)

// A made-up key as long as a real one, put together here so that no search for leaked keys finds it.
var madeUp = "sk-" + "ant-api03-" + strings.Repeat("aB3_x-Z9", 12)

func wrap(text string, width int) string {
	var lines []string
	for part := range slices.Chunk([]byte(text), width) {
		lines = append(lines, string(part))
	}
	return strings.Join(lines, "\n")
}

func forms(value string) map[string]string {
	var percent strings.Builder
	for _, one := range hexPairs(value) {
		percent.WriteString("%" + one)
	}
	all := map[string]string{
		"plain": value, "hex": hex.EncodeToString([]byte(value)), "large hex": strings.ToUpper(hex.EncodeToString([]byte(value))),
		"hex in pairs": strings.Join(hexPairs(value), " "), "hex in lines": wrap(hex.EncodeToString([]byte(value)), 60),
		"URL": url.QueryEscape(value), "path": url.PathEscape(value), "all of a URL": percent.String(),
		"broken line": value[:7] + "\n" + value[7:],
	}
	for _, before := range []string{"", "a", "ab", "key="} {
		text := []byte(before + value + "\n")
		all["base64 after "+before] = base64.StdEncoding.EncodeToString(text)
		all["base64 for URLs after "+before] = base64.RawURLEncoding.EncodeToString(text)
		all["base64 in lines after "+before] = wrap(base64.StdEncoding.EncodeToString(text), 76)
	}
	return all
}

func hexPairs(value string) (all []string) {
	for part := range slices.Chunk([]byte(hex.EncodeToString([]byte(value))), 2) {
		all = append(all, string(part))
	}
	return all
}

func TestKnownValuesInOtherForms(t *testing.T) {
	t.Parallel()
	for _, value := range []string{madeUp, "pass word/+?&=ü%1"} {
		h, known := NewHider("/Users/ana", value), NewKnown(value)
		for name, form := range forms(value) {
			got := h.Clean("before " + form + "\nafter")
			// At most one letter on each side is left, which also stands for what is beside the value. "key="
			// before the value is no secret.
			if !regexp.MustCompile(`^before \S{0,7}\[hidden\][^\s\[]{0,5}\nafter$`).MatchString(got) {
				t.Errorf("%s: %q", name, got)
			}
			if in, err := known.In(iotest.OneByteReader(strings.NewReader("x" + form))); err != nil || !in {
				t.Errorf("%s isn't found: %v", name, err)
			}
		}
	}
	wide := []byte{0xff, 0xfe}
	for _, one := range utf16.Encode([]rune("key " + madeUp)) {
		wide = append(wide, byte(one), byte(one>>8))
	}
	if in, _ := NewKnown(madeUp).In(bytes.NewReader(wide)); !in {
		t.Error("it isn't found in UTF-16")
	}
}

// A key with several lines often stands in one line, with \n for each end of a line.
func TestAKnownValueWithSeveralLines(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"first-part\nsecond \"part\"\nthird", "first-part\r\nsecond\r\nthird"} {
		h, known := NewHider("/Users/ana", value), NewKnown(value)
		inJSON, _ := json.Marshal(value)
		for name, form := range map[string]string{
			"as it is": value, "in JSON": strings.Trim(string(inJSON), `"`), "with \\n": strings.NewReplacer("\r", "", "\n", `\n`).Replace(value),
		} {
			if got := h.Clean("It is " + form + ", I think."); got != "It is [hidden], I think." {
				t.Errorf("%s: %q", name, got)
			}
			if in, err := known.In(strings.NewReader("KEY=" + form)); err != nil || !in {
				t.Errorf("%s isn't found: %v", name, err)
			}
		}
	}
}

func TestKnownValuesAcrossTwoParts(t *testing.T) {
	t.Parallel()
	known := NewKnown(madeUp)
	for _, before := range []int{256<<10 - 60, 256<<10 - 1, 256 << 10} {
		if in, err := known.In(strings.NewReader(strings.Repeat("z", before) + madeUp)); err != nil || !in {
			t.Errorf("after %d bytes: %v, %v", before, in, err)
		}
	}
}

func TestOtherTextsStayAsTheyAre(t *testing.T) {
	t.Parallel()
	text := "Two lines  with\n\tspaces, " + base64.StdEncoding.EncodeToString([]byte("something else that is long enough")) + " and 736b2d."
	if got := NewHider("/Users/ana", madeUp, "abc", "").Clean(text); got != text {
		t.Errorf("it became %q", got)
	}
	for _, known := range []*Known{NewKnown(), NewKnown("abc"), NewKnown(madeUp)} {
		if in, err := known.In(strings.NewReader(text + madeUp[:50])); in || err != nil {
			t.Errorf("found: %v, %v", in, err)
		}
	}
}

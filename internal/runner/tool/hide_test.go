package tool

import (
	"strings"
	"testing"
	"testing/iotest"
)

// Whatever is cut, no part of a key may stay.
func TestNoPartOfAKeyInErrors(t *testing.T) {
	t.Parallel()
	const key = "runner-key-0123456789"
	const read, most = 400, 100
	h := NewHider("/Users/ana", key)
	for _, noise := range []string{"z", "\x01"} { // the second kind disappears, so the text gets shorter
		for _, cut := range []int{read, most} {
			for after := cut - 2*len(key); after <= cut+2*len(key); after++ {
				text := strings.Repeat("a line\n", 200) + key + strings.Repeat(noise, after-6) + "\nend.\n"
				got, wasCut := h.last(iotest.OneByteReader(strings.NewReader(text)), read, most)
				for part := range len(key) - 4 {
					if strings.Contains(got, key[part:part+5]) {
						t.Fatalf("%d bytes after the key: %q", after, got)
					}
				}
				if !wasCut || !strings.HasSuffix(got, "end.\n") || len(got) > most {
					t.Fatalf("%d bytes after the key: %q, cut: %v", after, got, wasCut)
				}
			}
		}
	}
	for _, after := range []int{mostRead - 10, mostRead - 20, mostRead, mostRead + 10} {
		if e := h.Event(Output, key+strings.Repeat("\x01", after-4)+"\nend", ""); e.Text != "end" || !e.Cut {
			t.Errorf("an event shows %q, cut: %v", e.Text, e.Cut)
		}
	}
}

// Only the end of a private key is left, because the output was cut in the middle of it.
func TestThePartOfAPrivateKey(t *testing.T) {
	t.Parallel()
	lines := strings.Repeat("MIIabcdefghijklmnopqrstuvwxyz0123456789\n", 20)
	key := "-----BEGIN PRIVATE" + " KEY-----\n" + lines + "-----END PRIVATE" + " KEY-----\n"
	got, _ := NewHider("/Users/ana").last(strings.NewReader(key+"the end\n"), 400, 300)
	if strings.Contains(got, "MIIabc") || !strings.Contains(got, "the end") {
		t.Errorf("it shows %q", got)
	}
	if got := NewHider("/Users/ana").Clean("before\n" + key + "after"); got != "before\n[hidden]\nafter" {
		t.Errorf("a whole key: %q", got)
	}
}

func TestClean(t *testing.T) {
	t.Parallel()
	h := NewHider("/Users/ana", "runner-key-1", "abc")
	// Put together here, so that no search for leaked keys finds this file.
	fake := func(parts ...string) string { return strings.Join(parts, "") }
	for text, want := range map[string]string{
		"nothing special\n\tat all":                             "nothing special\n\tat all",
		"it is runner-key-1!":                                   "it is [hidden]!",
		"abc stays, because it's too short":                     "abc stays, because it's too short",
		"runner\x00-key\u200b-1":                                "[hidden]",
		"a\x1b[31mred\x1b[0m\r\nb\u202e":                        "a[31mred[0m\nb",
		"/Users/ana/app and /private/Users/ana/x":               "~/app and /private~/x",
		"-Users-ana-app, /home/ana/x, /Users/bo":                "-Users-someone-app, /home/someone/x, /Users/bo",
		fake("sk-", "ant-api03-abcdefghijklmnop"):               "[hidden]",
		fake("gh", "p_abcdefghijklmnopqrstuvwxyz0123") + " end": "[hidden] end",
		fake("AKIA", "ABCDEFGHIJKLMNOP"):                        "[hidden]",
		fake("AQ.", "made-up_KEY-0123456789"):                   "[hidden]",
		fake("-----BEGIN RSA PRIVATE", " KEY-----\nabc\n-----END RSA PRIVATE", " KEY-----\nrest"): "[hidden]\nrest",
		fake("-----BEGIN PRIVATE", " KEY-----\nabc cut off"):                                      "[hidden]",
		`API_TOKEN=abcdefgh "password": "hunter22"`:                                               `API_TOKEN=[hidden] "password": "[hidden]"`,
		"Authorization: Bearer abcdefghijklmnop":                                                  "Authorization: Bearer [hidden]",
		"postgres://app:geheim@example.com/db":                                                    "postgres://app:[hidden]@example.com/db",
		"broken \xff text":                                                                        "broken \uFFFD text",
	} {
		if got := h.Clean(text); got != want {
			t.Errorf("%q\n got %q\nwant %q", text, got, want)
		}
	}
}

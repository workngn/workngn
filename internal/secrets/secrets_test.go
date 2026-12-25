package secrets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const recognizable = "sk-recognizable-0123456789"

func TestATextNeverShowsItself(t *testing.T) {
	text := NewText(recognizable)
	type holder struct {
		Shown  Text
		hidden Text // fmt can't call methods on a field like this one
	}
	inside := holder{text, text}
	var all bytes.Buffer
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		fmt.Fprintf(&all, verb+verb+verb+verb+"\n", text, &text, inside, &inside)
	}
	fmt.Fprintln(&all, text, inside, []Text{text}, map[string]Text{"key": text}, fmt.Errorf("wrong: %v", text))
	encoded, err := json.Marshal(map[string]any{"text": text, "inside": inside})
	if err != nil {
		t.Fatal(err)
	}
	all.Write(encoded)
	for _, handler := range []slog.Handler{slog.NewTextHandler(&all, nil), slog.NewJSONHandler(&all, nil)} {
		slog.New(handler).Error("x", "text", text, "inside", inside, "pointer", &inside)
	}
	for _, trace := range []string{recognizable, fmt.Sprintf("%x", recognizable), fmt.Sprintf("%X", recognizable), "115 107 45 114"} {
		if strings.Contains(all.String(), trace) {
			t.Errorf("%q is in %s", trace, all.String())
		}
	}
	if fmt.Sprint(text) != "[hidden]" || text.Reveal() != recognizable {
		t.Errorf("%v %q", text, text.Reveal())
	}
	if (Text{}).Reveal() != "" {
		t.Error("an empty text isn't empty")
	}
}

func TestSealAndOpen(t *testing.T) {
	box := NewBox(NewKey())
	place := At("ai key", "acme", "7")
	sealed, err := box.Seal(place, NewText(recognizable))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("recognizable")) {
		t.Fatal("it isn't encrypted")
	}
	if got, err := box.Open(place, sealed); err != nil || got.Reveal() != recognizable {
		t.Fatalf("%q %v", got.Reveal(), err)
	}
	again, err := box.Seal(place, NewText(recognizable))
	if err != nil || bytes.Equal(sealed, again) {
		t.Errorf("the same text twice looks the same, err=%v", err)
	}

	changed := bytes.Clone(sealed)
	changed[len(changed)-1] ^= 1
	for name, try := range map[string]struct {
		box    *Box
		place  Place
		sealed []byte
	}{
		"another workspace": {box, At("ai key", "other", "7"), sealed},
		"another service":   {box, At("ai key", "acme", "8"), sealed},
		"another purpose":   {box, At("tool key", "acme", "7"), sealed},
		"moved borders":     {box, At("ai key", "acme7", ""), sealed},
		"another key":       {NewBox(NewKey()), place, sealed},
		"changed":           {box, place, changed},
		"cut off":           {box, place, sealed[:5]},
		"empty":             {box, place, nil},
	} {
		if got, err := try.box.Open(try.place, try.sealed); !errors.Is(err, ErrCannotOpen) || got.Reveal() != "" {
			t.Errorf("%s: %q %v", name, got.Reveal(), err)
		}
	}
}

func TestAMissingOrBrokenKey(t *testing.T) {
	good := NewKey().Reveal()
	for name, tt := range map[string]struct {
		key  string
		want error
	}{
		"missing":      {"", ErrNoKey},
		"cut off":      {good[:20], ErrBrokenKey},
		"too long":     {good + good, ErrBrokenKey},
		"not a key":    {"my-secret-word", ErrBrokenKey},
		"wrong letter": {"!" + good[1:], ErrBrokenKey},
	} {
		box := NewBox(NewText(tt.key))
		_, sealing := box.Seal(At("x"), NewText("y"))
		_, opening := box.Open(At("x"), []byte("a long enough piece of sealed text, not a real one"))
		for _, err := range []error{box.Problem(), sealing, opening} {
			if !errors.Is(err, tt.want) || (tt.key != "" && strings.Contains(err.Error(), tt.key)) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	if err := NewBox(NewText(good)).Problem(); err != nil {
		t.Error(err)
	}
	if err := NewBox(NewText(" " + good + "\n")).Problem(); err != nil {
		t.Errorf("a key with a line break behind it: %v", err)
	}
	if NewKey().Reveal() == good {
		t.Error("two new keys are the same")
	}
}

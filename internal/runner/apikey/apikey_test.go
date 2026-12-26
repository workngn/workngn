package apikey_test

import (
	"errors"
	"strings"
	"testing"

	"workbench/internal/prices"
	"workbench/internal/runner/apikey"
	"workbench/internal/runner/apikey/pretend"
)

const key = "sk-ant-api03-made-up_KEY-0123456789"

func TestSaveReplaceDelete(t *testing.T) {
	t.Parallel()
	place := &pretend.Place{}
	if _, err := apikey.Read(t.Context(), place); !errors.Is(err, apikey.ErrNoKey) {
		t.Error(err)
	}
	for _, one := range []string{key, key + "-newer"} {
		if err := apikey.Save(t.Context(), place, one); err != nil {
			t.Fatal(err)
		}
		if got, err := apikey.Read(t.Context(), place); got != one || err != nil {
			t.Errorf("%q, %v", got, err)
		}
	}
	place.Forgetful = true
	if err := apikey.Save(t.Context(), place, key); !errors.Is(err, apikey.ErrUnread) {
		t.Errorf("the old key stayed, but: %v", err)
	}
	if err := apikey.Delete(t.Context(), place); err != nil {
		t.Fatal(err)
	}
	if err := apikey.Delete(t.Context(), place); !errors.Is(err, apikey.ErrNoKey) {
		t.Error(err)
	}
}

func TestStrangeKeys(t *testing.T) {
	t.Parallel()
	place := &pretend.Place{}
	for _, strange := range []string{
		"", "hunter2", "sk-ant-short", key + "\ndelete", key + " -A", key + `"`, key + "'", key + "\\", key + "\x00", key + "é", " " + key, key + "\r",
		"-" + key, "sk-ant-oat01-" + strings.Repeat("a", 90), "sk-ant-admin01-" + strings.Repeat("a", 90), "sk-ant-api03-" + strings.Repeat("a", 300),
	} {
		err := apikey.Save(t.Context(), place, strange)
		if !errors.Is(err, apikey.ErrBadKey) || strange != "" && strings.Contains(err.Error(), strange) {
			t.Errorf("%q: %v", strange, err)
		}
	}
	if there, _ := place.Has(t.Context()); there {
		t.Error("something was saved")
	}
}

// Whatever a place says, a run hears one of two errors, without a part of the key.
func TestABrokenPlace(t *testing.T) {
	t.Parallel()
	place := &pretend.Place{Broken: errors.New("can't open " + key)}
	got, err := apikey.Read(t.Context(), place)
	for _, err := range []error{err, apikey.Save(t.Context(), place, key), apikey.Delete(t.Context(), place)} {
		if !errors.Is(err, apikey.ErrUnread) || errors.Is(err, apikey.ErrNoKey) || strings.Contains(err.Error(), key) {
			t.Error(err)
		}
	}
	if got != "" {
		t.Error(got)
	}
	if _, err := apikey.Read(t.Context(), nil); !errors.Is(err, apikey.ErrNoKey) {
		t.Errorf("without a place: %v", err)
	}
}

const (
	openAIKey = "sk-proj-made-up_KEY-0123456789"
	googleKey = "AIzaMadeUp_KEY-0123456789012345678901-x"
)

func TestTheKeyOfAnotherCompany(t *testing.T) {
	t.Parallel()
	place := &pretend.Place{}
	reads := func(of prices.Company, key string) {
		t.Helper()
		if gotOf, got, err := apikey.ReadOther(t.Context(), place); gotOf != of || got != key || err != nil {
			t.Errorf("%q %q %v", gotOf, got, err)
		}
	}
	for _, one := range []struct {
		of  prices.Company
		key string
	}{{prices.OpenAI, openAIKey}, {prices.OpenAI, "sk-" + strings.Repeat("a", 48)}, {prices.OpenAI, "sk-svcacct-" + strings.Repeat("a", 150)}, {prices.Google, googleKey},
		{prices.Moonshot, "sk-ms-made-up_KEY-0123456789"}, {prices.Moonshot, "sk-" + strings.Repeat("a", 48)}, {prices.Google, "AQ.made-up_KEY-0123456789"}} {
		if err := apikey.SaveFor(t.Context(), place, one.of, one.key); err != nil {
			t.Fatal(one.of, err)
		}
		reads(one.of, one.key)
	}
	last := "AQ.made-up_KEY-0123456789"
	for _, strange := range []struct {
		of  prices.Company
		key string
	}{
		{prices.OpenAI, googleKey}, {prices.Google, openAIKey}, {prices.OpenAI, key}, {prices.Anthropic, key}, {"openai ", openAIKey}, {"", openAIKey}, {prices.OpenAI, ""},
		{prices.OpenAI, "sk-admin-" + strings.Repeat("a", 60)}, {prices.OpenAI, openAIKey + "\nX: y"}, {prices.OpenAI, openAIKey + " "}, {prices.Google, googleKey + "\r"}, {prices.Google, googleKey + "é"},
		{prices.Moonshot, "sk-kimi-" + strings.Repeat("a", 48)}, {prices.Moonshot, openAIKey}, {prices.Moonshot, key}, {prices.OpenAI, "sk-ms-made-up_KEY-0123456789"},
	} {
		if err := apikey.SaveFor(t.Context(), place, strange.of, strange.key); !errors.Is(err, apikey.ErrOtherKey) || strange.key != "" && strings.Contains(err.Error(), strange.key) {
			t.Errorf("%q %q: %v", strange.of, strange.key, err)
		}
	}
	reads(prices.Google, last)

	place.Forgetful = true
	if err := apikey.SaveFor(t.Context(), place, prices.OpenAI, openAIKey); !errors.Is(err, apikey.ErrUnread) {
		t.Errorf("the old key stayed, but: %v", err)
	}
	place.Forgetful = false
	for _, text := range []string{openAIKey, key, "google " + openAIKey, "anthropic " + key, "openai  " + openAIKey} { // somebody else wrote it
		if err := place.Save(t.Context(), text); err != nil {
			t.Fatal(err)
		}
		if of, got, err := apikey.ReadOther(t.Context(), place); of != "" || got != "" || !errors.Is(err, apikey.ErrUnread) {
			t.Errorf("%q: %q %q %v", text, of, got, err)
		}
	}
	if _, _, err := apikey.ReadOther(t.Context(), nil); !errors.Is(err, apikey.ErrNoKey) {
		t.Error(err)
	}
}

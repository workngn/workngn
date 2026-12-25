package apikey_test

import (
	"errors"
	"strings"
	"testing"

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

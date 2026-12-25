package ai

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func TestAddressesPeopleType(t *testing.T) {
	local := []netip.AddrPort{netip.MustParseAddrPort("192.168.1.20:11434")}
	for text, want := range map[string]string{
		"https://ai.example.com/v1":           "https://ai.example.com/v1",
		" https://AI.Example.com:443/v1/ ":    "https://ai.example.com/v1",
		"https://ai.example.com:8443":         "https://ai.example.com:8443",
		"HTTP://192.168.1.20:11434/v1":        "http://192.168.1.20:11434/v1",
		"http://models.example.com:11434/v1":  "http://models.example.com:11434/v1", // checked when connecting
		"https://[2606:4700:4700::1111]:9/v1": "https://[2606:4700:4700::1111]:9/v1",
	} {
		if got, err := cleanAddress(text, local); err != nil || got != want {
			t.Errorf("%q: %q %v", text, got, err)
		}
	}
	for _, text := range []string{
		"", "ai.example.com", "ftp://ai.example.com", "https://", "https://:443", "https://me:secret-word@ai.example.com", "https://ai.example.com?key=secret-word",
		"https://ai.example.com/?", "https://ai.example.com#secret-word", "https://ai.example.com:0", "https://ai.example.com:99999", "https://ai.example.com:",
		"https://ai example.com", "https://ai.example.com/a b", "https://ai.example.com/../x", "https://ai.example.com/%2e%2e/x", "https:ai.example.com",
		"https://ai.example.com/" + strings.Repeat("a", 300), "https://exämple.com", "https://[fe80::1%25en0]/v1",
	} {
		if got, err := cleanAddress(text, local); !errors.Is(err, ErrInvalidAddress) {
			t.Errorf("%q: %q %v", text, got, err)
		} else if strings.Contains(err.Error(), "secret-word") {
			t.Errorf("%v repeats what was typed", err)
		}
	}
	for _, text := range []string{"https://127.0.0.1", "https://192.168.1.20", "http://192.168.1.20:80", "https://[::1]:8080/v1", "http://8.8.8.8/v1"} {
		if _, err := cleanAddress(text, local); !errors.Is(err, ErrUnsafeAddress) {
			t.Errorf("%q: %v", text, err)
		}
	}
	if _, err := cleanAddress("http://models.example.com", nil); !errors.Is(err, ErrUnsafeAddress) {
		t.Errorf("not encrypted, and no local service is allowed: %v", err)
	}
}

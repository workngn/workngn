package mail

import (
	"strings"
	"testing"

	"workbench/internal/config"
	"workbench/internal/mailtest"
)

func TestRefusedSenderNamesSetting(t *testing.T) {
	server := (&mailtest.Server{Refuse: map[string]string{"MAIL": "550 private detail"}}).Start(t)
	err := New(config.Mail{Server: server.Address, From: "team@example.com"}).Send(soon(t), "ana@example.com", "Welcome", "Hello")
	if err == nil || !strings.Contains(err.Error(), "MAIL_FROM") || !strings.Contains(err.Error(), "550") || strings.Contains(err.Error(), "private detail") {
		t.Error("expected sender setting and refusal code only")
	}
}

func TestRefusedSignInNamesSettings(t *testing.T) {
	server := (&mailtest.Server{Refuse: map[string]string{"AUTH": "535 private detail"}}).Start(t)
	err := New(config.Mail{Server: server.Address, From: "team@example.com", User: "team", Password: "secret"}).Send(soon(t), "ana@example.com", "Welcome", "Hello")
	if err == nil || !strings.Contains(err.Error(), "MAIL_USER and MAIL_PASSWORD") || !strings.Contains(err.Error(), "535") || strings.Contains(err.Error(), "private detail") {
		t.Error("expected the settings and the refusal code only")
	}
}

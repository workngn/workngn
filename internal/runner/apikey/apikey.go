// Package apikey keeps the person's own API key for Claude Code on their computer. Where it lies is a
// Place. There is no real one yet: the first real runs must show which place an agent can't read.
package apikey

import (
	"context"
	"errors"
	"fmt"
	"regexp"
)

var (
	ErrNoKey   = errors.New("there is no API key for Claude Code on this computer")
	ErrUnread  = errors.New("the place for the API key didn't answer as it should, so we don't know whether there is one")
	ErrBadKey  = errors.New("this isn't an API key for Claude. It begins with sk-ant-api")
	ErrNoPlace = fmt.Errorf("this version of the runner can't keep an API key on this computer yet: %w", ErrNoKey)
)

// Place is where the key lies. No error of a place may contain a part of the key.
type Place interface {
	// Where says it in words for people, and also whether backups contain the key. It is a whole sentence.
	Where() string
	Save(ctx context.Context, key string) error // in the place of an older one
	Read(ctx context.Context) (string, error)   // ErrNoKey if there is none
	Has(ctx context.Context) (bool, error)      // without reading the key
	Delete(ctx context.Context) error           // ErrNoKey if there is none
}

// An API key has only these characters, so nothing in it can end a line or be read as a command. Keys
// for a subscription (oat) and for managing an organization (admin) look similar and are refused.
var form = regexp.MustCompile(`^sk-ant-api[0-9]{2}-[A-Za-z0-9_-]{16,200}$`)

// Save checks the key's form and keeps it. Then it reads the key again, because a place could fail
// without saying so, and an older key would stay.
func Save(ctx context.Context, place Place, key string) error {
	if place == nil {
		return ErrNoPlace
	}
	if !form.MatchString(key) {
		return ErrBadKey
	}
	if err := place.Save(ctx, key); err != nil {
		return unread(err)
	}
	if saved, err := place.Read(ctx); err != nil || saved != key {
		return ErrUnread
	}
	return nil
}

// Read returns the key, or an error that is ErrNoKey or ErrUnread.
func Read(ctx context.Context, place Place) (string, error) {
	if place == nil {
		return "", ErrNoPlace
	}
	key, err := place.Read(ctx)
	if err != nil {
		return "", unread(err)
	}
	if !form.MatchString(key) { // someone else changed it
		return "", ErrUnread
	}
	return key, nil
}

// Delete removes the key from this computer. It still works at Anthropic.
func Delete(ctx context.Context, place Place) error {
	if place == nil {
		return ErrNoPlace
	}
	return unread(place.Delete(ctx))
}

// unread makes every error one of the two that a run knows. It drops the place's own text.
func unread(err error) error {
	if err == nil || errors.Is(err, ErrNoKey) {
		return err
	}
	return ErrUnread
}

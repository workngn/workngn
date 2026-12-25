// Package pretend is a place for an API key in memory, only for tests.
package pretend

import (
	"context"
	"sync"

	"workbench/internal/runner/apikey"
)

// Place forgets the key when the test ends. Its zero value holds none.
type Place struct {
	Broken    error // what every call answers, if it isn't nil
	Forgetful bool  // it says that a key is saved, and keeps the old one

	mu  sync.Mutex
	key string
}

func (p *Place) Where() string { return "It lies in this test's memory, and backups don't contain it." }

func (p *Place) Save(_ context.Context, key string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Broken == nil && !p.Forgetful {
		p.key = key
	}
	return p.Broken
}

func (p *Place) Read(context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Broken == nil && p.key == "" {
		return "", apikey.ErrNoKey
	}
	return p.key, p.Broken
}

func (p *Place) Has(context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Broken == nil && p.key != "", p.Broken
}

func (p *Place) Delete(ctx context.Context) error {
	if _, err := p.Read(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.key = ""
	return nil
}

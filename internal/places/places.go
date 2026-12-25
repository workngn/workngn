// Package places limits how many people wait for another server at once.
package places

import "sync"

// Places are free or taken. Everyone gets at most one.
type Places struct {
	Most, Each           int   // on the whole server, and in one workspace
	Alone, Crowded, Full error // for someone who already has a place, for a workspace without one left, and for a server

	mu    sync.Mutex
	taken map[string]string // the workspace, by the person's ID
}

// Take takes a place. Call done when the answer is there.
func (p *Places) Take(workspaceID, userID string) (done func(), err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, waits := p.taken[userID]; waits {
		return nil, p.Alone
	}
	here := 0
	for _, workspace := range p.taken {
		if workspace == workspaceID {
			here++
		}
	}
	if here >= p.Each {
		return nil, p.Crowded
	}
	if len(p.taken) >= p.Most {
		return nil, p.Full
	}
	if p.taken == nil {
		p.taken = map[string]string{}
	}
	p.taken[userID] = workspaceID
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.taken, userID)
	}, nil
}

package tool

import (
	"context"
	"errors"
	"testing"
	"time"
)

// simple is a tool that can do nothing special. It counts what reaches it.
type simple struct {
	can     Can
	started int
}

func (*simple) Name() Name                 { return Codex }
func (*simple) ProjectFiles() []string     { return nil }
func (s *simple) Can() Can                 { return s.can }
func (*simple) Look(context.Context) Found { return Found{} }
func (*simple) Remembers(string) bool      { return true }
func (s *simple) Start(Job) (Run, error)   { s.started++; return nil, nil }

// What a tool can't do, or what makes no sense, never reaches it.
func TestStart(t *testing.T) {
	t.Parallel()
	all := Can{OneCommand: true, OnlyReads: true}
	good := func(change func(*Job)) Job {
		job := Job{Run: "1", Task: "Do it", Time: time.Minute, Budget: 1}
		change(&job)
		return job
	}
	for name, test := range map[string]struct {
		can  Can
		job  Job
		want error // nil: any error
		good bool
	}{
		"a job":                   {Can{}, good(func(j *Job) { j.Commands = []string{"go test"} }), nil, true},
		"its own session":         {Can{}, good(func(j *Job) { j.GoesOn, j.SessionOf = true, Codex }), nil, true},
		"another tool's session":  {all, good(func(j *Job) { j.GoesOn, j.SessionOf = true, Claude }), ErrOtherSession, false},
		"nobody's session":        {all, good(func(j *Job) { j.GoesOn = true }), ErrOtherSession, false},
		"only reads":              {all, good(func(j *Job) { j.OnlyReads = true }), nil, true},
		"it can't only read":      {Can{OneCommand: true}, good(func(j *Job) { j.OnlyReads = true }), ErrCannot, false},
		"reads, and a command":    {all, good(func(j *Job) { j.OnlyReads, j.Commands = true, []string{"go test"} }), nil, false},
		"reads, and a website":    {all, good(func(j *Job) { j.OnlyReads, j.Websites = true, []string{"example.com"} }), nil, false},
		"one command":             {all, good(func(j *Job) { j.Once = "go test" }), nil, true},
		"it can't do one command": {Can{OnlyReads: true}, good(func(j *Job) { j.Once = "go test" }), ErrCannot, false},
		"one command and a list":  {all, good(func(j *Job) { j.Once, j.Commands = "go test", []string{"rm *"} }), nil, false},
		"no budget":               {all, good(func(j *Job) { j.Budget = 0 }), nil, false},
		"no time":                 {all, good(func(j *Job) { j.Time = 0 }), nil, false},
	} {
		s := &simple{can: test.can}
		_, err := Start(s, test.job)
		if (err == nil) != test.good || (s.started == 1) != test.good || test.want != nil && !errors.Is(err, test.want) {
			t.Errorf("%s: %v, started %d times", name, err, s.started)
		}
	}
}

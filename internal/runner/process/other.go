//go:build !darwin && !linux

package process

import "io"

// Running is a started program.
type Running struct {
	Stdin          io.WriteCloser
	Stdout, Stderr io.Reader
}

// Start always refuses on this system.
func Start(Command) (*Running, error) { return nil, ErrNotHere }

// Stop does nothing on this system.
func (*Running) Stop() {}

// Kill does nothing on this system.
func (*Running) Kill() {}

// Wait does nothing on this system.
func (*Running) Wait() End { return End{} }

// Helper does nothing on this system.
func Helper() int { return 1 }

// CleanUp has nothing to do on this system, because nothing ever starts.
func CleanUp(string) ([]Process, error) { return nil, nil }

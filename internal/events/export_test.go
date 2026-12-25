package events

import "time"

// LimitLastStep lets a test wait less for a last step that never ends.
func (l *Log) LimitLastStep(limit time.Duration) { l.lastStep = limit }

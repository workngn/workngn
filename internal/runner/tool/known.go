package tool

import "workbench/internal/known"

// Known finds values that we know, such as the person's API key.
type Known = known.Known

var (
	NewKnown = known.New
	CanHide  = known.CanHide
)

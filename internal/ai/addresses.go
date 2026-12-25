package ai

import "workbench/internal/addresses"

var (
	ErrInvalidAddress = addresses.ErrInvalid
	ErrUnsafeAddress  = addresses.ErrUnsafe
)

var cleanAddress = addresses.Clean

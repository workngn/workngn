//go:build !darwin && !linux

package main

import "workbench/internal/runner/process"

func main() { println(process.ErrNotHere.Error()) }

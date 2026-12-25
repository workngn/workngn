// Package buildinfo holds facts about the program that are set when it is built.
package buildinfo

// Version is "dev" unless a release build replaces it:
//
//	go build -ldflags "-X workbench/internal/buildinfo.Version=1.2.3" ./cmd/runner
var Version = "dev"

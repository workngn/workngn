// This program stands for any program of ours that isn't a Go test. Tests ask it if it may start a script.
package main

import (
	"fmt"
	"os"

	"workbench/internal/runner/tool"
)

func main() { fmt.Println(tool.OnlyPretend(os.Args[1])) }

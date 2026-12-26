package apikey_test

import (
	"os"
	"testing"

	"workbench/internal/runner/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.Run(m)) }

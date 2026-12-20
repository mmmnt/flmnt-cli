package main

import (
	"os"

	"github.com/mmmnt/flmnt-cli/v2/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(cmd.ExitCode(err))
	}
}

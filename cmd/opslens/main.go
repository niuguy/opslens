package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/niuguy/opslens/internal/cli"
)

var (
	version   = "dev"
	commit    = "unknown"
	buildDate = "unknown"
)

func main() {
	os.Exit(run())
}

func run() int {
	shutdownTracing, err := initBraintrustTracing()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	defer shutdownTracing()

	if err := cli.Execute(buildVersion()); err != nil {
		if !cli.ErrorWasPresented(err) {
			fmt.Fprintln(os.Stderr, "error:", err)
		}
		return 1
	}
	return 0
}

func buildVersion() string {
	value := strings.TrimSpace(version)
	if value == "" {
		value = "dev"
	}
	revision := strings.TrimSpace(commit)
	if revision == "" {
		revision = "unknown"
	}
	date := strings.TrimSpace(buildDate)
	if date == "" {
		date = "unknown"
	}
	return fmt.Sprintf("%s (commit=%s, built=%s)", value, revision, date)
}

package main

import (
	"context"
	"fmt"
	"os"

	pluginsdk "github.com/niuguy/opslens/sdk/plugin"
)

const pluginVersion = "0.1.0"

func main() {
	server := pluginsdk.NewServer(
		"opslens-aws-plugin",
		pluginVersion,
		awsTools(commandRunner{}),
	)
	server.SetInstructions(
		"Bounded, read-only AWS evidence collection through the local AWS CLI.",
	)
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

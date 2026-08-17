package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	pluginsdk "github.com/niuguy/opslens/sdk/plugin"
)

func main() {
	server := pluginsdk.NewServer("opslens-example-plugin", "0.1.0", []pluginsdk.Tool{
		{
			Name:        "inspect_example",
			Description: "Return bounded example evidence for plugin development and conformance checks.",
			InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "subject": {"type": "string", "maxLength": 100}
  },
  "required": ["subject"],
  "additionalProperties": false
}`),
			ReadOnly: true,
			Execute: func(_ context.Context, arguments json.RawMessage) (json.RawMessage, error) {
				var input struct {
					Subject string `json:"subject"`
				}
				if err := json.Unmarshal(arguments, &input); err != nil {
					return nil, err
				}
				if input.Subject == "" {
					return nil, fmt.Errorf("subject is required")
				}
				return json.Marshal(map[string]any{
					"summary":    "Example plugin inspected " + input.Subject,
					"source":     map[string]string{"provider": "example"},
					"capturedAt": time.Now().UTC().Format(time.RFC3339),
					"data":       map[string]string{"subject": input.Subject},
				})
			},
		},
	})
	server.SetInstructions("Example read-only OpsLens plugin.")
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

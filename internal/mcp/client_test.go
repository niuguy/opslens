package mcp

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestClientListsAndCallsTools(t *testing.T) {
	cfg := ClientConfig{
		Command: os.Args[0],
		Args:    []string{"-test.run=TestMCPClientHelperProcess", "--"},
		Env: append(os.Environ(),
			"GO_WANT_MCP_CLIENT_HELPER=1",
		),
		Timeout: 5 * time.Second,
	}
	tools, err := ListTools(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name != "inspect" ||
		!tools[0].Annotations.ReadOnlyHint || tools[0].Annotations.DestructiveHint {
		t.Fatalf("unexpected remote tools: %+v", tools)
	}
	result, err := CallTool(
		t.Context(),
		cfg,
		"inspect",
		json.RawMessage(`{"subject":"checkout"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || string(result.StructuredContent) != `{"status":"ok","subject":"checkout"}` {
		t.Fatalf("unexpected call result: %+v", result)
	}
}

func TestMCPClientHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_MCP_CLIENT_HELPER") != "1" {
		return
	}
	server := NewServer("helper", "1.0.0", []Tool{
		{
			Name:        "inspect",
			Description: "Inspect a test subject.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"subject":{"type":"string"}},"required":["subject"],"additionalProperties":false}`),
			ReadOnly:    true,
			Execute: func(_ context.Context, arguments json.RawMessage) (json.RawMessage, error) {
				var input struct {
					Subject string `json:"subject"`
				}
				if err := json.Unmarshal(arguments, &input); err != nil {
					return nil, err
				}
				return json.Marshal(map[string]string{
					"status":  "ok",
					"subject": input.Subject,
				})
			},
		},
	})
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout, os.Stderr); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

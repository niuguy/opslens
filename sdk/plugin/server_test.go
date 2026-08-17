package plugin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	pluginsdk "github.com/niuguy/opslens/sdk/plugin"
)

func TestExternalPackageCanServePlugin(t *testing.T) {
	server := pluginsdk.NewServer("sdk-test", "1.0.0", []pluginsdk.Tool{{
		Name:        "inspect",
		Description: "Inspect SDK test evidence.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		ReadOnly:    true,
		Execute: func(context.Context, json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{"provider":"sdk-test"}`), nil
		},
	}})
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"inspect","arguments":{}}}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(input), &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	if !strings.Contains(text, `"name":"inspect"`) ||
		!strings.Contains(text, `"readOnlyHint":true`) ||
		!strings.Contains(text, `"structuredContent":{"provider":"sdk-test"}`) {
		t.Fatalf("unexpected SDK server output:\n%s", text)
	}
}

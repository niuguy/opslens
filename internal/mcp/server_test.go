package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"
)

func newLinesReader(lines ...string) io.Reader {
	pr, pw := io.Pipe()
	go func() {
		for _, line := range lines {
			fmt.Fprintln(pw, line)
		}
		pw.Close()
	}()
	return pr
}

func TestServeInitializeAndToolsList(t *testing.T) {
	server := NewServer("test-server", "1.0.0", []Tool{
		{Name: "search", Description: "Find things", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`), ReadOnly: true},
	})

	var outBuf bytes.Buffer
	errBuf := &bytes.Buffer{}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	in := newLinesReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping","params":{}}`,
	)

	if err := server.Serve(ctx, in, &outBuf, errBuf); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(&outBuf)
	var responses []map[string]any
	for scanner.Scan() {
		var r map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &r); err != nil {
			t.Fatalf("invalid response: %v\n%s", err, scanner.Text())
		}
		responses = append(responses, r)
	}

	if len(responses) != 3 {
		t.Fatalf("expected 3 responses, got %d", len(responses))
	}

	initResp := responses[0]
	result := initResp["result"].(map[string]any)
	info := result["serverInfo"].(map[string]any)
	if info["name"] != "test-server" {
		t.Errorf("expected server name test-server, got %v", info["name"])
	}
	caps := result["capabilities"].(map[string]any)
	if caps["tools"] == nil {
		t.Error("expected tools capability")
	}
	if initResp["jsonrpc"] != "2.0" {
		t.Errorf("expected jsonrpc 2.0, got %v", initResp["jsonrpc"])
	}

	toolsResp := responses[1]
	toolsList := toolsResp["result"].(map[string]any)["tools"].([]any)
	if len(toolsList) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(toolsList))
	}
	tool := toolsList[0].(map[string]any)
	if tool["name"] != "search" {
		t.Errorf("expected tool name search, got %v", tool["name"])
	}
	annotations := tool["annotations"].(map[string]any)
	if annotations["readOnlyHint"] != true || annotations["destructiveHint"] != false {
		t.Errorf("unexpected tool annotations: %v", annotations)
	}

	pingResp := responses[2]
	pingResult := pingResp["result"].(map[string]any)
	if len(pingResult) != 0 {
		t.Errorf("expected empty ping result, got %v", pingResult)
	}
}

func TestServeNotificationIsIgnored(t *testing.T) {
	server := NewServer("test", "1.0", []Tool{})
	var outBuf bytes.Buffer
	errBuf := &bytes.Buffer{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	in := newLinesReader(
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"ping","params":{}}`,
	)
	if err := server.Serve(ctx, in, &outBuf, errBuf); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(&outBuf)
	count := 0
	for scanner.Scan() {
		count++
	}
	if count != 1 {
		t.Errorf("expected 1 response (ping only), got %d", count)
	}
}

func TestServeToolsCall(t *testing.T) {
	var mu sync.Mutex
	var lastArgs json.RawMessage
	server := NewServer("test", "1.0", []Tool{
		{
			Name: "read", Description: "Read data",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"key":{"type":"string"}}}`),
			Execute: func(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
				mu.Lock()
				lastArgs = args
				mu.Unlock()
				return json.RawMessage(`{"value":42}`), nil
			},
		},
	})

	var outBuf bytes.Buffer
	errBuf := &bytes.Buffer{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	in := newLinesReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read","arguments":{"key":"foo"}}}`,
	)
	if err := server.Serve(ctx, in, &outBuf, errBuf); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(&outBuf)
	scanner.Scan() // skip init
	scanner.Scan() // tools/call response
	var toolsResp map[string]any
	if err := json.Unmarshal(scanner.Bytes(), &toolsResp); err != nil {
		t.Fatalf("invalid tools/call response: %v", err)
	}
	content := toolsResp["result"].(map[string]any)["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("expected 1 content item, got %d", len(content))
	}
	c := content[0].(map[string]any)
	if c["type"] != "text" || c["text"] != `{"value":42}` {
		t.Errorf("unexpected content: %v", c)
	}
	if toolsResp["result"].(map[string]any)["isError"] != false {
		t.Error("expected isError false")
	}
	structured := toolsResp["result"].(map[string]any)["structuredContent"].(map[string]any)
	if structured["value"] != float64(42) {
		t.Errorf("unexpected structured content: %v", structured)
	}

	mu.Lock()
	args := string(lastArgs)
	mu.Unlock()
	if args != `{"key":"foo"}` {
		t.Errorf("unexpected arguments: %s", args)
	}
}

func TestServeToolsCallError(t *testing.T) {
	server := NewServer("test", "1.0", []Tool{
		{
			Name: "failer", Description: "Always fails", InputSchema: json.RawMessage(`{}`),
			Execute: func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
				return nil, fmt.Errorf("simulated failure")
			},
		},
	})
	var outBuf bytes.Buffer
	errBuf := &bytes.Buffer{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	in := newLinesReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"failer","arguments":{}}}`,
	)
	if err := server.Serve(ctx, in, &outBuf, errBuf); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(&outBuf)
	scanner.Scan()
	scanner.Scan()
	var resp map[string]any
	json.Unmarshal(scanner.Bytes(), &resp)

	isError := resp["result"].(map[string]any)["isError"].(bool)
	if !isError {
		t.Error("expected isError true for tool failure")
	}
}

func TestServeUnknownMethod(t *testing.T) {
	server := NewServer("test", "1.0", nil)
	var outBuf bytes.Buffer
	errBuf := &bytes.Buffer{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	in := newLinesReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/list","params":{}}`,
	)
	if err := server.Serve(ctx, in, &outBuf, errBuf); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(&outBuf)
	scanner.Scan()
	scanner.Scan()
	var resp map[string]any
	json.Unmarshal(scanner.Bytes(), &resp)

	rpcErr := resp["error"].(map[string]any)
	if rpcErr["code"].(float64) != -32601 {
		t.Errorf("expected error code -32601, got %v", rpcErr["code"])
	}
}

func TestServeToolsCallNotFound(t *testing.T) {
	server := NewServer("test", "1.0", []Tool{})
	var outBuf bytes.Buffer
	errBuf := &bytes.Buffer{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	in := newLinesReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"noexist","arguments":{}}}`,
	)
	if err := server.Serve(ctx, in, &outBuf, errBuf); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(&outBuf)
	scanner.Scan()
	scanner.Scan()
	var resp map[string]any
	json.Unmarshal(scanner.Bytes(), &resp)

	rpcErr := resp["error"].(map[string]any)
	if rpcErr["code"].(float64) != -32602 {
		t.Errorf("expected error code -32602, got %v", rpcErr["code"])
	}
}

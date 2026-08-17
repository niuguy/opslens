package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

const defaultClientMessageBytes = 1024 * 1024

type ClientConfig struct {
	Command         string
	Args            []string
	Dir             string
	Env             []string
	Timeout         time.Duration
	MaxMessageBytes int
}

type RemoteTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations struct {
		ReadOnlyHint    bool `json:"readOnlyHint"`
		DestructiveHint bool `json:"destructiveHint"`
	} `json:"annotations"`
}

type CallResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	IsError           bool            `json:"isError"`
}

func ListTools(ctx context.Context, cfg ClientConfig) ([]RemoteTool, error) {
	var result struct {
		Tools []RemoteTool `json:"tools"`
	}
	if err := request(ctx, cfg, "tools/list", json.RawMessage(`{}`), &result); err != nil {
		return nil, err
	}
	return result.Tools, nil
}

func CallTool(
	ctx context.Context,
	cfg ClientConfig,
	name string,
	arguments json.RawMessage,
) (CallResult, error) {
	if arguments == nil {
		arguments = json.RawMessage(`{}`)
	}
	params, err := json.Marshal(struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}{Name: name, Arguments: arguments})
	if err != nil {
		return CallResult{}, err
	}
	var result CallResult
	if err := request(ctx, cfg, "tools/call", params, &result); err != nil {
		return CallResult{}, err
	}
	return result, nil
}

func request(
	ctx context.Context,
	cfg ClientConfig,
	method string,
	params json.RawMessage,
	result any,
) error {
	if strings.TrimSpace(cfg.Command) == "" {
		return errors.New("MCP client command is required")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, cfg.Command, cfg.Args...)
	cmd.Dir = cfg.Dir
	cmd.Env = cfg.Env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr := &boundedBuffer{limit: 32 * 1024}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start MCP plugin: %w", err)
	}

	waited := false
	defer func() {
		_ = stdin.Close()
		if !waited && cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	encoder := json.NewEncoder(stdin)
	messageLimit := cfg.MaxMessageBytes
	if messageLimit <= 0 {
		messageLimit = defaultClientMessageBytes
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), messageLimit)

	if err := encoder.Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{},
			"clientInfo": map[string]string{
				"name":    "opslens",
				"version": "v1alpha1",
			},
		},
	}); err != nil {
		return fmt.Errorf("write MCP initialize request: %w", err)
	}
	if _, err := readResponse(scanner, 1); err != nil {
		return pluginProcessError("initialize MCP plugin", err, stderr)
	}
	if err := encoder.Encode(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	}); err != nil {
		return fmt.Errorf("write MCP initialized notification: %w", err)
	}
	if err := encoder.Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  method,
		"params":  params,
	}); err != nil {
		return fmt.Errorf("write MCP %s request: %w", method, err)
	}
	response, err := readResponse(scanner, 2)
	if err != nil {
		return pluginProcessError("call MCP "+method, err, stderr)
	}
	if err := json.Unmarshal(response, result); err != nil {
		return fmt.Errorf("decode MCP %s result: %w", method, err)
	}

	if err := stdin.Close(); err != nil {
		return err
	}
	waitErr := make(chan error, 1)
	go func() { waitErr <- cmd.Wait() }()
	select {
	case err := <-waitErr:
		waited = true
		if err != nil {
			return pluginProcessError("wait for MCP plugin", err, stderr)
		}
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-waitErr
		waited = true
		return pluginProcessError("wait for MCP plugin", ctx.Err(), stderr)
	}
	return nil
}

func readResponse(scanner *bufio.Scanner, id int) (json.RawMessage, error) {
	for scanner.Scan() {
		var response struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Result  json.RawMessage `json:"result"`
			Error   *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &response); err != nil {
			return nil, fmt.Errorf("decode JSON-RPC response: %w", err)
		}
		if response.JSONRPC != "2.0" || string(response.ID) != fmt.Sprintf("%d", id) {
			continue
		}
		if response.Error != nil {
			return nil, fmt.Errorf(
				"JSON-RPC error %d: %s",
				response.Error.Code,
				response.Error.Message,
			)
		}
		if len(response.Result) == 0 {
			return nil, errors.New("JSON-RPC response has no result")
		}
		return response.Result, nil
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, io.ErrUnexpectedEOF
}

func pluginProcessError(action string, err error, stderr *boundedBuffer) error {
	detail := strings.TrimSpace(stderr.String())
	if detail == "" {
		return fmt.Errorf("%s: %w", action, err)
	}
	return fmt.Errorf("%s: %s: %w", action, detail, err)
}

type boundedBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	written := len(p)
	remaining := b.limit - b.buffer.Len()
	if remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = b.buffer.Write(p)
	}
	return written, nil
}

func (b *boundedBuffer) String() string { return b.buffer.String() }

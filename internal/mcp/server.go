package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
)

const maxMessageBytes = 4 * 1024 * 1024

type Tool struct {
	Name        string
	Description string
	InputSchema json.RawMessage
	ReadOnly    bool
	Execute     func(ctx context.Context, arguments json.RawMessage) (json.RawMessage, error)
}

type Server struct {
	name         string
	version      string
	instructions string
	tools        []Tool
}

func NewServer(name, version string, tools []Tool) *Server {
	return &Server{name: name, version: version, tools: tools}
}

func (s *Server) SetInstructions(instructions string) {
	s.instructions = instructions
}

func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer, errLog io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, maxMessageBytes), maxMessageBytes)

	enc := json.NewEncoder(out)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := scanner.Bytes()
		trimmed := bytes.TrimLeft(line, " \t\r\n")
		if len(trimmed) == 0 {
			continue
		}
		var msg struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(trimmed, &msg); err != nil {
			fmt.Fprintf(errLog, "invalid JSON-RPC message: %v\n", err)
			continue
		}
		if msg.JSONRPC != "2.0" {
			fmt.Fprintf(errLog, "unsupported jsonrpc version: %s\n", msg.JSONRPC)
			continue
		}

		isNotification := len(msg.ID) == 0 || bytes.Equal(msg.ID, []byte("null"))
		if isNotification {
			continue
		}

		result, rpcErr := s.dispatch(msg.Method, msg.Params)

		type jsonrpcError struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		resp := struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Result  json.RawMessage `json:"result,omitempty"`
			Error   *jsonrpcError   `json:"error,omitempty"`
		}{JSONRPC: "2.0", ID: msg.ID}

		if rpcErr != nil {
			resp.Error = &jsonrpcError{Code: rpcErr.Code, Message: rpcErr.Message}
		} else {
			resp.Result = result
		}

		if err := enc.Encode(resp); err != nil {
			fmt.Fprintf(errLog, "write response: %v\n", err)
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return nil
}

type rpcError struct {
	Code    int
	Message string
}

func (s *Server) dispatch(method string, params json.RawMessage) (json.RawMessage, *rpcError) {
	switch method {
	case "initialize":
		return s.handleInitialize(params)
	case "ping":
		return json.RawMessage(`{}`), nil
	case "tools/list":
		return s.handleToolsList()
	case "tools/call":
		return s.handleToolsCall(params)
	default:
		return nil, &rpcError{Code: -32601, Message: "Method not found: " + method}
	}
}

var supportedProtocols = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

func (s *Server) handleInitialize(params json.RawMessage) (json.RawMessage, *rpcError) {
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	json.Unmarshal(params, &init)

	protocolVersion := init.ProtocolVersion
	if !supportedProtocols[protocolVersion] {
		protocolVersion = "2024-11-05"
	}

	result := map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities": map[string]any{
			"tools": map[string]bool{"listChanged": false},
		},
		"serverInfo": map[string]string{
			"name":    s.name,
			"version": s.version,
		},
	}
	if s.instructions != "" {
		result["instructions"] = s.instructions
	}
	raw, err := json.Marshal(result)
	return json.RawMessage(raw), rpcErr(err, -32603)
}

func (s *Server) handleToolsList() (json.RawMessage, *rpcError) {
	tools := make([]map[string]any, len(s.tools))
	for i, t := range s.tools {
		rawSchema := json.RawMessage(t.InputSchema)
		if rawSchema == nil {
			rawSchema = json.RawMessage(`{}`)
		}
		tools[i] = map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"inputSchema": rawSchema,
			"annotations": map[string]bool{
				"readOnlyHint":    t.ReadOnly,
				"destructiveHint": !t.ReadOnly,
			},
		}
	}
	raw, err := json.Marshal(map[string]any{"tools": tools})
	return json.RawMessage(raw), rpcErr(err, -32603)
}

func (s *Server) handleToolsCall(params json.RawMessage) (json.RawMessage, *rpcError) {
	var call struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &call); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid tools/call params: " + err.Error()}
	}
	if call.Arguments == nil {
		call.Arguments = json.RawMessage(`{}`)
	}
	var tool Tool
	for _, t := range s.tools {
		if t.Name == call.Name {
			tool = t
			break
		}
	}
	if tool.Name == "" {
		return nil, &rpcError{Code: -32602, Message: "tool not found: " + call.Name}
	}

	output, toolErr := tool.Execute(context.Background(), call.Arguments)
	isError := toolErr != nil
	text := string(output)
	if isError {
		text = toolErr.Error()
	}
	content := []map[string]any{{"type": "text", "text": text}}
	raw, err := json.Marshal(map[string]any{
		"content":           content,
		"structuredContent": output,
		"isError":           isError,
	})
	return json.RawMessage(raw), rpcErr(err, -32603)
}

func rpcErr(err error, code int) *rpcError {
	if err == nil {
		return nil
	}
	return &rpcError{Code: code, Message: err.Error()}
}

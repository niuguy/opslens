// Package plugin provides a small Go SDK for implementing OpsLens-compatible
// MCP stdio plugins. Plugins written in other languages can implement the same
// MCP contract directly.
package plugin

import (
	"context"
	"encoding/json"
	"io"

	"github.com/niuguy/opslens/internal/mcp"
)

// Tool is a read-only operation exposed by a plugin. InputSchema must be a
// strict JSON object schema with additionalProperties set to false.
type Tool struct {
	Name        string
	Description string
	InputSchema json.RawMessage
	ReadOnly    bool
	Execute     func(context.Context, json.RawMessage) (json.RawMessage, error)
}

// Server serves a plugin over MCP using newline-delimited JSON-RPC on stdio.
type Server struct {
	inner *mcp.Server
}

// NewServer constructs an MCP stdio plugin server.
func NewServer(name, version string, tools []Tool) *Server {
	internalTools := make([]mcp.Tool, len(tools))
	for index, tool := range tools {
		internalTools[index] = mcp.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: append(json.RawMessage(nil), tool.InputSchema...),
			ReadOnly:    tool.ReadOnly,
			Execute:     tool.Execute,
		}
	}
	return &Server{inner: mcp.NewServer(name, version, internalTools)}
}

// SetInstructions describes the plugin to MCP clients.
func (s *Server) SetInstructions(instructions string) {
	s.inner.SetInstructions(instructions)
}

// Serve handles MCP requests until input closes or the context is cancelled.
func (s *Server) Serve(
	ctx context.Context,
	in io.Reader,
	out io.Writer,
	errLog io.Writer,
) error {
	return s.inner.Serve(ctx, in, out, errLog)
}

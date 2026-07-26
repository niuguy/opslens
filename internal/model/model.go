package model

import (
	"context"
	"encoding/json"
)

// Embedder and Generator are the provider-neutral contracts used by the current
// ingestion and evidence-grounded answer paths.
type Embedder interface {
	Embed(context.Context, []string) ([][]float32, error)
}

type Generator interface {
	Generate(context.Context, string, string) (string, error)
}

type Catalog interface {
	Models(context.Context) ([]string, error)
}

// AgentModel is the provider-neutral boundary for multi-turn investigation.
// Provider adapters translate these values to APIs such as OpenAI Responses or
// Anthropic Messages without exposing their wire formats to the agent runner.
type AgentModel interface {
	Descriptor() ModelDescriptor
	Turn(context.Context, AgentRequest) (AgentResponse, error)
}

type ModelDescriptor struct {
	Provider     string            `json:"provider"`
	Model        string            `json:"model"`
	Capabilities ModelCapabilities `json:"capabilities"`
}

type ModelCapabilities struct {
	ToolCalling      bool `json:"toolCalling"`
	ParallelTools    bool `json:"parallelTools"`
	StrictToolSchema bool `json:"strictToolSchema"`
	Streaming        bool `json:"streaming"`
}

type AgentRequest struct {
	Instructions string           `json:"instructions"`
	Messages     []Message        `json:"messages"`
	Tools        []ToolDefinition `json:"tools,omitempty"`
	ToolChoice   ToolChoice       `json:"toolChoice,omitempty"`
	MaxTokens    int              `json:"maxTokens,omitempty"`
	// Continuation is opaque, optional provider state. Durable investigation
	// history remains in Messages so sessions are portable across providers.
	Continuation json.RawMessage `json:"continuation,omitempty"`
}

type AgentResponse struct {
	Message      Message         `json:"message"`
	StopReason   StopReason      `json:"stopReason"`
	Usage        TokenUsage      `json:"usage"`
	Continuation json.RawMessage `json:"continuation,omitempty"`
}

type Message struct {
	Role    MessageRole    `json:"role"`
	Content []ContentBlock `json:"content"`
}

type MessageRole string

const (
	RoleUser      MessageRole = "user"
	RoleAssistant MessageRole = "assistant"
	RoleTool      MessageRole = "tool"
)

type ContentBlock struct {
	Type       ContentType `json:"type"`
	Text       string      `json:"text,omitempty"`
	ToolCall   *ToolCall   `json:"toolCall,omitempty"`
	ToolResult *ToolResult `json:"toolResult,omitempty"`
}

type ContentType string

const (
	ContentText       ContentType = "text"
	ContentToolCall   ContentType = "tool_call"
	ContentToolResult ContentType = "tool_result"
)

type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type ToolResult struct {
	ToolCallID string          `json:"toolCallId"`
	Output     json.RawMessage `json:"output,omitempty"`
	Error      string          `json:"error,omitempty"`
}

type ToolChoice string

const (
	ToolChoiceAuto ToolChoice = "auto"
	ToolChoiceNone ToolChoice = "none"
)

type StopReason string

const (
	StopComplete StopReason = "complete"
	StopToolCall StopReason = "tool_call"
	StopLength   StopReason = "length"
	StopRefusal  StopReason = "refusal"
)

type TokenUsage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

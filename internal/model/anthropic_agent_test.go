package model

import (
	"encoding/json"
	"testing"
)

func TestToAnthropicMessages_UserText(t *testing.T) {
	messages := []Message{
		{Role: RoleUser, Content: []ContentBlock{{Type: ContentText, Text: "hello"}}},
	}
	result, err := toAnthropicMessages(messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result))
	}
	if result[0].Role != "user" {
		t.Errorf("expected role 'user', got %q", result[0].Role)
	}
	if len(result[0].Content) != 1 || result[0].Content[0].Type != "text" || result[0].Content[0].Text != "hello" {
		t.Errorf("unexpected content: %+v", result[0].Content)
	}
}

func TestToAnthropicMessages_AssistantToolCall(t *testing.T) {
	args := json.RawMessage(`{"query":"up"}`)
	messages := []Message{
		{Role: RoleAssistant, Content: []ContentBlock{{
			Type:     ContentToolCall,
			ToolCall: &ToolCall{ID: "toolu_1", Name: "search", Arguments: args},
		}}},
	}
	result, err := toAnthropicMessages(messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result))
	}
	if result[0].Role != "assistant" {
		t.Errorf("expected role 'assistant', got %q", result[0].Role)
	}
	if len(result[0].Content) != 1 || result[0].Content[0].Type != "tool_use" {
		t.Errorf("unexpected content type: %+v", result[0].Content)
	}
	if result[0].Content[0].ID != "toolu_1" || result[0].Content[0].Name != "search" {
		t.Errorf("unexpected tool call: %+v", result[0].Content[0])
	}
}

func TestToAnthropicMessages_ToolResult(t *testing.T) {
	output := json.RawMessage(`"42"`)
	messages := []Message{
		{Role: RoleTool, Content: []ContentBlock{{
			Type:       ContentToolResult,
			ToolResult: &ToolResult{ToolCallID: "toolu_1", Output: output},
		}}},
	}
	result, err := toAnthropicMessages(messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result))
	}
	if result[0].Role != "user" {
		t.Errorf("expected role 'user' for tool result, got %q", result[0].Role)
	}
	if len(result[0].Content) != 1 || result[0].Content[0].Type != "tool_result" {
		t.Errorf("unexpected content type: %+v", result[0].Content)
	}
	if result[0].Content[0].ToolUseID != "toolu_1" || result[0].Content[0].Content != `"42"` {
		t.Errorf("unexpected tool result: %+v", result[0].Content[0])
	}
}

func TestToAnthropicMessages_ToolResultError(t *testing.T) {
	messages := []Message{
		{Role: RoleTool, Content: []ContentBlock{{
			Type:       ContentToolResult,
			ToolResult: &ToolResult{ToolCallID: "toolu_1", Error: "something went wrong"},
		}}},
	}
	result, err := toAnthropicMessages(messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result))
	}
	expected := `{"error":"something went wrong"}`
	if result[0].Content[0].Content != expected {
		t.Errorf("expected %q, got %q", expected, result[0].Content[0].Content)
	}
}

func TestToAnthropicMessages_SkipsEmptyText(t *testing.T) {
	messages := []Message{
		{Role: RoleUser, Content: []ContentBlock{{Type: ContentText, Text: "  "}}},
	}
	result, err := toAnthropicMessages(messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 0 {
		t.Errorf("expected 0 messages for whitespace-only text, got %d", len(result))
	}
}

func TestToAnthropicMessages_MultiTurn(t *testing.T) {
	args := json.RawMessage(`{"q":"error rate"}`)
	output := json.RawMessage(`{"count":5}`)
	messages := []Message{
		{Role: RoleUser, Content: []ContentBlock{{Type: ContentText, Text: "check errors"}}},
		{Role: RoleAssistant, Content: []ContentBlock{{
			Type: ContentText,
			Text: "Let me search.",
		}, {
			Type:     ContentToolCall,
			ToolCall: &ToolCall{ID: "call_1", Name: "search_runbooks", Arguments: args},
		}}},
		{Role: RoleTool, Content: []ContentBlock{{
			Type:       ContentToolResult,
			ToolResult: &ToolResult{ToolCallID: "call_1", Output: output},
		}}},
	}
	result, err := toAnthropicMessages(messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(result))
	}
	if result[0].Role != "user" {
		t.Errorf("msg 0: expected user, got %s", result[0].Role)
	}
	if result[1].Role != "assistant" {
		t.Errorf("msg 1: expected assistant, got %s", result[1].Role)
	}
	if len(result[1].Content) != 2 {
		t.Errorf("msg 1: expected 2 content blocks (text + tool_use), got %d", len(result[1].Content))
	}
	if result[2].Role != "user" {
		t.Errorf("msg 2: expected user (tool result), got %s", result[2].Role)
	}
}

func TestParseAnthropicResponse_TextOnly(t *testing.T) {
	response := anthropicResponse{
		ID:         "msg_1",
		StopReason: "end_turn",
		Content: []anthropicContentBlock{
			{Type: "text", Text: "The error rate is elevated."},
		},
		Usage: struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		}{InputTokens: 10, OutputTokens: 5},
	}
	result, err := parseAnthropicResponse(response)
	if err != nil {
		t.Fatal(err)
	}
	if result.StopReason != StopComplete {
		t.Errorf("expected StopComplete, got %s", result.StopReason)
	}
	if len(result.Message.Content) != 1 {
		t.Fatalf("expected 1 content block, got %d", len(result.Message.Content))
	}
	if result.Message.Content[0].Type != ContentText || result.Message.Content[0].Text != "The error rate is elevated." {
		t.Errorf("unexpected content: %+v", result.Message.Content[0])
	}
}

func TestParseAnthropicResponse_ToolUse(t *testing.T) {
	input := json.RawMessage(`{"query":"error rate"}`)
	response := anthropicResponse{
		ID:         "msg_2",
		StopReason: "tool_use",
		Content: []anthropicContentBlock{
			{Type: "tool_use", ID: "toolu_1", Name: "search_runbooks", Input: input},
		},
		Usage: struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		}{InputTokens: 20, OutputTokens: 8},
	}
	result, err := parseAnthropicResponse(response)
	if err != nil {
		t.Fatal(err)
	}
	if result.StopReason != StopToolCall {
		t.Errorf("expected StopToolCall, got %s", result.StopReason)
	}
	if len(result.Message.Content) != 1 {
		t.Fatalf("expected 1 content block, got %d", len(result.Message.Content))
	}
	block := result.Message.Content[0]
	if block.Type != ContentToolCall {
		t.Errorf("expected ContentToolCall, got %s", block.Type)
	}
	if block.ToolCall.ID != "toolu_1" || block.ToolCall.Name != "search_runbooks" {
		t.Errorf("unexpected tool call: %+v", block.ToolCall)
	}
}

func TestParseAnthropicResponse_MaxTokens(t *testing.T) {
	response := anthropicResponse{
		ID:         "msg_3",
		StopReason: "max_tokens",
		Content: []anthropicContentBlock{
			{Type: "text", Text: "truncated..."},
		},
	}
	result, err := parseAnthropicResponse(response)
	if err != nil {
		t.Fatal(err)
	}
	if result.StopReason != StopLength {
		t.Errorf("expected StopLength, got %s", result.StopReason)
	}
}

func TestParseAnthropicResponse_Error(t *testing.T) {
	response := anthropicResponse{
		Error: &struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		}{Type: "rate_limit_error", Message: "Too many requests"},
	}
	_, err := parseAnthropicResponse(response)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestParseAnthropicResponse_Empty(t *testing.T) {
	response := anthropicResponse{
		ID:         "msg_4",
		StopReason: "end_turn",
		Content:    []anthropicContentBlock{},
	}
	_, err := parseAnthropicResponse(response)
	if err == nil {
		t.Fatal("expected error for empty content, got nil")
	}
}

func TestDescriptor_Anthropic(t *testing.T) {
	agent := NewAnthropicAgent("https://api.anthropic.com/v1", "key", "claude-sonnet-4-20250514")
	desc := agent.Descriptor()
	if desc.Provider != "anthropic" {
		t.Errorf("expected provider 'anthropic', got %q", desc.Provider)
	}
	if desc.Model != "claude-sonnet-4-20250514" {
		t.Errorf("expected model 'claude-sonnet-4-20250514', got %q", desc.Model)
	}
	if !desc.Capabilities.ToolCalling {
		t.Error("expected ToolCalling to be true")
	}
	if !desc.Capabilities.ParallelTools {
		t.Error("expected ParallelTools to be true")
	}
}

func TestNewAgent_Factory(t *testing.T) {
	agent, err := NewAgent("openai", "https://api.openai.com/v1", "key", "gpt-5")
	if err != nil {
		t.Fatal(err)
	}
	if agent.Descriptor().Provider != "openai" {
		t.Errorf("expected openai, got %s", agent.Descriptor().Provider)
	}

	agent, err = NewAgent("anthropic", "https://api.anthropic.com/v1", "key", "claude-sonnet-4-20250514")
	if err != nil {
		t.Fatal(err)
	}
	if agent.Descriptor().Provider != "anthropic" {
		t.Errorf("expected anthropic, got %s", agent.Descriptor().Provider)
	}

	_, err = NewAgent("google", "https://example.com", "key", "gemini")
	if err == nil {
		t.Fatal("expected error for unsupported provider, got nil")
	}
}

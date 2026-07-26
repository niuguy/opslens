package model

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAIAgentToolCallingContinuation(t *testing.T) {
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		requestCount++
		if request.Method != http.MethodPost ||
			request.URL.Path != "/v1/responses" ||
			request.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request: %s %s auth=%q",
				request.Method,
				request.URL.Path,
				request.Header.Get("Authorization"),
			)
		}
		var body struct {
			Model             string           `json:"model"`
			Store             bool             `json:"store"`
			Include           []string         `json:"include"`
			ParallelToolCalls bool             `json:"parallel_tool_calls"`
			Input             []map[string]any `json:"input"`
			Tools             []map[string]any `json:"tools"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Model != "test-agent" ||
			body.Store ||
			body.ParallelToolCalls ||
			len(body.Include) != 1 ||
			body.Include[0] != "reasoning.encrypted_content" ||
			len(body.Tools) != 2 ||
			body.Tools[0]["strict"] != true {
			t.Errorf("unexpected request body: %+v", body)
		}
		writer.Header().Set("Content-Type", "application/json")
		if requestCount == 1 {
			if len(body.Input) != 1 ||
				body.Input[0]["role"] != "user" ||
				body.Input[0]["content"] != "payment failed" {
				t.Errorf("unexpected first input: %+v", body.Input)
			}
			fmt.Fprint(writer, `{
  "id": "resp-1",
  "status": "completed",
  "output": [
    {
      "id": "reasoning-1",
      "type": "reasoning",
      "encrypted_content": "encrypted-reasoning"
    },
    {
      "id": "function-1",
      "type": "function_call",
      "call_id": "call-catalog",
      "name": "search_catalog",
      "arguments": "{\"query\":\"payment failed\"}"
    },
    {
      "id": "function-2",
      "type": "function_call",
      "call_id": "call-history",
      "name": "search_history",
      "arguments": "{\"query\":\"payment failed\"}"
    }
  ],
  "usage": {"input_tokens": 40, "output_tokens": 15}
}`)
			return
		}
		if len(body.Input) != 6 ||
			body.Input[0]["role"] != "user" ||
			body.Input[1]["type"] != "reasoning" ||
			body.Input[2]["call_id"] != "call-catalog" ||
			body.Input[3]["call_id"] != "call-history" ||
			body.Input[4]["type"] != "function_call_output" ||
			body.Input[5]["type"] != "function_call_output" {
			t.Errorf("unexpected continuation input: %+v", body.Input)
		}
		fmt.Fprint(writer, `{
  "id": "resp-2",
  "status": "completed",
  "output": [{
    "id": "message-1",
    "type": "message",
    "role": "assistant",
    "content": [{
      "type": "output_text",
      "text": "The payment dependency is unreachable [catalog-1]."
    }]
  }],
  "usage": {"input_tokens": 70, "output_tokens": 20}
}`)
	}))
	defer server.Close()

	agent := NewOpenAIAgent(server.URL+"/v1", "test-key", "test-agent")
	tool := ToolDefinition{
		Name:        "search_catalog",
		Description: "Search the operational catalog.",
		InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {"query": {"type": "string"}},
  "required": ["query"],
  "additionalProperties": false
}`),
	}
	historyTool := tool
	historyTool.Name = "search_history"
	historyTool.Description = "Search previous operational incidents."
	first, err := agent.Turn(context.Background(), AgentRequest{
		Instructions: "Investigate using read-only tools.",
		Messages: []Message{{
			Role: RoleUser,
			Content: []ContentBlock{{
				Type: ContentText,
				Text: "payment failed",
			}},
		}},
		Tools: []ToolDefinition{tool, historyTool},
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.StopReason != StopToolCall ||
		len(first.Message.Content) != 2 ||
		first.Message.Content[0].ToolCall.Name != "search_catalog" ||
		first.Usage.InputTokens != 40 ||
		len(first.Continuation) == 0 {
		t.Fatalf("unexpected first turn: %+v", first)
	}

	second, err := agent.Turn(context.Background(), AgentRequest{
		Instructions: "Investigate using read-only tools.",
		Messages: []Message{
			{
				Role: RoleUser,
				Content: []ContentBlock{{
					Type: ContentText,
					Text: "payment failed",
				}},
			},
			first.Message,
			{
				Role: RoleTool,
				Content: []ContentBlock{
					{
						Type: ContentToolResult,
						ToolResult: &ToolResult{
							ToolCallID: "call-catalog",
							Output:     json.RawMessage(`{"matches":["catalog-1"]}`),
						},
					},
					{
						Type: ContentToolResult,
						ToolResult: &ToolResult{
							ToolCallID: "call-history",
							Output:     json.RawMessage(`{"matches":[]}`),
						},
					},
				},
			},
		},
		Tools:        []ToolDefinition{tool, historyTool},
		Continuation: first.Continuation,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.StopReason != StopComplete ||
		len(second.Message.Content) != 1 ||
		second.Message.Content[0].Text != "The payment dependency is unreachable [catalog-1]." ||
		second.Usage.OutputTokens != 20 ||
		len(second.Continuation) != 0 ||
		requestCount != 2 {
		t.Fatalf("unexpected second turn: %+v requests=%d", second, requestCount)
	}
}

func TestOpenAIAgentDescriptor(t *testing.T) {
	descriptor := NewOpenAIAgent("https://example.test/v1", "key", "agent-model").Descriptor()
	if descriptor.Provider != "openai" ||
		descriptor.Model != "agent-model" ||
		!descriptor.Capabilities.ToolCalling ||
		!descriptor.Capabilities.StrictToolSchema {
		t.Fatalf("unexpected descriptor: %+v", descriptor)
	}
}

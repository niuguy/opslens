package testutil

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
)

const (
	TestAnthropicAPIKey = "test-anthropic-key"
)

type AnthropicServer struct {
	server *httptest.Server

	mu               sync.Mutex
	messageRequests  int
	lastSystemPrompt string
	lastMessages     json.RawMessage
}

type AnthropicRequestCounts struct {
	Messages int
}

func NewAnthropicServer() *AnthropicServer {
	fake := &AnthropicServer{}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.serveHTTP))
	return fake
}

func (f *AnthropicServer) URL() string {
	return f.server.URL + "/v1"
}

func (f *AnthropicServer) Close() {
	f.server.Close()
}

func (f *AnthropicServer) Counts() AnthropicRequestCounts {
	f.mu.Lock()
	defer f.mu.Unlock()
	return AnthropicRequestCounts{Messages: f.messageRequests}
}

func (f *AnthropicServer) LastSystemPrompt() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastSystemPrompt
}

func (f *AnthropicServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("x-api-key") != TestAnthropicAPIKey {
		http.Error(w, "invalid authorization", http.StatusUnauthorized)
		return
	}
	if r.Header.Get("anthropic-version") != "2023-06-01" {
		http.Error(w, "invalid anthropic-version", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/v1/messages":
		f.serveMessages(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *AnthropicServer) serveMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "messages requires POST", http.StatusMethodNotAllowed)
		return
	}
	var request struct {
		Model    string            `json:"model"`
		System   string            `json:"system"`
		Messages json.RawMessage   `json:"messages"`
		Tools    []json.RawMessage `json:"tools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "invalid messages JSON", http.StatusBadRequest)
		return
	}
	if request.Model == "" || len(request.Messages) == 0 {
		http.Error(w, "invalid messages request", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.messageRequests++
	f.lastSystemPrompt = request.System
	f.lastMessages = request.Messages
	f.mu.Unlock()

	if len(request.Tools) > 0 {
		f.serveAgentResponse(w, request.Messages)
		return
	}
	f.writeAgentText(w, TestAnswer)
}

func (f *AnthropicServer) serveAgentResponse(w http.ResponseWriter, messages json.RawMessage) {
	var msgs []struct {
		Role    string `json:"role"`
		Content []struct {
			Type      string `json:"type"`
			Text      string `json:"text"`
			ToolUseID string `json:"tool_use_id,omitempty"`
		} `json:"content"`
	}
	if err := json.Unmarshal(messages, &msgs); err != nil || len(msgs) == 0 {
		http.Error(w, "invalid agent messages", http.StatusBadRequest)
		return
	}
	hasToolOutput := false
	for _, msg := range msgs {
		for _, content := range msg.Content {
			if content.Type == "tool_result" {
				hasToolOutput = true
			}
		}
	}
	if hasToolOutput {
		f.writeAgentText(w, TestAgentAnswer)
	} else {
		f.writeAgentToolCall(w, "toolu_test_001", "search_runbooks",
			`{"query":"payment connection refused"}`)
	}
}

func (f *AnthropicServer) writeAgentText(w http.ResponseWriter, answer string) {
	writeJSON(w, map[string]any{
		"id":          "msg_test_text",
		"model":       "claude-sonnet-4-20250514",
		"stop_reason": "end_turn",
		"content": []map[string]any{
			{"type": "text", "text": answer},
		},
		"usage": map[string]int{
			"input_tokens":  30,
			"output_tokens": 15,
		},
	})
}

func (f *AnthropicServer) writeAgentToolCall(
	w http.ResponseWriter,
	id string,
	name string,
	input string,
) {
	writeJSON(w, map[string]any{
		"id":          "msg_test_tool",
		"model":       "claude-sonnet-4-20250514",
		"stop_reason": "tool_use",
		"content": []map[string]any{
			{
				"type":  "tool_use",
				"id":    id,
				"name":  name,
				"input": json.RawMessage(input),
			},
		},
		"usage": map[string]int{
			"input_tokens":  20,
			"output_tokens": 5,
		},
	})
}

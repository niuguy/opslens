package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
)

const anthropicAPIVersion = "2023-06-01"

type AnthropicAgent struct {
	baseURL string
	apiKey  string
	model   string
	client  *http.Client
}

var _ AgentModel = (*AnthropicAgent)(nil)

func NewAnthropicAgent(baseURL, apiKey, model string) *AnthropicAgent {
	return &AnthropicAgent{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		model:   model,
		client:  &http.Client{Timeout: 2 * time.Minute},
	}
}

func (a *AnthropicAgent) Descriptor() ModelDescriptor {
	return ModelDescriptor{
		Provider: "anthropic",
		Model:    a.model,
		Capabilities: ModelCapabilities{
			ToolCalling:      true,
			ParallelTools:    true,
			StrictToolSchema: false,
		},
	}
}

type anthropicContentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
}

type anthropicMessage struct {
	Role    string                  `json:"role"`
	Content []anthropicContentBlock `json:"content"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicToolChoice struct {
	Type string `json:"type"`
	Name string `json:"name,omitempty"`
}

type anthropicRequest struct {
	Model      string               `json:"model"`
	System     string               `json:"system,omitempty"`
	Messages   []anthropicMessage   `json:"messages"`
	Tools      []anthropicTool      `json:"tools,omitempty"`
	ToolChoice *anthropicToolChoice `json:"tool_choice,omitempty"`
	MaxTokens  int                  `json:"max_tokens"`
}

type anthropicResponse struct {
	ID         string                  `json:"id"`
	Model      string                  `json:"model"`
	StopReason string                  `json:"stop_reason"`
	Content    []anthropicContentBlock `json:"content"`
	Usage      struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (a *AnthropicAgent) Turn(
	ctx context.Context,
	request AgentRequest,
) (result AgentResponse, err error) {
	ctx, span := startModelSpan(
		ctx,
		"anthropic.messages",
		attribute.String("llm.provider", "anthropic"),
		attribute.String("llm.request.model", a.model),
		attribute.Int("llm.request.tool_count", len(request.Tools)),
		attribute.Int("llm.request.max_output_tokens", request.MaxTokens),
	)
	defer func() {
		if result.Usage != (TokenUsage{}) {
			setTokenUsage(span, result.Usage)
		}
		finishModelSpan(span, err)
	}()

	if strings.TrimSpace(a.model) == "" {
		return AgentResponse{}, fmt.Errorf("Anthropic agent model is required")
	}

	messages, err := toAnthropicMessages(request.Messages)
	if err != nil {
		return AgentResponse{}, err
	}

	var tools []anthropicTool
	for _, tool := range request.Tools {
		if strings.TrimSpace(tool.Name) == "" ||
			strings.TrimSpace(tool.Description) == "" ||
			len(tool.InputSchema) == 0 ||
			!json.Valid(tool.InputSchema) {
			return AgentResponse{}, fmt.Errorf("tool name, description, and valid input schema are required")
		}
		tools = append(tools, anthropicTool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
		})
	}

	maxTokens := request.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 2000
	}

	body := anthropicRequest{
		Model:     a.model,
		System:    request.Instructions,
		Messages:  messages,
		Tools:     tools,
		MaxTokens: maxTokens,
	}

	if request.ToolChoice == ToolChoiceNone {
		body.Tools = nil
		body.ToolChoice = nil
	} else if len(tools) > 0 {
		body.ToolChoice = &anthropicToolChoice{Type: "auto"}
	}

	var response anthropicResponse
	if err := a.do(ctx, "/messages", body, &response); err != nil {
		return AgentResponse{}, fmt.Errorf("Anthropic agent turn with %q: %w", a.model, err)
	}

	return parseAnthropicResponse(response)
}

func toAnthropicMessages(messages []Message) ([]anthropicMessage, error) {
	var result []anthropicMessage
	for _, message := range messages {
		switch message.Role {
		case RoleUser:
			blocks, err := toAnthropicContentBlocks(message.Content, false)
			if err != nil {
				return nil, err
			}
			if len(blocks) > 0 {
				result = append(result, anthropicMessage{Role: "user", Content: blocks})
			}
		case RoleAssistant:
			blocks, err := toAnthropicContentBlocks(message.Content, true)
			if err != nil {
				return nil, err
			}
			if len(blocks) > 0 {
				result = append(result, anthropicMessage{Role: "assistant", Content: blocks})
			}
		case RoleTool:
			blocks, err := toAnthropicToolResults(message.Content)
			if err != nil {
				return nil, err
			}
			if len(blocks) > 0 {
				result = append(result, anthropicMessage{Role: "user", Content: blocks})
			}
		}
	}
	return result, nil
}

func toAnthropicContentBlocks(blocks []ContentBlock, isAssistant bool) ([]anthropicContentBlock, error) {
	var result []anthropicContentBlock
	for _, block := range blocks {
		switch block.Type {
		case ContentText:
			text := strings.TrimSpace(block.Text)
			if text != "" {
				result = append(result, anthropicContentBlock{
					Type: "text",
					Text: text,
				})
			}
		case ContentToolCall:
			if !isAssistant {
				continue
			}
			if block.ToolCall == nil || !json.Valid(block.ToolCall.Arguments) {
				return nil, fmt.Errorf("Anthropic tool call requires valid arguments")
			}
			result = append(result, anthropicContentBlock{
				Type:  "tool_use",
				ID:    block.ToolCall.ID,
				Name:  block.ToolCall.Name,
				Input: block.ToolCall.Arguments,
			})
		default:
			return nil, fmt.Errorf("unsupported content type %q for Anthropic", block.Type)
		}
	}
	return result, nil
}

func toAnthropicToolResults(blocks []ContentBlock) ([]anthropicContentBlock, error) {
	var result []anthropicContentBlock
	for _, block := range blocks {
		if block.Type != ContentToolResult {
			continue
		}
		if block.ToolResult == nil {
			return nil, fmt.Errorf("Anthropic tool result is required")
		}
		content := string(block.ToolResult.Output)
		if block.ToolResult.Error != "" {
			encoded, _ := json.Marshal(map[string]string{"error": block.ToolResult.Error})
			content = string(encoded)
		}
		if content == "" {
			content = "{}"
		}
		result = append(result, anthropicContentBlock{
			Type:      "tool_result",
			ToolUseID: block.ToolResult.ToolCallID,
			Content:   content,
		})
	}
	return result, nil
}

func parseAnthropicResponse(response anthropicResponse) (AgentResponse, error) {
	if response.Error != nil {
		return AgentResponse{}, fmt.Errorf("Anthropic API error: %s", response.Error.Message)
	}

	result := AgentResponse{
		Message: Message{Role: RoleAssistant},
		Usage: TokenUsage{
			InputTokens:  response.Usage.InputTokens,
			OutputTokens: response.Usage.OutputTokens,
		},
	}

	hasToolCall := false
	for _, block := range response.Content {
		switch block.Type {
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				result.Message.Content = append(result.Message.Content, ContentBlock{
					Type: ContentText,
					Text: block.Text,
				})
			}
		case "tool_use":
			if block.ID == "" || block.Name == "" || !json.Valid(block.Input) {
				return AgentResponse{}, fmt.Errorf("Anthropic returned an invalid tool use block")
			}
			hasToolCall = true
			result.Message.Content = append(result.Message.Content, ContentBlock{
				Type: ContentToolCall,
				ToolCall: &ToolCall{
					ID:        block.ID,
					Name:      block.Name,
					Arguments: block.Input,
				},
			})
		}
	}

	if hasToolCall {
		result.StopReason = StopToolCall
	} else {
		switch response.StopReason {
		case "end_turn":
			result.StopReason = StopComplete
		case "max_tokens":
			result.StopReason = StopLength
		case "stop_sequence":
			result.StopReason = StopComplete
		case "refusal":
			result.StopReason = StopRefusal
		default:
			result.StopReason = StopComplete
		}
	}

	if len(result.Message.Content) == 0 {
		return AgentResponse{}, fmt.Errorf("Anthropic response contained no text or tool use content")
	}

	return result, nil
}

func (a *AnthropicAgent) do(ctx context.Context, path string, body, result any) error {
	if strings.TrimSpace(a.apiKey) == "" {
		return fmt.Errorf("Anthropic API key is not configured")
	}

	var requestBody io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		requestBody = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", a.baseURL+path, requestBody)
	if err != nil {
		return err
	}
	req.Header.Set("x-api-key", a.apiKey)
	req.Header.Set("anthropic-version", anthropicAPIVersion)
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return fmt.Errorf("HTTP %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("decode Anthropic response: %w", err)
	}

	return nil
}

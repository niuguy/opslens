package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/attribute"
)

type OpenAIAgent struct {
	client *OpenAI
	model  string
}

var _ AgentModel = (*OpenAIAgent)(nil)

func NewOpenAIAgent(baseURL, apiKey, model string) *OpenAIAgent {
	return &OpenAIAgent{
		client: NewOpenAI(baseURL, apiKey, "", ""),
		model:  model,
	}
}

func (a *OpenAIAgent) Descriptor() ModelDescriptor {
	return ModelDescriptor{
		Provider: "openai",
		Model:    a.model,
		Capabilities: ModelCapabilities{
			ToolCalling:      true,
			ParallelTools:    true,
			StrictToolSchema: true,
		},
	}
}

type openAIContinuation struct {
	Output []json.RawMessage `json:"output"`
}

type openAIResponseInput struct {
	Role      string `json:"role,omitempty"`
	Content   string `json:"content,omitempty"`
	Type      string `json:"type,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Output    string `json:"output,omitempty"`
}

type openAIResponseTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
	Strict      bool            `json:"strict"`
}

func (a *OpenAIAgent) Turn(
	ctx context.Context,
	request AgentRequest,
) (response AgentResponse, err error) {
	ctx, span := startModelSpan(
		ctx,
		"openai.agent_turn",
		attribute.String("llm.provider", "openai"),
		attribute.String("llm.request.model", a.model),
		attribute.Int("llm.request.tool_count", len(request.Tools)),
		attribute.Int("llm.request.max_output_tokens", request.MaxTokens),
	)
	defer func() {
		if response.Usage != (TokenUsage{}) {
			setTokenUsage(span, response.Usage)
		}
		finishModelSpan(span, err)
	}()

	if strings.TrimSpace(a.model) == "" {
		return AgentResponse{}, errors.New("OpenAI agent model is required")
	}
	input, err := openAIInput(request.Messages, request.Continuation)
	if err != nil {
		return AgentResponse{}, err
	}
	tools := make([]openAIResponseTool, 0, len(request.Tools))
	for _, tool := range request.Tools {
		if strings.TrimSpace(tool.Name) == "" ||
			strings.TrimSpace(tool.Description) == "" ||
			len(tool.InputSchema) == 0 ||
			!json.Valid(tool.InputSchema) {
			return AgentResponse{}, fmt.Errorf("tool name, description, and valid input schema are required")
		}
		tools = append(tools, openAIResponseTool{
			Type:        "function",
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  tool.InputSchema,
			Strict:      true,
		})
	}
	toolChoice := request.ToolChoice
	if toolChoice == "" {
		toolChoice = ToolChoiceAuto
	}
	body := struct {
		Model             string               `json:"model"`
		Instructions      string               `json:"instructions,omitempty"`
		Input             []any                `json:"input"`
		Tools             []openAIResponseTool `json:"tools,omitempty"`
		ToolChoice        ToolChoice           `json:"tool_choice,omitempty"`
		ParallelToolCalls bool                 `json:"parallel_tool_calls"`
		MaxOutputTokens   int                  `json:"max_output_tokens,omitempty"`
		Store             bool                 `json:"store"`
		Include           []string             `json:"include,omitempty"`
	}{
		Model:             a.model,
		Instructions:      request.Instructions,
		Input:             input,
		Tools:             tools,
		ToolChoice:        toolChoice,
		ParallelToolCalls: false,
		MaxOutputTokens:   request.MaxTokens,
		Store:             false,
		Include:           []string{"reasoning.encrypted_content"},
	}
	var apiResponse struct {
		ID     string            `json:"id"`
		Status string            `json:"status"`
		Output []json.RawMessage `json:"output"`
		Usage  struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := a.client.do(ctx, "POST", "/responses", body, &apiResponse); err != nil {
		return AgentResponse{}, fmt.Errorf("openai agent turn with %q: %w", a.model, err)
	}
	return parseOpenAIAgentResponse(apiResponse.Status, apiResponse.Output, apiResponse.Usage.InputTokens, apiResponse.Usage.OutputTokens)
}

func openAIInput(messages []Message, continuationRaw json.RawMessage) ([]any, error) {
	var continuation openAIContinuation
	if len(continuationRaw) > 0 {
		if err := json.Unmarshal(continuationRaw, &continuation); err != nil {
			return nil, fmt.Errorf("decode OpenAI continuation: %w", err)
		}
	}
	continuedCalls := make(map[string]struct{})
	for _, raw := range continuation.Output {
		var item struct {
			Type   string `json:"type"`
			CallID string `json:"call_id"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, fmt.Errorf("decode OpenAI continuation item: %w", err)
		}
		if item.Type == "function_call" {
			continuedCalls[item.CallID] = struct{}{}
		}
	}
	var input []any
	continuationInserted := false
	insertContinuation := func() {
		if continuationInserted {
			return
		}
		for _, raw := range continuation.Output {
			input = append(input, raw)
		}
		continuationInserted = true
	}
	for _, message := range messages {
		var textParts []string
		for _, content := range message.Content {
			switch content.Type {
			case ContentText:
				if strings.TrimSpace(content.Text) != "" {
					textParts = append(textParts, content.Text)
				}
			case ContentToolCall:
				if content.ToolCall == nil || !json.Valid(content.ToolCall.Arguments) {
					return nil, errors.New("provider-neutral tool call requires valid arguments")
				}
				if _, continued := continuedCalls[content.ToolCall.ID]; continued {
					insertContinuation()
					continue
				}
				input = append(input, openAIResponseInput{
					Type:      "function_call",
					CallID:    content.ToolCall.ID,
					Name:      content.ToolCall.Name,
					Arguments: string(content.ToolCall.Arguments),
				})
			case ContentToolResult:
				if content.ToolResult == nil {
					return nil, errors.New("provider-neutral tool result is required")
				}
				output := string(content.ToolResult.Output)
				if content.ToolResult.Error != "" {
					encoded, _ := json.Marshal(map[string]string{"error": content.ToolResult.Error})
					output = string(encoded)
				}
				if output == "" {
					output = "{}"
				}
				input = append(input, openAIResponseInput{
					Type:   "function_call_output",
					CallID: content.ToolResult.ToolCallID,
					Output: output,
				})
			default:
				return nil, fmt.Errorf("unsupported provider-neutral content type %q", content.Type)
			}
		}
		if len(textParts) > 0 {
			role := string(message.Role)
			if role != string(RoleUser) && role != string(RoleAssistant) {
				return nil, fmt.Errorf("text content cannot use role %q", message.Role)
			}
			input = append(input, openAIResponseInput{
				Role:    role,
				Content: strings.Join(textParts, "\n"),
			})
		}
	}
	if len(continuation.Output) > 0 && !continuationInserted {
		insertContinuation()
	}
	return input, nil
}

func parseOpenAIAgentResponse(
	status string,
	output []json.RawMessage,
	inputTokens int,
	outputTokens int,
) (AgentResponse, error) {
	response := AgentResponse{
		Message: Message{Role: RoleAssistant},
		Usage: TokenUsage{
			InputTokens:  inputTokens,
			OutputTokens: outputTokens,
		},
	}
	hasToolCall := false
	for _, raw := range output {
		var item struct {
			Type      string `json:"type"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Content   []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return AgentResponse{}, fmt.Errorf("decode OpenAI output item: %w", err)
		}
		switch item.Type {
		case "message":
			for _, content := range item.Content {
				switch content.Type {
				case "output_text":
					if strings.TrimSpace(content.Text) != "" {
						response.Message.Content = append(response.Message.Content, ContentBlock{
							Type: ContentText,
							Text: content.Text,
						})
					}
				case "refusal":
					response.StopReason = StopRefusal
				}
			}
		case "function_call":
			arguments := json.RawMessage(item.Arguments)
			if item.CallID == "" || item.Name == "" || !json.Valid(arguments) {
				return AgentResponse{}, errors.New("OpenAI returned an invalid function call")
			}
			hasToolCall = true
			response.Message.Content = append(response.Message.Content, ContentBlock{
				Type: ContentToolCall,
				ToolCall: &ToolCall{
					ID:        item.CallID,
					Name:      item.Name,
					Arguments: arguments,
				},
			})
		}
	}
	if hasToolCall {
		response.StopReason = StopToolCall
		continuation, err := json.Marshal(openAIContinuation{Output: output})
		if err != nil {
			return AgentResponse{}, err
		}
		response.Continuation = continuation
	} else if response.StopReason == "" {
		if status == "incomplete" {
			response.StopReason = StopLength
		} else {
			response.StopReason = StopComplete
		}
	}
	if len(response.Message.Content) == 0 {
		return AgentResponse{}, fmt.Errorf("OpenAI response status %q contained no message or function call", status)
	}
	return response, nil
}

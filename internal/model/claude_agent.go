package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// ClaudeAgent drives the Claude Code CLI (claude) in headless mode. Each Turn
// runs `claude --output-format json --bare -p <prompt>` and maps the final text
// result onto AgentResponse. Claude Code runs its own agent loop with its own
// tools, so this is a one-shot reasoning mode: the caller's Tools are not
// passed through and StopReason is always StopComplete.
type ClaudeAgent struct {
	binary  string
	apiKey  string
	model   string
	timeout time.Duration
	run     subprocessRunner
}

var _ AgentModel = (*ClaudeAgent)(nil)

func NewClaudeAgent(binary, apiKey, model string) *ClaudeAgent {
	if strings.TrimSpace(binary) == "" {
		binary = "claude"
	}
	return &ClaudeAgent{
		binary:  binary,
		apiKey:  apiKey,
		model:   model,
		timeout: defaultSubprocessTimeout,
	}
}

func (a *ClaudeAgent) Descriptor() ModelDescriptor {
	return ModelDescriptor{
		Provider: "claude-code",
		Model:    a.model,
		Capabilities: ModelCapabilities{
			ToolCalling:      false,
			ParallelTools:    false,
			StrictToolSchema: false,
		},
	}
}

func (a *ClaudeAgent) Turn(
	ctx context.Context,
	request AgentRequest,
) (AgentResponse, error) {
	if strings.TrimSpace(a.binary) == "" {
		return AgentResponse{}, errors.New("Claude Code binary is not configured")
	}
	prompt := renderSubprocessPrompt(request.Instructions, request.Messages)
	if prompt == "" {
		return AgentResponse{}, errors.New("Claude Code prompt is empty")
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if a.timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, a.timeout)
		defer cancel()
	}

	args := []string{"--output-format", "json"}
	if strings.TrimSpace(a.apiKey) != "" {
		args = append(args, "--bare")
	}
	if mcpArgs, err := claudeMCPConfigArgs(); err == nil {
		args = append(args, "--allowedTools", "mcp__opslens__*")
		args = append(args, mcpArgs...)
	}
	args = append(args, "-p", prompt)
	if strings.TrimSpace(a.model) != "" {
		args = append([]string{"--model", a.model}, args...)
	}
	var env []string
	if strings.TrimSpace(a.apiKey) != "" {
		env = append(env, "ANTHROPIC_API_KEY="+a.apiKey)
	}

	run := a.run
	if run == nil {
		run = runCommand
	}
	output, err := run(runCtx, a.binary, env, args...)
	if err != nil {
		return AgentResponse{}, err
	}
	return parseClaudeResult(output)
}

func claudeMCPConfigArgs() ([]string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cfg, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			"opslens": map[string]any{
				"type":    "stdio",
				"command": exe,
				"args":    []string{"mcp"},
			},
		},
	})
	if err != nil {
		return nil, err
	}
	return []string{"--mcp-config", string(cfg)}, nil
}

func parseClaudeResult(output string) (AgentResponse, error) {
	var parsed struct {
		Result string `json:"result"`
		Usage  struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(output), &parsed); err != nil {
		return AgentResponse{}, fmt.Errorf("decode Claude Code output: %w", err)
	}
	if strings.TrimSpace(parsed.Result) == "" {
		return AgentResponse{}, errors.New("Claude Code returned an empty result")
	}
	return AgentResponse{
		Message: Message{
			Role:    RoleAssistant,
			Content: []ContentBlock{{Type: ContentText, Text: parsed.Result}},
		},
		StopReason: StopComplete,
		Usage: TokenUsage{
			InputTokens:  parsed.Usage.InputTokens,
			OutputTokens: parsed.Usage.OutputTokens,
		},
	}, nil
}

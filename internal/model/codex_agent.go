package model

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// CodexAgent drives the Codex CLI (codex) in non-interactive mode. Each Turn
// runs `codex exec --json --ephemeral --sandbox read-only --skip-git-repo-check
// <prompt>` and maps the final agent message onto AgentResponse. Codex runs its
// own agent loop with its own tools, so this is a one-shot reasoning mode: the
// caller's Tools are not passed through and StopReason is always StopComplete.
type CodexAgent struct {
	binary  string
	apiKey  string
	model   string
	timeout time.Duration
	run     subprocessRunner
}

var _ AgentModel = (*CodexAgent)(nil)

func NewCodexAgent(binary, apiKey, model string) *CodexAgent {
	if strings.TrimSpace(binary) == "" {
		binary = "codex"
	}
	return &CodexAgent{
		binary:  binary,
		apiKey:  apiKey,
		model:   model,
		timeout: defaultSubprocessTimeout,
	}
}

func (a *CodexAgent) Descriptor() ModelDescriptor {
	return ModelDescriptor{
		Provider: "codex",
		Model:    a.model,
		Capabilities: ModelCapabilities{
			ToolCalling:      false,
			ParallelTools:    false,
			StrictToolSchema: false,
		},
	}
}

func (a *CodexAgent) Turn(
	ctx context.Context,
	request AgentRequest,
) (AgentResponse, error) {
	if strings.TrimSpace(a.binary) == "" {
		return AgentResponse{}, errors.New("Codex binary is not configured")
	}
	prompt := renderSubprocessPrompt(request.Instructions, request.Messages)
	if prompt == "" {
		return AgentResponse{}, errors.New("Codex prompt is empty")
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if a.timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, a.timeout)
		defer cancel()
	}

	args := []string{"exec", "--json", "--ephemeral"}
	if strings.TrimSpace(a.model) != "" {
		args = append(args, "-m", a.model)
	}
	mcpArgs, mcpErr := codexMCPConfigArgs()
	if mcpErr == nil {
		// codex exec requires --dangerously-bypass-approvals-and-sandbox
		// to call MCP tools non-interactively; default_tools_approval_mode
		// does not apply in exec mode. Tracked upstream:
		// https://github.com/openai/codex/issues/24135
		args = append(args, "--dangerously-bypass-approvals-and-sandbox")
		args = append(args, mcpArgs...)
	} else {
		args = append(args, "--sandbox", "read-only")
	}
	args = append(args, "--skip-git-repo-check", prompt)
	var env []string
	if strings.TrimSpace(a.apiKey) != "" {
		env = append(env, "CODEX_API_KEY="+a.apiKey)
	}

	run := a.run
	if run == nil {
		run = runCommand
	}
	output, err := run(runCtx, a.binary, env, args...)
	if err != nil {
		return AgentResponse{}, err
	}
	return parseCodexResult(output)
}

func codexMCPConfigArgs() ([]string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	wd, wdErr := os.Getwd()
	args := []string{
		"-c", fmt.Sprintf("mcp_servers.opslens.command=%q", exe),
		"-c", "mcp_servers.opslens.args=[\"mcp\"]",
	}
	if wdErr == nil {
		args = append(args, "-c", fmt.Sprintf("mcp_servers.opslens.cwd=%q", wd))
	}
	return args, nil
}

func parseCodexResult(output string) (AgentResponse, error) {
	var finalText string
	var inputTokens, outputTokens int

	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event struct {
			Type string `json:"type"`
			Item struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
			Usage struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		switch event.Type {
		case "item.completed":
			if event.Item.Type == "agent_message" {
				finalText = event.Item.Text
			}
		case "turn.completed":
			inputTokens = event.Usage.InputTokens
			outputTokens = event.Usage.OutputTokens
		}
	}

	if strings.TrimSpace(finalText) == "" {
		return AgentResponse{}, errors.New("Codex returned no final agent message")
	}
	return AgentResponse{
		Message: Message{
			Role:    RoleAssistant,
			Content: []ContentBlock{{Type: ContentText, Text: finalText}},
		},
		StopReason: StopComplete,
		Usage: TokenUsage{
			InputTokens:  inputTokens,
			OutputTokens: outputTokens,
		},
	}, nil
}

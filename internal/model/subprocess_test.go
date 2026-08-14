package model

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestRenderSubprocessPrompt_IncludesInstructionsAndHistory(t *testing.T) {
	prompt := renderSubprocessPrompt("Be a careful investigator.", []Message{
		{Role: RoleUser, Content: []ContentBlock{{Type: ContentText, Text: "payment refused"}}},
		{Role: RoleTool, Content: []ContentBlock{{
			Type:       ContentToolResult,
			ToolResult: &ToolResult{ToolCallID: "c1", Output: []byte(`"evidence"`)},
		}}},
	})
	for _, want := range []string{"Be a careful investigator.", "payment refused", "evidence"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt should contain %q:\n%s", want, prompt)
		}
	}
}

func TestRenderSubprocessPrompt_Empty(t *testing.T) {
	if got := renderSubprocessPrompt("", nil); got != "" {
		t.Errorf("expected empty prompt, got %q", got)
	}
}

func TestParseClaudeResult(t *testing.T) {
	resp, err := parseClaudeResult(`{"result":"the answer","usage":{"input_tokens":12,"output_tokens":3}}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != StopComplete {
		t.Errorf("expected StopComplete, got %q", resp.StopReason)
	}
	if resp.Usage.InputTokens != 12 || resp.Usage.OutputTokens != 3 {
		t.Errorf("unexpected usage: %+v", resp.Usage)
	}
	text := testMessageText(resp.Message)
	if text != "the answer" {
		t.Errorf("unexpected text %q", text)
	}
}

func TestParseClaudeResult_EmptyResult(t *testing.T) {
	if _, err := parseClaudeResult(`{"result":""}`); err == nil {
		t.Error("expected error for empty result")
	}
}

func TestParseClaudeResult_InvalidJSON(t *testing.T) {
	if _, err := parseClaudeResult("not json"); err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestParseCodexResult(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"thread.started","thread_id":"t1"}`,
		`{"type":"item.completed","item":{"id":"i1","type":"agent_message","text":"intermediate"}}`,
		`{"type":"item.completed","item":{"id":"i2","type":"agent_message","text":"final answer"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":100,"output_tokens":20}}`,
	}, "\n")
	resp, err := parseCodexResult(stream)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != StopComplete {
		t.Errorf("expected StopComplete, got %q", resp.StopReason)
	}
	if testMessageText(resp.Message) != "final answer" {
		t.Errorf("expected final answer, got %q", testMessageText(resp.Message))
	}
	if resp.Usage.InputTokens != 100 || resp.Usage.OutputTokens != 20 {
		t.Errorf("unexpected usage: %+v", resp.Usage)
	}
}

func TestParseCodexResult_NoAgentMessage(t *testing.T) {
	if _, err := parseCodexResult(`{"type":"thread.started","thread_id":"t1"}`); err == nil {
		t.Error("expected error when no agent message")
	}
}

func TestParseCodexResult_ToleratesNonJSON(t *testing.T) {
	stream := "progress on stderr\n" + `{"type":"item.completed","item":{"type":"agent_message","text":"ok"}}` + "\n"
	if _, err := parseCodexResult(stream); err != nil {
		t.Fatalf("non-JSON lines should be tolerated: %v", err)
	}
}

func TestNewAgent_SubprocessProviders(t *testing.T) {
	claude, err := NewAgent("claude-code", "", "key", "sonnet")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := claude.(*ClaudeAgent); !ok {
		t.Errorf("expected *ClaudeAgent, got %T", claude)
	}
	codex, err := NewAgent("codex", "", "key", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := codex.(*CodexAgent); !ok {
		t.Errorf("expected *CodexAgent, got %T", codex)
	}
}

func TestClaudeAgent_Turn_UsesFakeRunner(t *testing.T) {
	agent := NewClaudeAgent("claude", "secret", "sonnet")
	var gotName string
	var gotArgs []string
	var gotEnv []string
	agent.run = func(_ context.Context, name string, env []string, args ...string) (string, error) {
		gotName = name
		gotArgs = args
		gotEnv = env
		return `{"result":"done","usage":{"input_tokens":1,"output_tokens":2}}`, nil
	}

	resp, err := agent.Turn(context.Background(), AgentRequest{
		Instructions: "Investigate.",
		Messages:     []Message{{Role: RoleUser, Content: []ContentBlock{{Type: ContentText, Text: "boom"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotName != "claude" {
		t.Errorf("expected binary claude, got %q", gotName)
	}
	if !containsArg(gotArgs, "--output-format", "json") ||
		!containsArg(gotArgs, "--bare") ||
		!containsArg(gotArgs, "--model", "sonnet") ||
		!containsArg(gotArgs, "-p") {
		t.Errorf("unexpected args: %v", gotArgs)
	}
	if !reflect.DeepEqual(gotEnv, []string{"ANTHROPIC_API_KEY=secret"}) {
		t.Errorf("unexpected env: %v", gotEnv)
	}
	if !containsArg(gotArgs, "--mcp-config") {
		t.Errorf("expected --mcp-config in Claude agent args: %v", gotArgs)
	}
	if testMessageText(resp.Message) != "done" {
		t.Errorf("unexpected text %q", testMessageText(resp.Message))
	}
}

func TestCodexAgent_Turn_UsesFakeRunner(t *testing.T) {
	agent := NewCodexAgent("codex", "secret", "")
	var gotArgs []string
	var gotEnv []string
	agent.run = func(_ context.Context, _ string, env []string, args ...string) (string, error) {
		gotArgs = args
		gotEnv = env
		return `{"type":"item.completed","item":{"type":"agent_message","text":"done"}}` + "\n", nil
	}

	resp, err := agent.Turn(context.Background(), AgentRequest{
		Instructions: "Investigate.",
		Messages:     []Message{{Role: RoleUser, Content: []ContentBlock{{Type: ContentText, Text: "boom"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !containsArg(gotArgs, "exec") ||
		!containsArg(gotArgs, "--json") ||
		!containsArg(gotArgs, "--ephemeral") ||
		!containsArg(gotArgs, "--dangerously-bypass-approvals-and-sandbox") ||
		!containsArg(gotArgs, "--skip-git-repo-check") {
		t.Errorf("unexpected args: %v", gotArgs)
	}
	if !reflect.DeepEqual(gotEnv, []string{"CODEX_API_KEY=secret"}) {
		t.Errorf("unexpected env: %v", gotEnv)
	}
	if !containsArg(gotArgs, "-c") {
		t.Errorf("expected -c mcp config flags in codex args: %v", gotArgs)
	}
	if testMessageText(resp.Message) != "done" {
		t.Errorf("unexpected text %q", testMessageText(resp.Message))
	}
}

func TestClaudeAgent_Turn_OmitsBareWithoutAPIKey(t *testing.T) {
	agent := NewClaudeAgent("claude", "", "")
	var gotArgs []string
	agent.run = func(_ context.Context, _ string, _ []string, args ...string) (string, error) {
		gotArgs = args
		return `{"result":"done"}`, nil
	}
	_, err := agent.Turn(context.Background(), AgentRequest{
		Messages: []Message{{Role: RoleUser, Content: []ContentBlock{{Type: ContentText, Text: "boom"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if containsArg(gotArgs, "--bare") {
		t.Errorf("--bare should be omitted without an API key: %v", gotArgs)
	}
}

func TestIsSubprocessProvider(t *testing.T) {
	for provider, want := range map[string]bool{
		"claude-code": true,
		"codex":       true,
		"openai":      false,
		"anthropic":   false,
	} {
		if got := IsSubprocessProvider(provider); got != want {
			t.Errorf("IsSubprocessProvider(%q) = %v, want %v", provider, got, want)
		}
	}
}

func TestClaudeMCPConfigArgs(t *testing.T) {
	args, err := claudeMCPConfigArgs()
	if err != nil {
		t.Fatal(err)
	}
	if !containsArg(args, "--mcp-config") {
		t.Fatalf("expected --mcp-config flag: %v", args)
	}
	for i, a := range args {
		if a == "--mcp-config" && i+1 < len(args) {
			var cfg map[string]any
			if err := json.Unmarshal([]byte(args[i+1]), &cfg); err != nil {
				t.Fatalf("mcp config not valid JSON: %v", err)
			}
			servers := cfg["mcpServers"].(map[string]any)["opslens"].(map[string]any)
			if servers["type"] != "stdio" {
				t.Errorf("expected type stdio, got %v", servers["type"])
			}
			if servers["command"] == nil || servers["command"].(string) == "" {
				t.Error("expected non-empty command")
			}
			return
		}
	}
	t.Error("--mcp-config value not found")
}

func TestCodexMCPConfigArgs(t *testing.T) {
	args, err := codexMCPConfigArgs()
	if err != nil {
		t.Fatal(err)
	}
	if !containsArg(args, "-c") {
		t.Fatalf("expected -c flags: %v", args)
	}
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" && i+1 < len(args) {
			val := args[i+1]
			if strings.HasPrefix(val, "mcp_servers.opslens") {
				continue
			}
		}
	}
}

func TestClaudeAgent_Turn_PropagatesRunnerError(t *testing.T) {
	agent := NewClaudeAgent("claude", "", "")
	agent.run = func(context.Context, string, []string, ...string) (string, error) {
		return "", errors.New("claude failed")
	}
	_, err := agent.Turn(context.Background(), AgentRequest{
		Messages: []Message{{Role: RoleUser, Content: []ContentBlock{{Type: ContentText, Text: "x"}}}},
	})
	if err == nil {
		t.Error("expected error from runner")
	}
}

func testMessageText(m Message) string {
	var parts []string
	for _, c := range m.Content {
		if c.Type == ContentText && strings.TrimSpace(c.Text) != "" {
			parts = append(parts, strings.TrimSpace(c.Text))
		}
	}
	return strings.Join(parts, "\n")
}

func containsArg(args []string, want ...string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		match := true
		for j, w := range want {
			if args[i+j] != w {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

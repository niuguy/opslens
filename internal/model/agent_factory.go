package model

import "fmt"

func IsSubprocessProvider(provider string) bool {
	switch provider {
	case "claude-code", "codex":
		return true
	default:
		return false
	}
}

func NewAgent(provider, baseURL, apiKey, model string) (AgentModel, error) {
	switch provider {
	case "openai":
		return NewOpenAIAgent(baseURL, apiKey, model), nil
	case "anthropic":
		return NewAnthropicAgent(baseURL, apiKey, model), nil
	case "claude-code":
		return NewClaudeAgent("", apiKey, model), nil
	case "codex":
		return NewCodexAgent("", apiKey, model), nil
	default:
		return nil, fmt.Errorf("unsupported agent provider %q", provider)
	}
}

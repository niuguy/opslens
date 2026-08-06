package model

import "fmt"

func NewAgent(provider, baseURL, apiKey, model string) (AgentModel, error) {
	switch provider {
	case "openai":
		return NewOpenAIAgent(baseURL, apiKey, model), nil
	case "anthropic":
		return NewAnthropicAgent(baseURL, apiKey, model), nil
	default:
		return nil, fmt.Errorf("unsupported agent provider %q", provider)
	}
}

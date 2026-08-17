package investigation

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ToolProvider discovers one related set of investigation tools. Providers
// may be built into OpsLens or backed by a trusted external plugin.
type ToolProvider interface {
	Name() string
	Tools(context.Context) ([]AgentTool, error)
}

type ToolRegistry struct {
	providers []ToolProvider
}

func NewToolRegistry(providers ...ToolProvider) *ToolRegistry {
	return &ToolRegistry{providers: providers}
}

func (r *ToolRegistry) Register(provider ToolProvider) {
	if provider != nil {
		r.providers = append(r.providers, provider)
	}
}

func (r *ToolRegistry) Tools(ctx context.Context) ([]AgentTool, error) {
	if r == nil {
		return nil, errors.New("tool registry is required")
	}
	var tools []AgentTool
	seenProviders := make(map[string]struct{}, len(r.providers))
	seenTools := make(map[string]string)
	for _, provider := range r.providers {
		name := strings.TrimSpace(provider.Name())
		if name == "" {
			return nil, errors.New("tool provider name is required")
		}
		if _, duplicate := seenProviders[name]; duplicate {
			return nil, fmt.Errorf("duplicate tool provider %q", name)
		}
		seenProviders[name] = struct{}{}
		provided, err := provider.Tools(ctx)
		if err != nil {
			return nil, fmt.Errorf("load %s tools: %w", name, err)
		}
		for _, tool := range provided {
			if tool == nil {
				return nil, fmt.Errorf("tool provider %q returned a nil tool", name)
			}
			toolName := strings.TrimSpace(tool.Definition().Name)
			if toolName == "" {
				return nil, fmt.Errorf("tool provider %q returned an unnamed tool", name)
			}
			if owner, duplicate := seenTools[toolName]; duplicate {
				return nil, fmt.Errorf(
					"duplicate tool %q from providers %q and %q",
					toolName,
					owner,
					name,
				)
			}
			seenTools[toolName] = name
			tools = append(tools, tool)
		}
	}
	return tools, nil
}

type StaticToolProvider struct {
	ProviderName  string
	ProviderTools []AgentTool
}

func (p StaticToolProvider) Name() string { return p.ProviderName }

func (p StaticToolProvider) Tools(context.Context) ([]AgentTool, error) {
	return p.ProviderTools, nil
}

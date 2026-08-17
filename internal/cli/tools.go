package cli

import (
	"context"
	"fmt"

	"github.com/niuguy/opslens/internal/investigation"
	pluginpkg "github.com/niuguy/opslens/internal/plugin"
)

func newInvestigationTools(
	ctx context.Context,
	r *runtime,
) ([]investigation.AgentTool, error) {
	builtIn := investigation.NewReadOnlyTools(
		r.store,
		r.store,
		r.embedder,
		r.cfg.Catalog.WorkspaceID,
		r.cfg.Catalog.ProjectID,
		r.cfg.Retrieval.LexicalWeight,
		r.cfg.Retrieval.VectorWeight,
		r.cfg.Retrieval.Candidates,
	)
	builtIn = append(
		builtIn,
		investigation.NewObservabilityTools(
			newLiveQueryService(r),
			r.store,
			r.cfg.Catalog.WorkspaceID,
			r.cfg.Catalog.ProjectID,
		)...,
	)
	builtIn = append(builtIn, investigation.NewKubernetesTool())

	registry := investigation.NewToolRegistry(investigation.StaticToolProvider{
		ProviderName:  "built-in",
		ProviderTools: builtIn,
	})
	if len(r.cfg.Plugins.Enabled) > 0 {
		registryPath, err := pluginpkg.DefaultRegistryPath()
		if err != nil {
			return nil, err
		}
		store, err := pluginpkg.OpenStore(registryPath)
		if err != nil {
			return nil, err
		}
		providers, err := pluginpkg.LoadEnabledProviders(
			store,
			r.root,
			r.cfg.Plugins.Enabled,
		)
		if err != nil {
			return nil, err
		}
		for _, provider := range providers {
			registry.Register(provider)
		}
	}
	tools, err := registry.Tools(ctx)
	if err != nil {
		return nil, err
	}
	externalCount := len(tools) - len(builtIn)
	if externalCount > r.cfg.Plugins.MaxExternalTools {
		return nil, fmt.Errorf(
			"enabled plugins expose %d tools, exceeding plugins.maxExternalTools=%d",
			externalCount,
			r.cfg.Plugins.MaxExternalTools,
		)
	}
	return tools, nil
}

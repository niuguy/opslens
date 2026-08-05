package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/model"
	"github.com/niuguy/opslens/internal/retrieval"
	"github.com/niuguy/opslens/internal/store"
)

const agentSearchLimit = 6

type AgentTool interface {
	Definition() model.ToolDefinition
	SideEffect() domain.ToolSideEffect
	Execute(context.Context, json.RawMessage) (json.RawMessage, error)
}

type lexicalSearchTool struct {
	name        string
	description string
	search      func(context.Context, string) ([]domain.SearchResult, error)
}

func NewReadOnlyTools(
	documents store.Store,
	evidence store.EvidenceStore,
	embedder retrieval.Embedder,
	workspaceID string,
	projectID string,
	lexicalWeight float64,
	vectorWeight float64,
	candidates int,
) []AgentTool {
	docService := retrieval.New(documents, embedder, lexicalWeight, vectorWeight, candidates)

	catalogKinds := []domain.EvidenceKind{
		domain.EvidenceKindService,
		domain.EvidenceKindSignal,
		domain.EvidenceKindQuery,
	}
	historyKinds := []domain.EvidenceKind{
		domain.EvidenceKindIncident,
		domain.EvidenceKindObservation,
		domain.EvidenceKindRemediation,
	}
	return []AgentTool{
		&lexicalSearchTool{
			name:        "search_runbooks",
			description: "Search indexed project documentation and runbooks, including structured OpsLens InvestigationPlaybooks, for operational guidance. Uses hybrid search combining lexical matching and semantic vector similarity for higher-quality results. Use playbook triggers and investigation steps as a diagnostic plan, not as proof. Returns evidence IDs, paths, line ranges, and bounded excerpts.",
			search: func(ctx context.Context, query string) ([]domain.SearchResult, error) {
				if embedder == nil {
					return documents.LexicalSearch(ctx, query, agentSearchLimit)
				}
				results, err := docService.Search(ctx, query, "hybrid", agentSearchLimit)
				var warning *retrieval.VectorWarning
				if errors.As(err, &warning) {
					return warning.Results, nil
				}
				if err != nil {
					return nil, fmt.Errorf("hybrid document search: %w", err)
				}
				return results, nil
			},
		},
		&lexicalSearchTool{
			name:        "search_catalog",
			description: "Search the service, signal, and saved-query catalog for relevant operational context. Returns source-backed evidence.",
			search: func(ctx context.Context, query string) ([]domain.SearchResult, error) {
				return searchEvidenceKinds(
					ctx,
					evidence,
					workspaceID,
					projectID,
					query,
					catalogKinds,
				)
			},
		},
		&lexicalSearchTool{
			name:        "search_history",
			description: "Search prior incidents, remediation issues, and compact telemetry observations for similar symptoms and earlier evidence.",
			search: func(ctx context.Context, query string) ([]domain.SearchResult, error) {
				return searchEvidenceKinds(
					ctx,
					evidence,
					workspaceID,
					projectID,
					query,
					historyKinds,
				)
			},
		},
	}
}

func (t *lexicalSearchTool) Definition() model.ToolDefinition {
	return model.ToolDefinition{
		Name:        t.name,
		Description: t.description,
		InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "query": {
      "type": "string",
      "description": "Concise lexical search terms including exact errors, service names, identifiers, or configuration keys."
    }
  },
  "required": ["query"],
  "additionalProperties": false
}`),
	}
}

func (t *lexicalSearchTool) SideEffect() domain.ToolSideEffect {
	return domain.ToolSideEffectRead
}

func (t *lexicalSearchTool) Execute(
	ctx context.Context,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var arguments struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(raw, &arguments); err != nil {
		return nil, errors.New("tool arguments must contain a query string")
	}
	arguments.Query = strings.TrimSpace(arguments.Query)
	if arguments.Query == "" {
		return nil, errors.New("tool query is required")
	}
	if len(arguments.Query) > 1000 {
		return nil, errors.New("tool query exceeds 1000 bytes")
	}
	results, err := t.search(ctx, arguments.Query)
	if err != nil {
		return nil, err
	}
	if results == nil {
		results = []domain.SearchResult{}
	}
	notice := ""
	if len(results) == 0 {
		switch t.name {
		case "search_runbooks":
			notice = "No indexed project documents matched. Review selection with `opslens ingest <path> --dry-run`, then ingest the relevant runbooks or source."
		case "search_catalog":
			notice = "No catalog evidence matched. Continue with runbooks and history, or build an optional catalog before retrying."
		case "search_history":
			notice = "No prior incidents, remediation issues, or stored observations matched. Continue with current project evidence."
		}
	}
	return json.Marshal(struct {
		Results []domain.SearchResult `json:"results"`
		Notice  string                `json:"notice,omitempty"`
	}{Results: results, Notice: notice})
}

func searchEvidenceKinds(
	ctx context.Context,
	evidence store.EvidenceStore,
	workspaceID string,
	projectID string,
	query string,
	kinds []domain.EvidenceKind,
) ([]domain.SearchResult, error) {
	var results []domain.SearchResult
	for _, kind := range kinds {
		matches, err := evidence.LexicalEvidenceSearch(
			ctx,
			query,
			domain.EvidenceFilter{
				WorkspaceID: workspaceID,
				ProjectID:   projectID,
				Kind:        kind,
			},
			agentSearchLimit,
		)
		if err != nil {
			return nil, err
		}
		results = retrieval.MergeLexical(results, matches, agentSearchLimit)
	}
	return results, nil
}

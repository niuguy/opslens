package investigation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/niuguy/opslens/internal/domain"
)

func TestLexicalSearchToolExplainsEmptyEvidence(t *testing.T) {
	for _, name := range []string{
		"search_runbooks",
		"search_catalog",
		"search_history",
	} {
		t.Run(name, func(t *testing.T) {
			tool := &lexicalSearchTool{
				name: name,
				search: func(
					context.Context,
					string,
				) ([]domain.SearchResult, error) {
					return nil, nil
				},
			}
			result, err := tool.Execute(
				t.Context(),
				json.RawMessage(`{"query":"payment unavailable"}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Results []domain.SearchResult `json:"results"`
				Notice  string                `json:"notice"`
			}
			if err := json.Unmarshal(result, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded.Results == nil || strings.TrimSpace(decoded.Notice) == "" {
				t.Fatalf("empty result lacked guidance: %s", result)
			}
		})
	}
}

func TestRunbookSearchEmptyNoticePointsToDryRun(t *testing.T) {
	tool := &lexicalSearchTool{
		name: "search_runbooks",
		search: func(
			context.Context,
			string,
		) ([]domain.SearchResult, error) {
			return []domain.SearchResult{}, nil
		},
	}
	result, err := tool.Execute(
		t.Context(),
		json.RawMessage(`{"query":"exact error"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(result), "opslens ingest") ||
		!strings.Contains(string(result), "--dry-run") {
		t.Fatalf("runbook notice is not actionable: %s", result)
	}
}

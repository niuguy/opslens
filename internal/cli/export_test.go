package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/config"
	"github.com/niuguy/opslens/internal/domain"
)

func TestRenderMarkdownExport(t *testing.T) {
	now := time.Date(2025, 8, 1, 12, 0, 0, 0, time.UTC)
	detail := investigationDetail{
		Session: domain.InvestigationSession{
			ID:         "inv-test-001",
			Status:     domain.InvestigationSessionActive,
			Title:      "Payment service connection refused",
			Provider:   "openai",
			Model:      "gpt-5.6-terra",
			IncidentID: "inc-001",
			CreatedAt:  now,
			UpdatedAt:  now,
		},
		Messages: []domain.InvestigationMessage{
			{
				ID:        "msg-1",
				SessionID: "inv-test-001",
				Sequence:  1,
				Role:      domain.SessionMessageUser,
				Content: []domain.SessionContent{
					{Type: domain.SessionContentText, Text: "payment service returning connection refused"},
				},
				CreatedAt: now,
			},
			{
				ID:        "msg-2",
				SessionID: "inv-test-001",
				Sequence:  2,
				Role:      domain.SessionMessageAssistant,
				Content: []domain.SessionContent{
					{Type: domain.SessionContentText, Text: "Let me investigate the payment service."},
					{
						Type:       domain.SessionContentToolCall,
						ToolCallID: "call-1",
						ToolName:   "search_runbooks",
						Payload:    json.RawMessage(`{"query":"payment connection refused"}`),
					},
				},
				CreatedAt: now,
			},
			{
				ID:        "msg-3",
				SessionID: "inv-test-001",
				Sequence:  3,
				Role:      domain.SessionMessageTool,
				Content: []domain.SessionContent{
					{
						Type:       domain.SessionContentToolResult,
						ToolCallID: "call-1",
						Payload:    json.RawMessage(`{"results":[{"kind":"document","score":0.95,"path":"docs/payment.md"}]}`),
					},
				},
				CreatedAt: now,
			},
		},
		ToolExecutions: []domain.InvestigationToolExecution{
			{
				ID:         "exec-1",
				ToolCallID: "call-1",
				ToolName:   "search_runbooks",
				Status:     domain.ToolExecutionSucceeded,
				StartedAt:  now,
			},
		},
		Incidents: []domain.Incident{
			{
				ID:        "inc-001",
				Status:    domain.IncidentStatusInvestigating,
				Severity:  domain.IncidentSeverityCritical,
				Title:     "Payment service outage",
				Summary:   "Connection refused from upstream.",
				StartedAt: now,
			},
		},
	}

	cfg := config.Default("/tmp/opslens-test")
	output, err := renderMarkdownExport(detail, cfg, "/tmp/opslens-test")
	if err != nil {
		t.Fatal(err)
	}

	requiredStrings := []string{
		"# Investigation: Payment service connection refused",
		"inv-test-001",
		"openai",
		"Payment service outage",
		"critical",
		"Timeline",
		"search_runbooks",
		"Exported by OpsLens",
	}
	for _, s := range requiredStrings {
		if !strings.Contains(output, s) {
			t.Errorf("expected output to contain %q", s)
		}
	}
}

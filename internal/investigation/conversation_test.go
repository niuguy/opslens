package investigation

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/model"
	storesqlite "github.com/niuguy/opslens/internal/store/sqlite"
)

func TestConversationAllowsARepeatedToolOnANewUserTurn(t *testing.T) {
	store, err := storesqlite.Open(filepath.Join(t.TempDir(), "opslens.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	agent := &scriptedAgent{responses: []model.AgentResponse{
		toolCallResponse("call-1"),
		textResponse("Check the payment endpoint."),
		toolCallResponse("call-2"),
		textResponse("The refreshed search confirms the same runbook."),
	}}
	conversation := NewConversation(
		store,
		agent,
		[]AgentTool{&stubAgentTool{}},
		ConversationConfig{
			WorkspaceID: "local",
			ProjectID:   "demo",
			Provider:    "openai",
			Model:       "test-model",
			Runner: RunnerConfig{
				MaxTurns:     3,
				MaxToolCalls: 2,
				MaxTokens:    100,
				Now:          time.Now,
				NewRecordID:  sequentialRecordID(),
			},
		},
	)

	first, err := conversation.Submit(
		t.Context(),
		"",
		"payment connection refused",
		"",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	second, err := conversation.Submit(
		t.Context(),
		first.Session.ID,
		"check the runbook again",
		"",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if first.Run.RunID == second.Run.RunID || second.Run.Text == "" {
		t.Fatalf("unexpected conversation turns: first=%+v second=%+v", first, second)
	}
	history, err := conversation.History(t.Context(), first.Session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Executions) != 2 {
		t.Fatalf("tool execution count = %d, want 2", len(history.Executions))
	}
	for _, execution := range history.Executions {
		if execution.Status != domain.ToolExecutionSucceeded {
			t.Fatalf("tool was not allowed in its own run: %+v", execution)
		}
	}
	if history.Executions[0].RunID == history.Executions[1].RunID {
		t.Fatalf("tool executions share a run ID: %+v", history.Executions)
	}
}

func toolCallResponse(callID string) model.AgentResponse {
	return model.AgentResponse{
		Message: model.Message{
			Role: model.RoleAssistant,
			Content: []model.ContentBlock{{
				Type: model.ContentToolCall,
				ToolCall: &model.ToolCall{
					ID:        callID,
					Name:      "search_runbooks",
					Arguments: json.RawMessage(`{"query":"payment"}`),
				},
			}},
		},
		StopReason: model.StopToolCall,
	}
}

func textResponse(text string) model.AgentResponse {
	return model.AgentResponse{
		Message: model.Message{
			Role: model.RoleAssistant,
			Content: []model.ContentBlock{{
				Type: model.ContentText,
				Text: text,
			}},
		},
		StopReason: model.StopComplete,
	}
}

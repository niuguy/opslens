package investigation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/model"
)

func TestRunnerExecutesReadOnlyToolAndPersistsConversation(t *testing.T) {
	session, initial := runnerFixture()
	runStore := &recordingRunStore{messages: []domain.InvestigationMessage{initial}}
	agent := &scriptedAgent{responses: []model.AgentResponse{
		{
			Message: model.Message{
				Role: model.RoleAssistant,
				Content: []model.ContentBlock{{
					Type: model.ContentToolCall,
					ToolCall: &model.ToolCall{
						ID:        "call_search",
						Name:      "search_runbooks",
						Arguments: json.RawMessage(`{"query":"payment connection refused"}`),
					},
				}},
			},
			StopReason:   model.StopToolCall,
			Usage:        model.TokenUsage{InputTokens: 20, OutputTokens: 5},
			Continuation: json.RawMessage(`{"output":[{"type":"function_call","call_id":"call_search"}]}`),
		},
		{
			Message: model.Message{
				Role: model.RoleAssistant,
				Content: []model.ContentBlock{{
					Type: model.ContentText,
					Text: "Check PAYMENT_SERVICE_ADDR [chunk-1].",
				}},
			},
			StopReason: model.StopComplete,
			Usage:      model.TokenUsage{InputTokens: 30, OutputTokens: 8},
		},
	}}
	tool := &stubAgentTool{
		output: json.RawMessage(`{"results":[{"id":"chunk-1","text":"Check PAYMENT_SERVICE_ADDR"}]}`),
	}
	now := time.Date(2026, 7, 26, 12, 0, 0, 0, time.UTC)
	nextID := 0
	runner := NewRunner(agent, runStore, []AgentTool{tool}, RunnerConfig{
		MaxTurns:     3,
		MaxToolCalls: 2,
		MaxTokens:    500,
		Now:          func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			nextID++
			return fmt.Sprintf("%s-%d", prefix, nextID), nil
		},
	})

	result, err := runner.Run(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "Check PAYMENT_SERVICE_ADDR [chunk-1]." ||
		result.Turns != 2 ||
		result.ToolCalls != 1 ||
		result.Usage != (model.TokenUsage{InputTokens: 50, OutputTokens: 13}) {
		t.Fatalf("unexpected run result: %+v", result)
	}
	if len(agent.requests) != 2 ||
		string(agent.requests[1].Continuation) == "" ||
		agent.requests[1].Messages[len(agent.requests[1].Messages)-1].Role != model.RoleTool {
		t.Fatalf("unexpected agent requests: %+v", agent.requests)
	}
	if len(runStore.messages) != 4 {
		t.Fatalf("unexpected message count: %d", len(runStore.messages))
	}
	for sequence, message := range runStore.messages {
		if message.Sequence != sequence {
			t.Fatalf("message %d has sequence %d", sequence, message.Sequence)
		}
	}
	if runStore.messages[1].Role != domain.SessionMessageAssistant ||
		runStore.messages[2].Role != domain.SessionMessageTool ||
		runStore.messages[3].Role != domain.SessionMessageAssistant {
		t.Fatalf("unexpected roles: %+v", runStore.messages)
	}
	if len(runStore.executions) != 2 ||
		runStore.executions[0].Status != domain.ToolExecutionRunning ||
		runStore.executions[1].Status != domain.ToolExecutionSucceeded ||
		string(runStore.executions[1].Result) != string(tool.output) {
		t.Fatalf("unexpected tool audit: %+v", runStore.executions)
	}
}

func TestRunnerRejectsToolCallsBeyondBound(t *testing.T) {
	session, initial := runnerFixture()
	runStore := &recordingRunStore{messages: []domain.InvestigationMessage{initial}}
	agent := &scriptedAgent{responses: []model.AgentResponse{{
		Message: model.Message{
			Role: model.RoleAssistant,
			Content: []model.ContentBlock{
				{
					Type:     model.ContentToolCall,
					ToolCall: &model.ToolCall{ID: "one", Name: "search_runbooks", Arguments: json.RawMessage(`{"query":"one"}`)},
				},
				{
					Type:     model.ContentToolCall,
					ToolCall: &model.ToolCall{ID: "two", Name: "search_runbooks", Arguments: json.RawMessage(`{"query":"two"}`)},
				},
			},
		},
		StopReason: model.StopToolCall,
	}}}
	runner := NewRunner(agent, runStore, []AgentTool{&stubAgentTool{}}, RunnerConfig{
		MaxTurns:     2,
		MaxToolCalls: 1,
		MaxTokens:    500,
		Now:          time.Now,
		NewRecordID:  sequentialRecordID(),
	})

	_, err := runner.Run(t.Context(), session)
	if err == nil ||
		!strings.Contains(err.Error(), "1 tool-call limit") ||
		!strings.Contains(err.Error(), "narrower follow-up") {
		t.Fatalf("expected tool-call limit error, got %v", err)
	}
	if len(runStore.executions) != 0 {
		t.Fatalf("tools executed after limit: %+v", runStore.executions)
	}
}

func TestRunnerRejectsOversizedDurableHistory(t *testing.T) {
	session, initial := runnerFixture()
	initial.Content[0].Text = strings.Repeat("x", 256)
	runStore := &recordingRunStore{messages: []domain.InvestigationMessage{initial}}
	agent := &scriptedAgent{}
	runner := NewRunner(agent, runStore, []AgentTool{&stubAgentTool{}}, RunnerConfig{
		MaxTurns:        2,
		MaxToolCalls:    1,
		MaxTokens:       500,
		MaxHistoryBytes: 100,
		Now:             time.Now,
		NewRecordID:     sequentialRecordID(),
	})

	_, err := runner.Run(t.Context(), session)
	if err == nil ||
		!strings.Contains(err.Error(), "100-byte limit") ||
		!strings.Contains(err.Error(), "opslens inv show session-1") {
		t.Fatalf("expected history limit error, got %v", err)
	}
	if len(agent.requests) != 0 {
		t.Fatalf("agent received oversized history: %+v", agent.requests)
	}
}

func TestRunnerExplainsOutputTokenAndTurnLimits(t *testing.T) {
	session, initial := runnerFixture()
	t.Run("output tokens", func(t *testing.T) {
		runStore := &recordingRunStore{
			messages: []domain.InvestigationMessage{initial},
		}
		agent := &scriptedAgent{responses: []model.AgentResponse{{
			Message:    model.Message{Role: model.RoleAssistant},
			StopReason: model.StopLength,
		}}}
		runner := NewRunner(agent, runStore, nil, RunnerConfig{
			MaxTurns:     1,
			MaxToolCalls: 1,
			MaxTokens:    10,
			Now:          time.Now,
			NewRecordID:  sequentialRecordID(),
		})
		_, err := runner.Run(t.Context(), session)
		if err == nil ||
			!strings.Contains(err.Error(), "output-token limit") ||
			!strings.Contains(err.Error(), "narrower question") {
			t.Fatalf("unexpected output-token error: %v", err)
		}
	})
	t.Run("turns", func(t *testing.T) {
		runStore := &recordingRunStore{
			messages: []domain.InvestigationMessage{initial},
		}
		agent := &scriptedAgent{responses: []model.AgentResponse{{
			Message: model.Message{
				Role: model.RoleAssistant,
				Content: []model.ContentBlock{{
					Type: model.ContentToolCall,
					ToolCall: &model.ToolCall{
						ID:        "call-search",
						Name:      "search_runbooks",
						Arguments: json.RawMessage(`{"query":"payment"}`),
					},
				}},
			},
			StopReason: model.StopToolCall,
		}}}
		runner := NewRunner(
			agent,
			runStore,
			[]AgentTool{&stubAgentTool{}},
			RunnerConfig{
				MaxTurns:     1,
				MaxToolCalls: 1,
				MaxTokens:    10,
				Now:          time.Now,
				NewRecordID:  sequentialRecordID(),
			},
		)
		_, err := runner.Run(t.Context(), session)
		if err == nil ||
			!strings.Contains(err.Error(), "1-turn limit") ||
			!strings.Contains(err.Error(), "resume the saved session") {
			t.Fatalf("unexpected turn-limit error: %v", err)
		}
	})
}

func runnerFixture() (domain.InvestigationSession, domain.InvestigationMessage) {
	now := time.Date(2026, 7, 26, 11, 0, 0, 0, time.UTC)
	session := domain.InvestigationSession{
		ID:          "session-1",
		WorkspaceID: "workspace-1",
		ProjectID:   "project-1",
		Status:      domain.InvestigationSessionActive,
		Provider:    "test",
		Model:       "test-agent",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	message := domain.InvestigationMessage{
		ID:          "message-0",
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Sequence:    0,
		Role:        domain.SessionMessageUser,
		Content: []domain.SessionContent{{
			Type: domain.SessionContentText,
			Text: "payment connection refused",
		}},
		CreatedAt: now,
	}
	return session, message
}

type recordingRunStore struct {
	messages   []domain.InvestigationMessage
	executions []domain.InvestigationToolExecution
}

func (s *recordingRunStore) InvestigationMessages(
	context.Context,
	string,
	string,
	string,
) ([]domain.InvestigationMessage, error) {
	return append([]domain.InvestigationMessage(nil), s.messages...), nil
}

func (s *recordingRunStore) PutInvestigationMessage(
	_ context.Context,
	message domain.InvestigationMessage,
) error {
	s.messages = append(s.messages, message)
	return nil
}

func (s *recordingRunStore) PutInvestigationToolExecution(
	_ context.Context,
	execution domain.InvestigationToolExecution,
) error {
	s.executions = append(s.executions, execution)
	return nil
}

type scriptedAgent struct {
	requests  []model.AgentRequest
	responses []model.AgentResponse
}

func (a *scriptedAgent) Descriptor() model.ModelDescriptor {
	return model.ModelDescriptor{Provider: "test", Model: "test-agent"}
}

func (a *scriptedAgent) Turn(
	_ context.Context,
	request model.AgentRequest,
) (model.AgentResponse, error) {
	a.requests = append(a.requests, request)
	if len(a.responses) == 0 {
		return model.AgentResponse{}, fmt.Errorf("unexpected agent turn")
	}
	response := a.responses[0]
	a.responses = a.responses[1:]
	return response, nil
}

type stubAgentTool struct {
	output json.RawMessage
	err    error
}

func (t *stubAgentTool) Definition() model.ToolDefinition {
	return model.ToolDefinition{
		Name:        "search_runbooks",
		Description: "Search runbooks.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false}`),
	}
}

func (t *stubAgentTool) SideEffect() domain.ToolSideEffect {
	return domain.ToolSideEffectRead
}

func (t *stubAgentTool) Execute(
	context.Context,
	json.RawMessage,
) (json.RawMessage, error) {
	if t.output == nil && t.err == nil {
		return json.RawMessage(`{"results":[]}`), nil
	}
	return t.output, t.err
}

func sequentialRecordID() RecordIDGenerator {
	next := 0
	return func(prefix string, _ time.Time) (string, error) {
		next++
		return fmt.Sprintf("%s-%d", prefix, next), nil
	}
}

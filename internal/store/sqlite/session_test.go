package sqlite

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestInvestigationSessionRoundTripWithoutIncident(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 14, 0, 0, 0, time.UTC)
	session := domain.InvestigationSession{
		ID:          "session-1",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		Status:      domain.InvestigationSessionActive,
		Title:       "Payment connection refused",
		Provider:    "openai",
		Model:       "test-agent-model",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.CreateInvestigationSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	stored, found, err := s.InvestigationSession(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found || stored != session {
		t.Fatalf("unexpected session: found=%v session=%+v", found, stored)
	}
	if _, found, err := s.InvestigationSession(
		ctx,
		"workspace-b",
		session.ProjectID,
		session.ID,
	); err != nil || found {
		t.Fatalf("session crossed workspace boundary: found=%v err=%v", found, err)
	}

	completedAt := now.Add(10 * time.Minute)
	session.Status = domain.InvestigationSessionCompleted
	session.UpdatedAt = completedAt
	session.CompletedAt = &completedAt
	if err := s.UpdateInvestigationSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	stored, found, err = s.InvestigationSession(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found ||
		stored.Status != domain.InvestigationSessionCompleted ||
		stored.CompletedAt == nil ||
		!stored.CompletedAt.Equal(completedAt) {
		t.Fatalf("unexpected completed session: %+v", stored)
	}
}

func TestInvestigationSessionsPersistAndFilterIncidentLink(t *testing.T) {
	ctx := t.Context()
	store := openMigratedStore(t)
	now := time.Date(2026, 7, 29, 9, 30, 0, 0, time.UTC)
	for _, session := range []domain.InvestigationSession{
		{
			ID:          "session-linked",
			WorkspaceID: "workspace-a",
			ProjectID:   "checkout",
			IncidentID:  "incident-1",
			Status:      domain.InvestigationSessionActive,
			Title:       "Investigate checkout",
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now,
			UpdatedAt:   now,
		},
		{
			ID:          "session-unlinked",
			WorkspaceID: "workspace-a",
			ProjectID:   "checkout",
			Status:      domain.InvestigationSessionActive,
			Title:       "Independent investigation",
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now,
			UpdatedAt:   now,
		},
	} {
		if err := store.CreateInvestigationSession(ctx, session); err != nil {
			t.Fatal(err)
		}
	}
	sessions, err := store.InvestigationSessions(ctx, domain.InvestigationSessionFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		IncidentID:  "incident-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 ||
		sessions[0].ID != "session-linked" ||
		sessions[0].IncidentID != "incident-1" {
		t.Fatalf("unexpected incident sessions: %+v", sessions)
	}
}

func TestInvestigationMessagesToolsAndOutcomes(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 15, 0, 0, 0, time.UTC)
	session := domain.InvestigationSession{
		ID:          "session-1",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		Status:      domain.InvestigationSessionActive,
		Provider:    "openai",
		Model:       "test-agent-model",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.CreateInvestigationSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	messages := []domain.InvestigationMessage{
		{
			ID:          "message-2",
			WorkspaceID: session.WorkspaceID,
			ProjectID:   session.ProjectID,
			SessionID:   session.ID,
			Sequence:    2,
			Role:        domain.SessionMessageTool,
			Content: []domain.SessionContent{{
				Type:       domain.SessionContentToolResult,
				ToolCallID: "call-1",
				Payload:    json.RawMessage(`{"matches":2}`),
			}},
			CreatedAt: now.Add(2 * time.Second),
		},
		{
			ID:          "message-1",
			WorkspaceID: session.WorkspaceID,
			ProjectID:   session.ProjectID,
			SessionID:   session.ID,
			Sequence:    1,
			Role:        domain.SessionMessageAssistant,
			Content: []domain.SessionContent{{
				Type:       domain.SessionContentToolCall,
				ToolCallID: "call-1",
				ToolName:   "search_history",
				Payload:    json.RawMessage(`{"query":"connection refused"}`),
			}},
			CreatedAt: now.Add(time.Second),
		},
		{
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
		},
	}
	for _, message := range messages {
		if err := s.PutInvestigationMessage(ctx, message); err != nil {
			t.Fatal(err)
		}
	}
	storedMessages, err := s.InvestigationMessages(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(storedMessages) != 3 ||
		storedMessages[0].Sequence != 0 ||
		storedMessages[1].Content[0].ToolName != "search_history" ||
		string(storedMessages[2].Content[0].Payload) != `{"matches":2}` {
		t.Fatalf("unexpected messages: %+v", storedMessages)
	}

	execution := domain.InvestigationToolExecution{
		ID:            "execution-1",
		WorkspaceID:   session.WorkspaceID,
		ProjectID:     session.ProjectID,
		SessionID:     session.ID,
		RunID:         "message-0",
		ToolCallID:    "call-1",
		ToolName:      "search_history",
		SideEffect:    domain.ToolSideEffectRead,
		Authorization: domain.ToolAuthorizationNotRequired,
		Status:        domain.ToolExecutionRunning,
		Arguments:     json.RawMessage(`{"query":"connection refused"}`),
		StartedAt:     now.Add(time.Second),
	}
	if err := s.PutInvestigationToolExecution(ctx, execution); err != nil {
		t.Fatal(err)
	}
	completedAt := now.Add(1500 * time.Millisecond)
	execution.Status = domain.ToolExecutionSucceeded
	execution.Result = json.RawMessage(`{"matches":2}`)
	execution.CompletedAt = &completedAt
	if err := s.PutInvestigationToolExecution(ctx, execution); err != nil {
		t.Fatal(err)
	}
	executions, err := s.InvestigationToolExecutions(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(executions) != 1 ||
		executions[0].RunID != "message-0" ||
		executions[0].Status != domain.ToolExecutionSucceeded ||
		executions[0].CompletedAt == nil ||
		string(executions[0].Result) != `{"matches":2}` {
		t.Fatalf("unexpected tool executions: %+v", executions)
	}
	runExecutions, err := s.InvestigationToolExecutionsForRun(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
		"message-0",
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(runExecutions) != 1 || runExecutions[0].ID != execution.ID {
		t.Fatalf("unexpected run-scoped executions: %+v", runExecutions)
	}
	otherRun, err := s.InvestigationToolExecutionsForRun(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
		"message-other",
	)
	if err != nil || len(otherRun) != 0 {
		t.Fatalf("run-scoped executions leaked: %+v err=%v", otherRun, err)
	}

	outcomes := []domain.InvestigationOutcome{
		{
			WorkspaceID: session.WorkspaceID,
			ProjectID:   session.ProjectID,
			SessionID:   session.ID,
			Kind:        domain.InvestigationOutcomeIncident,
			OutcomeID:   "incident-1",
			CreatedAt:   now.Add(3 * time.Minute),
		},
		{
			WorkspaceID:    session.WorkspaceID,
			ProjectID:      session.ProjectID,
			SessionID:      session.ID,
			Kind:           domain.InvestigationOutcomeRemediationIssue,
			OutcomeID:      "issue-1",
			IssueKind:      "bug",
			TargetProvider: "github",
			ExternalID:     "123",
			URL:            "https://example.test/issues/123",
			CreatedAt:      now.Add(4 * time.Minute),
		},
	}
	for _, outcome := range outcomes {
		if err := s.PutInvestigationOutcome(ctx, outcome); err != nil {
			t.Fatal(err)
		}
	}
	storedOutcomes, err := s.InvestigationOutcomes(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(storedOutcomes) != 2 ||
		storedOutcomes[0].Kind != domain.InvestigationOutcomeIncident ||
		storedOutcomes[1].IssueKind != "bug" ||
		storedOutcomes[1].TargetProvider != "github" {
		t.Fatalf("unexpected outcomes: %+v", storedOutcomes)
	}
	issueSessions, err := s.InvestigationSessionsForOutcome(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		domain.InvestigationOutcomeRemediationIssue,
		"issue-1",
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(issueSessions) != 1 || issueSessions[0].ID != session.ID {
		t.Fatalf("unexpected issue investigation sessions: %+v", issueSessions)
	}
}

func TestAppendInvestigationUserMessageAssignsSequenceAndRefreshesSession(t *testing.T) {
	ctx := t.Context()
	s := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 15, 0, 0, 0, time.UTC)
	session := domain.InvestigationSession{
		ID:          "session-follow-up",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		Status:      domain.InvestigationSessionActive,
		Provider:    "openai",
		Model:       "test-agent-model",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	initial := domain.InvestigationMessage{
		ID:          "message-initial",
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Role:        domain.SessionMessageUser,
		Content: []domain.SessionContent{{
			Type: domain.SessionContentText,
			Text: "payment connection refused",
		}},
		CreatedAt: now,
	}
	if err := s.StartInvestigationSession(ctx, session, initial); err != nil {
		t.Fatal(err)
	}
	followUpAt := now.Add(time.Minute)
	followUp := domain.InvestigationMessage{
		ID:          "message-follow-up",
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Role:        domain.SessionMessageUser,
		Content: []domain.SessionContent{{
			Type: domain.SessionContentText,
			Text: "Could DNS be involved?",
		}},
		CreatedAt: followUpAt,
	}
	updated, appended, err := s.AppendInvestigationUserMessage(ctx, followUp)
	if err != nil {
		t.Fatal(err)
	}
	if appended.Sequence != 1 || !updated.UpdatedAt.Equal(followUpAt) {
		t.Fatalf("unexpected append: session=%+v message=%+v", updated, appended)
	}
	messages, err := s.InvestigationMessages(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 ||
		messages[1].ID != followUp.ID ||
		messages[1].Sequence != 1 {
		t.Fatalf("unexpected stored follow-up: %+v", messages)
	}
	stored, found, err := s.InvestigationSession(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found || !stored.UpdatedAt.Equal(followUpAt) {
		t.Fatalf("session was not refreshed: %+v", stored)
	}
}

func TestInvestigationSessionsFiltersAndOrdersLatestUpdate(t *testing.T) {
	ctx := t.Context()
	store := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 22, 0, 0, 0, time.UTC)
	sessions := []domain.InvestigationSession{
		{
			ID:          "session-older-active",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.InvestigationSessionActive,
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now.Add(-2 * time.Hour),
			UpdatedAt:   now.Add(-time.Hour),
		},
		{
			ID:          "session-latest-active",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.InvestigationSessionActive,
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now.Add(-90 * time.Minute),
			UpdatedAt:   now.Add(-time.Minute),
		},
		{
			ID:          "session-completed",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.InvestigationSessionCompleted,
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now.Add(-3 * time.Hour),
			UpdatedAt:   now,
			CompletedAt: &now,
		},
	}
	for _, session := range sessions {
		if err := store.CreateInvestigationSession(ctx, session); err != nil {
			t.Fatal(err)
		}
	}
	active, err := store.InvestigationSessions(
		ctx,
		domain.InvestigationSessionFilter{
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.InvestigationSessionActive,
			Limit:       1,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].ID != "session-latest-active" {
		t.Fatalf("unexpected latest active session: %+v", active)
	}
	all, err := store.InvestigationSessions(
		ctx,
		domain.InvestigationSessionFilter{
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Limit:       3,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 ||
		all[0].ID != "session-completed" ||
		all[1].ID != "session-latest-active" {
		t.Fatalf("unexpected session ordering: %+v", all)
	}
}

func TestInvestigationChildrenRequireSessionAndValidIssueKind(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 16, 0, 0, 0, time.UTC)
	message := domain.InvestigationMessage{
		ID:          "message-1",
		WorkspaceID: "workspace",
		ProjectID:   "project",
		SessionID:   "missing",
		Role:        domain.SessionMessageUser,
		Content:     []domain.SessionContent{{Type: domain.SessionContentText, Text: "error"}},
		CreatedAt:   now,
	}
	if err := s.PutInvestigationMessage(ctx, message); err == nil {
		t.Fatal("expected missing session message rejection")
	}

	session := domain.InvestigationSession{
		ID:          "session-1",
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Status:      domain.InvestigationSessionActive,
		Provider:    "openai",
		Model:       "agent-model",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.CreateInvestigationSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	outcome := domain.InvestigationOutcome{
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Kind:        domain.InvestigationOutcomeRemediationIssue,
		OutcomeID:   "issue-1",
		CreatedAt:   now,
	}
	if err := s.PutInvestigationOutcome(ctx, outcome); err == nil {
		t.Fatal("expected remediation issue kind rejection")
	}
}

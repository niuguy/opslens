package investigationtui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/investigation"
	modelpkg "github.com/niuguy/opslens/internal/model"
)

func TestChatRunsAgentEventsAndReturnsToUserInput(t *testing.T) {
	backend := &stubBackend{}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})
	updated, command := m.submit("payment connection refused")
	m = updated.(model)
	if !m.busy || command == nil {
		t.Fatalf("chat did not start a turn: %+v", m)
	}
	for command != nil {
		message := command()
		updated, command = m.Update(message)
		m = updated.(model)
		if !m.busy {
			break
		}
	}
	if m.busy || m.sessionID != "session-1" || m.status == "" {
		t.Fatalf("chat did not finish the turn: %+v", m)
	}
	content := renderEntries(m.entries, 80)
	for _, expected := range []string{
		"payment connection refused",
		"search_runbooks",
		"succeeded",
		"Check PAYMENT_SERVICE_ADDR",
		"1. Keep this investigation as a session only",
		"4. Record both an incident and a remediation issue",
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("transcript missing %q:\n%s", expected, content)
		}
	}
	if !m.input.Focused() {
		t.Fatal("chat input was not restored after the answer")
	}
	if m.outcome != outcomeChoice {
		t.Fatalf("chat did not enter outcome selection: %+v", m)
	}
}

func TestChatRecordsCombinedOutcomeFromNumberedChoices(t *testing.T) {
	backend := &stubBackend{}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})
	updated, command := m.submit("payment connection refused")
	m = updated.(model)
	for command != nil {
		message := command()
		updated, command = m.Update(message)
		m = updated.(model)
		if !m.busy {
			break
		}
	}

	updated, command = m.submit("4")
	m = updated.(model)
	if command != nil || m.outcome != outcomeIssueKind || !m.withIncident {
		t.Fatalf("combined choice did not request an issue kind: %+v", m)
	}
	if !strings.Contains(renderEntries(m.entries, 80), "1. Bug") {
		t.Fatal("issue-kind menu was not rendered")
	}

	updated, command = m.submit("1")
	m = updated.(model)
	if command == nil || !m.busy {
		t.Fatalf("issue-kind choice did not start resolution: %+v", m)
	}
	updated, command = m.Update(command())
	m = updated.(model)
	if command != nil || m.busy || m.outcome != outcomeResolved || m.resolution == nil {
		t.Fatalf("resolution did not complete: %+v", m)
	}
	if !backend.resolutionRequest.RecordIncident ||
		backend.resolutionRequest.IssueKind != domain.RemediationIssueBug {
		t.Fatalf("unexpected resolution request: %+v", backend.resolutionRequest)
	}
	content := renderEntries(m.entries, 80)
	if !strings.Contains(content, "Incident: incident-1") ||
		!strings.Contains(content, "Remediation issue: issue-1 (bug)") {
		t.Fatalf("resolution summary missing outcomes:\n%s", content)
	}
}

func TestChatExitCommandQuitsWithoutCallingBackend(t *testing.T) {
	backend := &stubBackend{}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})
	updated, command := m.submit("/exit")
	if command == nil {
		t.Fatal("exit did not return a command")
	}
	message := command()
	if _, ok := message.(tea.QuitMsg); !ok {
		t.Fatalf("exit returned %T, want tea.QuitMsg", message)
	}
	if updated.(model).busy || backend.submits != 0 {
		t.Fatalf("exit started a backend turn: %+v", updated)
	}
}

func TestChatCtrlCCancelsCurrentRunAndKeepsSession(t *testing.T) {
	backend := &blockingBackend{}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})
	updated, command := m.submit("payment connection refused")
	m = updated.(model)

	updated, command = m.Update(command())
	m = updated.(model)
	if command == nil {
		t.Fatal("chat did not wait for the investigation stream")
	}

	updated, command = m.Update(command())
	m = updated.(model)
	if m.status != "Reasoning · turn 1/6" || command == nil {
		t.Fatalf("chat did not receive the reasoning event: %+v", m)
	}
	waitForCompletion := command

	updated, cancelCommand := m.Update(tea.KeyPressMsg(tea.Key{
		Code: 'c',
		Mod:  tea.ModCtrl,
	}))
	m = updated.(model)
	if cancelCommand != nil || m.status != "Cancelling current investigation…" {
		t.Fatalf("ctrl+c did not cancel the active turn: %+v", m)
	}

	updated, command = m.Update(waitForCompletion())
	m = updated.(model)
	if command != nil {
		t.Fatal("cancelled turn unexpectedly returned another command")
	}
	if m.busy || m.sessionID != "session-cancelled" {
		t.Fatalf("cancelled turn did not preserve its session: %+v", m)
	}
	if m.status != "Investigation cancelled; the session is saved" {
		t.Fatalf("unexpected cancellation status %q", m.status)
	}
	if !m.input.Focused() {
		t.Fatal("chat input was not restored after cancellation")
	}
}

type stubBackend struct {
	submits           int
	resolutionRequest investigation.ResolutionRequest
}

func (b *stubBackend) Submit(
	_ context.Context,
	_ string,
	raw string,
	_ string,
	events investigation.AgentEventSink,
) (investigation.ConversationTurn, error) {
	b.submits++
	if events != nil {
		events(investigation.AgentEvent{
			Type:     investigation.AgentEventTurnStarted,
			RunID:    "message-1",
			Turn:     1,
			MaxTurns: 6,
		})
		events(investigation.AgentEvent{
			Type:       investigation.AgentEventToolStarted,
			RunID:      "message-1",
			ToolCallID: "call-1",
			ToolName:   "search_runbooks",
			Status:     domain.ToolExecutionRunning,
		})
		events(investigation.AgentEvent{
			Type:       investigation.AgentEventToolFinished,
			RunID:      "message-1",
			ToolCallID: "call-1",
			ToolName:   "search_runbooks",
			Status:     domain.ToolExecutionSucceeded,
		})
	}
	now := time.Now()
	return investigation.ConversationTurn{
		SessionInputResult: investigation.SessionInputResult{
			Session: domain.InvestigationSession{
				ID:        "session-1",
				Status:    domain.InvestigationSessionActive,
				Title:     "Payment failure",
				CreatedAt: now,
				UpdatedAt: now,
			},
			Intake: investigation.Intake{Text: raw},
		},
		Run: investigation.RunResult{
			RunID:      "message-1",
			Text:       "Check PAYMENT_SERVICE_ADDR [runbook-1].",
			StopReason: modelpkg.StopComplete,
			Turns:      2,
			ToolCalls:  1,
		},
	}, nil
}

func (b *stubBackend) History(
	context.Context,
	string,
) (investigation.ConversationHistory, error) {
	return investigation.ConversationHistory{}, nil
}

func (b *stubBackend) Resolve(
	_ context.Context,
	request investigation.ResolutionRequest,
) (investigation.ResolutionResult, error) {
	b.resolutionRequest = request
	now := time.Now()
	result := investigation.ResolutionResult{Session: domain.InvestigationSession{
		ID:        request.SessionID,
		Status:    domain.InvestigationSessionCompleted,
		UpdatedAt: now,
	}}
	if request.RecordIncident {
		result.Incident = &domain.Incident{ID: "incident-1", Title: "Payment failure"}
	}
	if request.IssueKind != "" {
		result.Issue = &domain.RemediationIssue{
			ID:    "issue-1",
			Kind:  request.IssueKind,
			Title: "Payment failure",
		}
	}
	return result, nil
}

type blockingBackend struct{}

func (*blockingBackend) Submit(
	ctx context.Context,
	_ string,
	raw string,
	_ string,
	events investigation.AgentEventSink,
) (investigation.ConversationTurn, error) {
	events(investigation.AgentEvent{
		Type:     investigation.AgentEventTurnStarted,
		RunID:    "message-cancelled",
		Turn:     1,
		MaxTurns: 6,
	})
	<-ctx.Done()
	now := time.Now()
	return investigation.ConversationTurn{
		SessionInputResult: investigation.SessionInputResult{
			Session: domain.InvestigationSession{
				ID:        "session-cancelled",
				Status:    domain.InvestigationSessionActive,
				Title:     "Cancelled investigation",
				CreatedAt: now,
				UpdatedAt: now,
			},
			Intake: investigation.Intake{Text: raw},
		},
	}, ctx.Err()
}

func (*blockingBackend) History(
	context.Context,
	string,
) (investigation.ConversationHistory, error) {
	return investigation.ConversationHistory{}, nil
}

func (*blockingBackend) Resolve(
	context.Context,
	investigation.ResolutionRequest,
) (investigation.ResolutionResult, error) {
	return investigation.ResolutionResult{}, nil
}

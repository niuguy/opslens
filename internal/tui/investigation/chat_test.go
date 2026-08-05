package investigationtui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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

func TestChatSlashShowsCommandPaletteAndCompletesSelection(t *testing.T) {
	m := newModel(t.Context(), &stubBackend{}, Config{}, investigation.ConversationHistory{})
	m.input.SetValue("/")
	m.resize()
	view := m.View().Content
	for _, command := range chatCommandSpecs {
		if !strings.Contains(view, command.usage) {
			t.Fatalf("command palette missing %q:\n%s", command.usage, view)
		}
	}
	palette := m.commandPaletteView()
	if height := lipgloss.Height(palette); height != len(chatCommandSpecs) {
		t.Fatalf("command palette height = %d, want one row per %d commands", height, len(chatCommandSpecs))
	}
	for _, line := range strings.Split(palette, "\n") {
		if width := lipgloss.Width(line); width > m.width-4 {
			t.Fatalf("command row folded beyond terminal width: width=%d line=%q", width, line)
		}
	}
	m.width = 32
	narrowPalette := m.commandPaletteView()
	if height := lipgloss.Height(narrowPalette); height != len(chatCommandSpecs) {
		t.Fatalf("narrow command palette folded to %d rows", height)
	}
	for _, line := range strings.Split(narrowPalette, "\n") {
		if width := lipgloss.Width(line); width > m.width-4 {
			t.Fatalf("narrow command row exceeds terminal width: width=%d line=%q", width, line)
		}
	}
	m.width = 80

	updated, command := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	m = updated.(model)
	if command != nil || m.commandChoice != 1 {
		t.Fatalf("down did not select the next command: %+v", m)
	}
	updated, command = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	m = updated.(model)
	if command != nil || m.input.Value() != "/resume " {
		t.Fatalf("tab completion = %q, command=%v", m.input.Value(), command)
	}
}

func TestChatEnterCompletesPartialSlashCommandBeforeRunningIt(t *testing.T) {
	backend := &stubBackend{}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})
	m.input.SetValue("/do")
	m.resize()

	updated, command := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	m = updated.(model)
	if command != nil || m.input.Value() != "/doctor" || backend.submits != 0 {
		t.Fatalf("partial command was not completed safely: %+v", m)
	}
}

func TestChatSessionCommandsListResumeAndStartNew(t *testing.T) {
	now := time.Now()
	backend := &stubBackend{history: investigation.ConversationHistory{
		Session: domain.InvestigationSession{
			ID:        "session-previous",
			Status:    domain.InvestigationSessionActive,
			Title:     "Previous checkout failure",
			CreatedAt: now,
			UpdatedAt: now,
		},
		Messages: []domain.InvestigationMessage{{
			Role: domain.SessionMessageUser,
			Content: []domain.SessionContent{{
				Type: domain.SessionContentText,
				Text: "checkout is unavailable",
			}},
		}},
	}}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})

	updated, command := m.submit("/sessions")
	m = updated.(model)
	if command == nil || !m.busy {
		t.Fatal("/sessions did not load asynchronously")
	}
	updated, command = m.Update(command())
	m = updated.(model)
	if command != nil || m.busy ||
		!strings.Contains(renderEntries(m.entries, 80), "session-previous") {
		t.Fatalf("/sessions did not render recent sessions: %+v", m)
	}

	updated, command = m.submit("/resume latest")
	m = updated.(model)
	if command == nil || !m.busy {
		t.Fatal("/resume did not load asynchronously")
	}
	updated, command = m.Update(command())
	m = updated.(model)
	if command != nil || m.sessionID != "session-previous" ||
		!strings.Contains(renderEntries(m.entries, 80), "checkout is unavailable") {
		t.Fatalf("/resume did not replace the active transcript: %+v", m)
	}

	updated, command = m.submit("/new")
	m = updated.(model)
	if command != nil || m.sessionID != "" || m.title != "" || m.outcome != outcomeNone {
		t.Fatalf("/new did not reset the chat: %+v", m)
	}
}

func TestChatEscapedSlashIsSentToAgent(t *testing.T) {
	backend := &stubBackend{}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})
	updated, command := m.submit("//healthz is failing")
	m = updated.(model)
	if command == nil || !m.busy {
		t.Fatalf("escaped slash did not start an agent turn: %+v", m)
	}
	for command != nil {
		message := command()
		updated, command = m.Update(message)
		m = updated.(model)
		if !m.busy {
			break
		}
	}
	if !strings.Contains(renderEntries(m.entries, 80), "/healthz is failing") {
		t.Fatal("escaped slash was not preserved as user input")
	}
}

func TestChatLocalCommandDoesNotStartAgentTurn(t *testing.T) {
	backend := &stubBackend{}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})
	updated, command := m.submit("/stats")
	m = updated.(model)
	if command == nil || !m.busy {
		t.Fatal("/stats did not run asynchronously")
	}
	updated, command = m.Update(command())
	m = updated.(model)
	if command != nil || m.busy || backend.submits != 0 {
		t.Fatalf("/stats unexpectedly started an agent turn: %+v", m)
	}
	if !strings.Contains(renderEntries(m.entries, 80), "local command stats") {
		t.Fatal("/stats output was not rendered")
	}
}

func TestChatIngestRequiresNumberedConfirmation(t *testing.T) {
	backend := &stubBackend{}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})
	updated, command := m.submit("/ingest runbooks")
	m = updated.(model)
	if command == nil || !m.busy {
		t.Fatal("/ingest did not preview asynchronously")
	}
	updated, command = m.Update(command())
	m = updated.(model)
	if command != nil || m.busy || m.pendingIngest == nil {
		t.Fatalf("/ingest did not wait for confirmation: %+v", m)
	}
	content := renderEntries(m.entries, 80)
	if !strings.Contains(content, "1. Lexical-only") ||
		!strings.Contains(content, "2. Lexical and embeddings") {
		t.Fatalf("ingestion choices were not rendered:\n%s", content)
	}

	updated, command = m.submit("1")
	m = updated.(model)
	if command == nil || !m.busy {
		t.Fatal("lexical ingestion choice did not execute")
	}
	updated, command = m.Update(command())
	m = updated.(model)
	if command != nil || m.busy || m.pendingIngest != nil {
		t.Fatalf("confirmed ingestion did not complete: %+v", m)
	}
	if len(backend.localRequests) != 2 ||
		backend.localRequests[0].Name != "ingest-preview" ||
		backend.localRequests[1].Name != "ingest-lexical" {
		t.Fatalf("unexpected local command sequence: %+v", backend.localRequests)
	}
}

func TestChatCloseRequiresNumberedConfirmation(t *testing.T) {
	backend := &stubBackend{}
	m := newModel(t.Context(), backend, Config{}, investigation.ConversationHistory{})
	updated, command := m.submit("/close incident incident-1")
	m = updated.(model)
	if command == nil || !m.busy {
		t.Fatal("/close did not prepare asynchronously")
	}
	updated, command = m.Update(command())
	m = updated.(model)
	if command != nil || m.busy || m.pendingAction == nil {
		t.Fatalf("/close did not wait for confirmation: %+v", m)
	}
	if !strings.Contains(renderEntries(m.entries, 80), "1. Confirm close") {
		t.Fatal("close confirmation was not rendered")
	}

	updated, command = m.submit("1")
	m = updated.(model)
	if command == nil || !m.busy {
		t.Fatal("confirmed close did not execute")
	}
	updated, command = m.Update(command())
	m = updated.(model)
	if command != nil || m.busy || m.pendingAction != nil {
		t.Fatalf("confirmed close did not complete: %+v", m)
	}
	if len(backend.localRequests) != 2 ||
		backend.localRequests[0].Name != "close-preview" ||
		backend.localRequests[1].Name != "close-incident" {
		t.Fatalf("unexpected close sequence: %+v", backend.localRequests)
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
	history           investigation.ConversationHistory
	localRequests     []LocalCommandRequest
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
	return b.history, nil
}

func (b *stubBackend) RecentSessions(
	context.Context,
	int,
) ([]domain.InvestigationSession, error) {
	if b.history.Session.ID != "" {
		return []domain.InvestigationSession{b.history.Session}, nil
	}
	return []domain.InvestigationSession{{
		ID:     "session-1",
		Status: domain.InvestigationSessionActive,
		Title:  "Payment failure",
	}}, nil
}

func (b *stubBackend) ExecuteLocal(
	_ context.Context,
	request LocalCommandRequest,
) (string, error) {
	b.localRequests = append(b.localRequests, request)
	return "local command " + request.Name, nil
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

func (*blockingBackend) RecentSessions(
	context.Context,
	int,
) ([]domain.InvestigationSession, error) {
	return nil, nil
}

func (*blockingBackend) ExecuteLocal(
	context.Context,
	LocalCommandRequest,
) (string, error) {
	return "", nil
}

func (*blockingBackend) Resolve(
	context.Context,
	investigation.ResolutionRequest,
) (investigation.ResolutionResult, error) {
	return investigation.ResolutionResult{}, nil
}

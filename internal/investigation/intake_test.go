package investigation

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestNormalizeIntakeRedactsSecretsAndBuildsTitle(t *testing.T) {
	raw := "payment request failed\r\nAuthorization: Bearer abc.def.ghi\r\n" +
		"PASSWORD=hunter2\r\napi_key=sk-example123456789"
	intake, err := NormalizeIntake(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"abc.def.ghi", "hunter2", "sk-example123456789"} {
		if strings.Contains(intake.Text, secret) {
			t.Fatalf("intake retained secret %q: %s", secret, intake.Text)
		}
	}
	if intake.Redactions < 3 {
		t.Fatalf("redactions = %d, want at least 3: %s", intake.Redactions, intake.Text)
	}
	if intake.Title != "payment request failed" {
		t.Fatalf("title = %q", intake.Title)
	}
}

func TestNormalizeIntakeRejectsEmptyAndOversizedInput(t *testing.T) {
	if _, err := NormalizeIntake(" \r\n "); err == nil {
		t.Fatal("expected empty input rejection")
	}
	if _, err := NormalizeIntake(strings.Repeat("x", MaxIntakeBytes+1)); err == nil {
		t.Fatal("expected oversized input rejection")
	}
}

func TestSessionStartServicePersistsRedactedInitialMessage(t *testing.T) {
	now := time.Date(2026, 7, 26, 17, 0, 0, 0, time.UTC)
	store := &recordingSessionStarter{}
	nextID := 0
	service := NewSessionStartService(store, SessionStartConfig{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Provider:    "openai",
		Model:       "agent-model",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			nextID++
			return prefix + "-" + string(rune('0'+nextID)), nil
		},
	})
	result, err := service.Start(
		context.Background(),
		"connection refused password=supersecret",
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 ||
		store.session.ID != "session-1" ||
		store.message.ID != "message-2" ||
		store.message.SessionID != store.session.ID ||
		store.message.Sequence != 0 {
		t.Fatalf("unexpected persisted start: %+v %+v", store.session, store.message)
	}
	if strings.Contains(store.message.Content[0].Text, "supersecret") ||
		result.Intake.Redactions != 1 {
		t.Fatalf("initial message was not redacted: %+v", result)
	}
	if result.Session.Title != "connection refused password= \u003credacted\u003e" {
		t.Fatalf("title = %q", result.Session.Title)
	}
}

func TestSessionStartServiceLinksOnlyActiveExistingIncident(t *testing.T) {
	now := time.Date(2026, 7, 29, 9, 0, 0, 0, time.UTC)
	incident := domain.Incident{
		ID:          "incident-1",
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Status:      domain.IncidentStatusInvestigating,
		Title:       "Checkout unavailable",
		StartedAt:   now.Add(-time.Hour),
		UpdatedAt:   now.Add(-time.Minute),
	}
	store := &recordingSessionStarter{incident: incident, found: true}
	service := NewSessionStartService(store, SessionStartConfig{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Provider:    "openai",
		Model:       "agent-model",
		IncidentID:  incident.ID,
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-1", nil
		},
	})
	result, err := service.Start(t.Context(), "payment connection refused", "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Session.IncidentID != incident.ID ||
		store.session.IncidentID != incident.ID ||
		store.calls != 1 {
		t.Fatalf("unexpected linked session: %+v", result.Session)
	}

	store.calls = 0
	store.incident.Status = domain.IncidentStatusClosed
	if _, err := service.Start(t.Context(), "another symptom", ""); err == nil ||
		!strings.Contains(err.Error(), "only attach to active incidents") ||
		store.calls != 0 {
		t.Fatalf("expected closed incident rejection before persistence, got %v", err)
	}

	store.found = false
	if _, err := service.Start(t.Context(), "another symptom", ""); err == nil ||
		!strings.Contains(err.Error(), "was not found") {
		t.Fatalf("expected missing incident rejection, got %v", err)
	}
}

func TestSessionFollowUpServiceAppendsRedactedMessage(t *testing.T) {
	now := time.Date(2026, 7, 26, 18, 0, 0, 0, time.UTC)
	store := &recordingSessionFollowUp{
		session: domain.InvestigationSession{
			ID:          "session-1",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.InvestigationSessionActive,
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now.Add(-time.Hour),
			UpdatedAt:   now.Add(-time.Hour),
		},
	}
	service := NewSessionFollowUpService(store, SessionFollowUpConfig{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Provider:    "openai",
		Model:       "agent-model",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-follow-up", nil
		},
	})
	result, err := service.Append(
		t.Context(),
		"session-1",
		"Could this be DNS? token=follow-up-secret",
	)
	if err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 ||
		result.Message.Sequence != 4 ||
		result.Message.Role != domain.SessionMessageUser ||
		result.Session.UpdatedAt != now ||
		result.Intake.Redactions != 1 ||
		strings.Contains(result.Message.Content[0].Text, "follow-up-secret") {
		t.Fatalf("unexpected follow-up result: %+v", result)
	}
}

func TestSessionFollowUpServiceRejectsModelMismatch(t *testing.T) {
	now := time.Date(2026, 7, 26, 18, 0, 0, 0, time.UTC)
	store := &recordingSessionFollowUp{
		session: domain.InvestigationSession{
			ID:          "session-1",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.InvestigationSessionActive,
			Provider:    "openai",
			Model:       "original-model",
			CreatedAt:   now,
			UpdatedAt:   now,
		},
	}
	service := NewSessionFollowUpService(store, SessionFollowUpConfig{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Provider:    "openai",
		Model:       "new-model",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-follow-up", nil
		},
	})
	_, err := service.Append(t.Context(), "session-1", "What changed?")
	if err == nil || !strings.Contains(err.Error(), "original-model") || store.calls != 0 {
		t.Fatalf("expected model mismatch before append, got %v", err)
	}
}

type recordingSessionStarter struct {
	incident domain.Incident
	found    bool
	session  domain.InvestigationSession
	message  domain.InvestigationMessage
	calls    int
}

func (s *recordingSessionStarter) Incident(
	context.Context,
	string,
	string,
	string,
) (domain.Incident, bool, error) {
	return s.incident, s.found, nil
}

func (s *recordingSessionStarter) StartInvestigationSession(
	_ context.Context,
	session domain.InvestigationSession,
	message domain.InvestigationMessage,
) error {
	s.calls++
	s.session = session
	s.message = message
	return nil
}

type recordingSessionFollowUp struct {
	session domain.InvestigationSession
	message domain.InvestigationMessage
	calls   int
}

func (s *recordingSessionFollowUp) InvestigationSession(
	context.Context,
	string,
	string,
	string,
) (domain.InvestigationSession, bool, error) {
	return s.session, true, nil
}

func (s *recordingSessionFollowUp) AppendInvestigationUserMessage(
	_ context.Context,
	message domain.InvestigationMessage,
) (domain.InvestigationSession, domain.InvestigationMessage, error) {
	s.calls++
	message.Sequence = 4
	s.message = message
	s.session.UpdatedAt = message.CreatedAt
	return s.session, message, nil
}

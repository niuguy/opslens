package investigation

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestResolutionServiceCreatesIncidentAndSelectedIssueFromFinding(t *testing.T) {
	now := time.Date(2026, 7, 26, 21, 0, 0, 0, time.UTC)
	store := &recordingResolutionStore{
		session: domain.InvestigationSession{
			ID:          "session-1",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.InvestigationSessionActive,
			Title:       "Payment connection refused",
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now.Add(-time.Hour),
			UpdatedAt:   now.Add(-time.Minute),
		},
		messages: []domain.InvestigationMessage{
			{
				Role: domain.SessionMessageUser,
				Content: []domain.SessionContent{{
					Type: domain.SessionContentText,
					Text: "payment connection refused",
				}},
			},
			{
				Role: domain.SessionMessageAssistant,
				Content: []domain.SessionContent{{
					Type: domain.SessionContentText,
					Text: "Inspect PAYMENT_SERVICE_ADDR [evidence-1].",
				}},
			},
		},
	}
	nextID := 0
	service := NewResolutionService(store, ResolutionConfig{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			nextID++
			return fmt.Sprintf("%s-%d", prefix, nextID), nil
		},
	})
	result, err := service.Resolve(t.Context(), ResolutionRequest{
		SessionID:      "session-1",
		RecordIncident: true,
		IssueKind:      domain.RemediationIssueBug,
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 ||
		store.resolution.Incident == nil ||
		store.resolution.Incident.ID != "incident-1" ||
		store.resolution.Incident.Summary != "Inspect PAYMENT_SERVICE_ADDR [evidence-1]." ||
		store.resolution.Issue == nil ||
		store.resolution.Issue.ID != "issue-2" ||
		store.resolution.Issue.Kind != domain.RemediationIssueBug {
		t.Fatalf("unexpected persisted resolution: %+v", store.resolution)
	}
	if result.Session.Status != domain.InvestigationSessionCompleted ||
		result.Incident == nil ||
		result.Issue == nil ||
		len(result.Outcomes) != 2 ||
		len(store.projections) != 2 {
		t.Fatalf("unexpected resolution result: %+v", result)
	}
}

func TestResolutionServiceRequiresExplicitDisposition(t *testing.T) {
	now := time.Date(2026, 7, 26, 21, 0, 0, 0, time.UTC)
	store := &recordingResolutionStore{}
	service := NewResolutionService(store, ResolutionConfig{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-1", nil
		},
	})
	if _, err := service.Resolve(t.Context(), ResolutionRequest{
		SessionID: "session-1",
	}); err == nil {
		t.Fatal("expected missing explicit disposition rejection")
	}
	if _, err := service.Resolve(t.Context(), ResolutionRequest{
		SessionID:      "session-1",
		SessionOnly:    true,
		RecordIncident: true,
	}); err == nil {
		t.Fatal("expected contradictory disposition rejection")
	}
	if store.calls != 0 {
		t.Fatalf("resolution store called without explicit valid choice: %d", store.calls)
	}
}

func TestResolutionServiceCompletesSessionOnlyWithoutOutcome(t *testing.T) {
	now := time.Date(2026, 7, 26, 21, 0, 0, 0, time.UTC)
	store := &recordingResolutionStore{
		session: domain.InvestigationSession{
			ID:          "session-only",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.InvestigationSessionActive,
			Title:       "No durable outcome",
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now.Add(-time.Hour),
			UpdatedAt:   now.Add(-time.Minute),
		},
	}
	service := NewResolutionService(store, ResolutionConfig{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-1", nil
		},
	})
	result, err := service.Resolve(t.Context(), ResolutionRequest{
		SessionID:   "session-only",
		SessionOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 ||
		store.resolution.Incident != nil ||
		store.resolution.Issue != nil ||
		result.Session.Status != domain.InvestigationSessionCompleted ||
		len(result.Outcomes) != 0 ||
		len(store.projections) != 0 {
		t.Fatalf("unexpected session-only resolution: %+v", result)
	}
}

func TestResolutionServiceReusesLinkedExistingIncident(t *testing.T) {
	now := time.Date(2026, 7, 29, 10, 0, 0, 0, time.UTC)
	incident := domain.Incident{
		ID:          "incident-existing",
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Status:      domain.IncidentStatusInvestigating,
		Title:       "Checkout unavailable",
		Summary:     "Payment requests are failing.",
		StartedAt:   now.Add(-time.Hour),
		UpdatedAt:   now.Add(-time.Minute),
	}
	store := &recordingResolutionStore{
		session: domain.InvestigationSession{
			ID:          "session-linked",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			IncidentID:  incident.ID,
			Status:      domain.InvestigationSessionActive,
			Title:       "Investigate checkout",
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now.Add(-30 * time.Minute),
			UpdatedAt:   now.Add(-time.Minute),
		},
		incidents: map[string]domain.Incident{incident.ID: incident},
	}
	service := NewResolutionService(store, ResolutionConfig{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-unexpected", nil
		},
	})
	result, err := service.Resolve(t.Context(), ResolutionRequest{
		SessionID:      store.session.ID,
		RecordIncident: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.resolution.Incident != nil ||
		store.resolution.ExistingIncidentID != incident.ID ||
		result.Incident == nil ||
		result.Incident.ID != incident.ID ||
		result.Session.IncidentID != incident.ID ||
		len(result.Outcomes) != 1 ||
		len(store.projections) != 0 {
		t.Fatalf("unexpected existing-incident resolution: store=%+v result=%+v", store.resolution, result)
	}
}

func TestResolutionServiceAttachesUnlinkedSessionToRequestedExistingIncident(t *testing.T) {
	now := time.Date(2026, 7, 29, 10, 15, 0, 0, time.UTC)
	incident := domain.Incident{
		ID:          "incident-requested",
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Status:      domain.IncidentStatusInvestigating,
		Title:       "Checkout unavailable",
		StartedAt:   now.Add(-time.Hour),
		UpdatedAt:   now.Add(-time.Minute),
	}
	store := &recordingResolutionStore{
		session: domain.InvestigationSession{
			ID:          "session-unlinked",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.InvestigationSessionActive,
			Title:       "Investigate checkout",
			Provider:    "openai",
			Model:       "agent-model",
			CreatedAt:   now.Add(-30 * time.Minute),
			UpdatedAt:   now.Add(-time.Minute),
		},
		incidents: map[string]domain.Incident{incident.ID: incident},
	}
	service := NewResolutionService(store, ResolutionConfig{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-unexpected", nil
		},
	})
	result, err := service.Resolve(t.Context(), ResolutionRequest{
		SessionID:      store.session.ID,
		RecordIncident: true,
		IncidentID:     incident.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.resolution.ExistingIncidentID != incident.ID ||
		store.resolution.Incident != nil ||
		result.Session.IncidentID != incident.ID {
		t.Fatalf("unexpected requested incident attachment: store=%+v result=%+v", store.resolution, result)
	}
}

type recordingResolutionStore struct {
	session     domain.InvestigationSession
	messages    []domain.InvestigationMessage
	incidents   map[string]domain.Incident
	resolution  domain.InvestigationResolution
	projections []domain.EvidenceProjection
	calls       int
}

func (s *recordingResolutionStore) Incident(
	_ context.Context,
	_ string,
	_ string,
	id string,
) (domain.Incident, bool, error) {
	incident, found := s.incidents[id]
	return incident, found, nil
}

func (s *recordingResolutionStore) InvestigationSession(
	context.Context,
	string,
	string,
	string,
) (domain.InvestigationSession, bool, error) {
	return s.session, s.session.ID != "", nil
}

func (s *recordingResolutionStore) InvestigationMessages(
	context.Context,
	string,
	string,
	string,
) ([]domain.InvestigationMessage, error) {
	return s.messages, nil
}

func (s *recordingResolutionStore) ResolveInvestigationSession(
	_ context.Context,
	resolution domain.InvestigationResolution,
) error {
	s.calls++
	s.resolution = resolution
	return nil
}

func (s *recordingResolutionStore) ReplaceEvidenceProjection(
	_ context.Context,
	projection domain.EvidenceProjection,
) error {
	s.projections = append(s.projections, projection)
	return nil
}

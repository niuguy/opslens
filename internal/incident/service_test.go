package incident

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestServiceUpdatesIncidentAndRebuildsHistoryWithNotes(t *testing.T) {
	now := time.Date(2026, 7, 29, 12, 0, 0, 0, time.UTC)
	store := &recordingStore{
		incident: domain.Incident{
			ID:          "incident-1",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.IncidentStatusInvestigating,
			Title:       "Checkout failure",
			StartedAt:   now.Add(-time.Hour),
			UpdatedAt:   now.Add(-time.Minute),
		},
		notes: []domain.IncidentNote{{
			ID:          "note-existing",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			IncidentID:  "incident-1",
			Kind:        domain.IncidentNoteObservation,
			Body:        "Payment connection refusals observed.",
			CreatedAt:   now.Add(-30 * time.Minute),
		}},
	}
	title := "Checkout payment unavailable"
	summary := "Payment requests cannot reach the configured endpoint."
	severity := domain.IncidentSeverityCritical
	services := []string{" shop/checkout ", "shop/payment", "shop/payment"}
	result, err := NewService(store, Config{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
	}).Update(t.Context(), UpdateRequest{
		ID:               "incident-1",
		Title:            &title,
		Summary:          &summary,
		Severity:         &severity,
		AffectedServices: &services,
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.updateCalls != 1 ||
		result.Incident.Title != title ||
		result.Incident.Severity != domain.IncidentSeverityCritical ||
		len(result.Incident.AffectedServices) != 2 ||
		result.Incident.AffectedServices[0] != "shop/checkout" ||
		len(result.Warnings) != 0 {
		t.Fatalf("unexpected update result: %+v", result)
	}
	if len(store.projection.Documents) != 1 {
		t.Fatalf("incident evidence was not rebuilt: %+v", store.projection)
	}
	content := store.projection.Documents[0].Content
	for _, expected := range []string{
		"Severity: critical",
		"Affected service: shop/checkout",
		"Payment connection refusals observed.",
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("incident evidence missing %q:\n%s", expected, content)
		}
	}
}

func TestServiceAppendsTypedNoteAndRefreshesIncidentHistory(t *testing.T) {
	now := time.Date(2026, 7, 29, 12, 30, 0, 0, time.UTC)
	store := &recordingStore{
		incident: domain.Incident{
			ID:          "incident-1",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.IncidentStatusInvestigating,
			Title:       "Checkout failure",
			StartedAt:   now.Add(-time.Hour),
			UpdatedAt:   now.Add(-time.Minute),
		},
	}
	result, err := NewService(store, Config{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-1", nil
		},
	}).AddNote(t.Context(), NoteRequest{
		IncidentID: "incident-1",
		Kind:       domain.IncidentNoteMitigation,
		Body:       "  Rolled back the payment endpoint configuration.  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.noteCalls != 1 ||
		result.Note.ID != "note-1" ||
		result.Note.Kind != domain.IncidentNoteMitigation ||
		result.Note.Body != "Rolled back the payment endpoint configuration." ||
		!result.Incident.UpdatedAt.Equal(now) {
		t.Fatalf("unexpected note result: %+v", result)
	}
	if !strings.Contains(
		store.projection.Documents[0].Content,
		"Note 2026-07-29T12:30:00Z [mitigation]: Rolled back",
	) {
		t.Fatalf("note missing from incident evidence: %+v", store.projection)
	}
}

func TestServiceRejectsClosedIncidentMutation(t *testing.T) {
	now := time.Date(2026, 7, 29, 13, 0, 0, 0, time.UTC)
	store := &recordingStore{
		incident: domain.Incident{
			ID:          "incident-1",
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Status:      domain.IncidentStatusClosed,
			Title:       "Closed incident",
			StartedAt:   now.Add(-time.Hour),
			UpdatedAt:   now,
			ClosedAt:    &now,
		},
	}
	service := NewService(store, Config{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-1", nil
		},
	})
	title := "Must fail"
	if _, err := service.Update(t.Context(), UpdateRequest{
		ID:    "incident-1",
		Title: &title,
	}); err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Fatalf("expected closed update rejection, got %v", err)
	}
	if _, err := service.AddNote(t.Context(), NoteRequest{
		IncidentID: "incident-1",
		Kind:       domain.IncidentNoteAction,
		Body:       "Must fail",
	}); err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Fatalf("expected closed note rejection, got %v", err)
	}
	if store.updateCalls != 0 || store.noteCalls != 0 {
		t.Fatalf("closed incident was mutated: %+v", store)
	}
}

func TestServiceTransitionsIncidentAndRefreshesEvidence(t *testing.T) {
	now := time.Date(2026, 7, 29, 13, 30, 0, 0, time.UTC)
	store := &recordingStore{incident: domain.Incident{
		ID:              "incident-1",
		WorkspaceID:     "workspace",
		ProjectID:       "project",
		Status:          domain.IncidentStatusInvestigating,
		Title:           "Checkout failure",
		StartedAt:       now.Add(-time.Hour),
		UpdatedAt:       now.Add(-time.Minute),
		StatusChangedAt: now.Add(-time.Hour),
	}}
	result, err := NewService(store, Config{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
	}).Transition(t.Context(), TransitionRequest{
		ID:     "incident-1",
		Status: domain.IncidentStatusMitigating,
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.transitionCalls != 1 ||
		result.Incident.Status != domain.IncidentStatusMitigating ||
		!result.Incident.StatusChangedAt.Equal(now) ||
		len(store.projection.Documents) != 1 {
		t.Fatalf("unexpected transition result: %+v", result)
	}
}

func TestServiceCreatesAndAssessesHypothesis(t *testing.T) {
	now := time.Date(2026, 7, 29, 14, 0, 0, 0, time.UTC)
	store := &recordingStore{incident: domain.Incident{
		ID:              "incident-1",
		WorkspaceID:     "workspace",
		ProjectID:       "project",
		Status:          domain.IncidentStatusInvestigating,
		Title:           "Checkout failure",
		StartedAt:       now.Add(-time.Hour),
		UpdatedAt:       now.Add(-time.Minute),
		StatusChangedAt: now.Add(-time.Hour),
	}}
	service := NewService(store, Config{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return now },
		NewRecordID: func(prefix string, _ time.Time) (string, error) {
			return prefix + "-1", nil
		},
	})
	created, err := service.CreateHypothesis(t.Context(), CreateHypothesisRequest{
		IncidentID: "incident-1",
		Claim:      "A bad deployment broke payment routing.",
		Confidence: 0.55,
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.hypothesisCreateCalls != 1 ||
		created.Hypothesis.ID != "hypothesis-1" ||
		created.Hypothesis.Version != 1 ||
		created.Hypothesis.Status != domain.HypothesisStatusCandidate ||
		created.Hypothesis.AuthorType != domain.HypothesisAuthorOperator {
		t.Fatalf("unexpected created hypothesis: %+v", created)
	}
	status := domain.HypothesisStatusValidated
	rationale := "The failing deployment and error onset have matching timestamps."
	confidence := 0.91
	supporting := []domain.EvidenceReference{{
		EvidenceID: "capture-1",
		Kind:       domain.EvidenceKindObservation,
	}}
	updated, err := service.UpdateHypothesis(t.Context(), UpdateHypothesisRequest{
		IncidentID:         "incident-1",
		ID:                 created.Hypothesis.ID,
		Status:             &status,
		Rationale:          &rationale,
		Confidence:         &confidence,
		SupportingEvidence: &supporting,
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.hypothesisUpdateCalls != 1 ||
		updated.Hypothesis.Version != 2 ||
		updated.Hypothesis.Status != domain.HypothesisStatusValidated ||
		len(updated.Hypothesis.SupportingEvidence) != 1 {
		t.Fatalf("unexpected updated hypothesis: %+v", updated)
	}
}

type recordingStore struct {
	incident              domain.Incident
	notes                 []domain.IncidentNote
	projection            domain.EvidenceProjection
	updateCalls           int
	noteCalls             int
	transitionCalls       int
	hypothesisCreateCalls int
	hypothesisUpdateCalls int
	hypothesis            domain.IncidentHypothesis
}

func (s *recordingStore) CreateIncidentHypothesis(
	_ context.Context,
	hypothesis domain.IncidentHypothesis,
) error {
	s.hypothesisCreateCalls++
	s.hypothesis = hypothesis
	return nil
}

func (s *recordingStore) UpdateIncidentHypothesis(
	_ context.Context,
	hypothesis domain.IncidentHypothesis,
) error {
	s.hypothesisUpdateCalls++
	s.hypothesis = hypothesis
	return nil
}

func (s *recordingStore) IncidentHypothesis(
	context.Context,
	string,
	string,
	string,
	string,
) (domain.IncidentHypothesis, bool, error) {
	return s.hypothesis, s.hypothesis.ID != "", nil
}

func (s *recordingStore) TransitionIncident(
	_ context.Context,
	_, _, _ string,
	status domain.IncidentStatus,
	changedAt time.Time,
) (domain.Incident, error) {
	s.transitionCalls++
	s.incident.Status = status
	s.incident.UpdatedAt = changedAt
	s.incident.StatusChangedAt = changedAt
	return s.incident, nil
}

func (s *recordingStore) Incident(
	context.Context,
	string,
	string,
	string,
) (domain.Incident, bool, error) {
	return s.incident, s.incident.ID != "", nil
}

func (s *recordingStore) UpdateIncident(
	_ context.Context,
	incident domain.Incident,
) error {
	s.updateCalls++
	s.incident = incident
	return nil
}

func (s *recordingStore) AddIncidentNote(
	_ context.Context,
	note domain.IncidentNote,
) (domain.Incident, error) {
	s.noteCalls++
	s.notes = append(s.notes, note)
	if note.CreatedAt.After(s.incident.UpdatedAt) {
		s.incident.UpdatedAt = note.CreatedAt
	}
	return s.incident, nil
}

func (s *recordingStore) IncidentNotes(
	context.Context,
	string,
	string,
	string,
) ([]domain.IncidentNote, error) {
	return append([]domain.IncidentNote(nil), s.notes...), nil
}

func (s *recordingStore) ReplaceEvidenceProjection(
	_ context.Context,
	projection domain.EvidenceProjection,
) error {
	s.projection = projection
	return nil
}

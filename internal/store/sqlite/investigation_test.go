package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestIncidentAnswerRoundTripAndScopeIsolation(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 9, 30, 0, 0, time.UTC)
	incident := domain.Incident{
		ID:              "incident-1",
		WorkspaceID:     "workspace-a",
		ProjectID:       "checkout",
		Status:          domain.IncidentStatusInvestigating,
		Title:           "Payment failure",
		StartedAt:       now.Add(-30 * time.Minute),
		UpdatedAt:       now.Add(-30 * time.Minute),
		StatusChangedAt: now.Add(-30 * time.Minute),
	}
	if err := s.CreateIncident(ctx, incident); err != nil {
		t.Fatal(err)
	}
	answer := domain.IncidentAnswer{
		ID:            "answer-1",
		WorkspaceID:   incident.WorkspaceID,
		ProjectID:     incident.ProjectID,
		IncidentID:    incident.ID,
		Question:      "What failed?",
		Answer:        "Payment connectivity failed [1].",
		Provider:      "openai",
		Model:         "test-response-model",
		RetrievalMode: "lexical",
		Evidence: []domain.EvidenceReference{
			{
				EvidenceID:    "evidence:observation:capture-1",
				Kind:          domain.EvidenceKindObservation,
				ServiceKey:    "shop/payment",
				IncidentID:    incident.ID,
				ObservationID: "capture-1",
				Path:          "observation:capture-1",
			},
		},
		ObservationIDs: []string{"capture-1"},
		CreatedAt:      now,
	}
	if err := s.PutIncidentAnswer(ctx, answer); err != nil {
		t.Fatal(err)
	}
	answers, err := s.IncidentAnswers(ctx, domain.IncidentAnswerFilter{
		WorkspaceID: incident.WorkspaceID,
		ProjectID:   incident.ProjectID,
		IncidentID:  incident.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(answers) != 1 ||
		answers[0].ID != answer.ID ||
		answers[0].Provider != answer.Provider ||
		len(answers[0].Evidence) != 1 ||
		answers[0].Evidence[0].ObservationID != "capture-1" ||
		len(answers[0].ObservationIDs) != 1 ||
		!answers[0].CreatedAt.Equal(now) {
		t.Fatalf("unexpected incident answer round trip: %+v", answers)
	}
	otherScope, err := s.IncidentAnswers(ctx, domain.IncidentAnswerFilter{
		WorkspaceID: "workspace-b",
		ProjectID:   incident.ProjectID,
		IncidentID:  incident.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(otherScope) != 0 {
		t.Fatalf("incident answers crossed workspace boundary: %+v", otherScope)
	}

	answer.ID = "answer-missing-incident"
	answer.IncidentID = "missing"
	if err := s.PutIncidentAnswer(ctx, answer); err == nil {
		t.Fatal("expected missing incident answer rejection")
	}
}

package sqlite

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestIncidentHypothesisLifecycleAndEventHistory(t *testing.T) {
	ctx := t.Context()
	store := openMigratedStore(t)
	start := time.Date(2026, 8, 20, 9, 0, 0, 0, time.UTC)
	incident := domain.Incident{
		ID:              "incident-1",
		WorkspaceID:     "workspace",
		ProjectID:       "project",
		Status:          domain.IncidentStatusInvestigating,
		Title:           "Checkout unavailable",
		StartedAt:       start,
		UpdatedAt:       start,
		StatusChangedAt: start,
	}
	if err := store.CreateIncident(ctx, incident); err != nil {
		t.Fatal(err)
	}
	createdAt := start.Add(5 * time.Minute)
	hypothesis := domain.IncidentHypothesis{
		ID:          "hypothesis-1",
		WorkspaceID: incident.WorkspaceID,
		ProjectID:   incident.ProjectID,
		IncidentID:  incident.ID,
		Version:     1,
		Status:      domain.HypothesisStatusCandidate,
		Claim:       "The latest payment deployment introduced the failure.",
		Confidence:  0.55,
		SupportingEvidence: []domain.EvidenceReference{{
			EvidenceID: "capture-1",
			Kind:       domain.EvidenceKindObservation,
		}},
		AuthorType: domain.HypothesisAuthorAgent,
		Author:     "investigation-agent",
		CreatedAt:  createdAt,
		UpdatedAt:  createdAt,
	}
	if err := store.CreateIncidentHypothesis(ctx, hypothesis); err != nil {
		t.Fatal(err)
	}
	got, found, err := store.IncidentHypothesis(
		ctx,
		hypothesis.WorkspaceID,
		hypothesis.ProjectID,
		hypothesis.IncidentID,
		hypothesis.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found || got.ID != hypothesis.ID || got.Version != 1 ||
		len(got.SupportingEvidence) != 1 {
		t.Fatalf("unexpected hypothesis round trip: %+v", got)
	}

	hypothesis.Version = 2
	hypothesis.Status = domain.HypothesisStatusValidated
	hypothesis.Rationale = "The deploy preceded the first matching errors by 30 seconds."
	hypothesis.Confidence = 0.94
	hypothesis.UpdatedAt = createdAt.Add(5 * time.Minute)
	if err := store.UpdateIncidentHypothesis(ctx, hypothesis); err != nil {
		t.Fatal(err)
	}
	hypotheses, err := store.IncidentHypotheses(ctx, domain.IncidentHypothesisFilter{
		WorkspaceID: hypothesis.WorkspaceID,
		ProjectID:   hypothesis.ProjectID,
		IncidentID:  hypothesis.IncidentID,
		Status:      domain.HypothesisStatusValidated,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hypotheses) != 1 || hypotheses[0].Version != 2 || hypotheses[0].Confidence != 0.94 {
		t.Fatalf("unexpected filtered hypotheses: %+v", hypotheses)
	}

	invalid := hypothesis
	invalid.Version = 3
	invalid.Status = domain.HypothesisStatusInvalidated
	invalid.Rationale = "Contradicted by a later trace."
	invalid.ContradictingEvidence = []domain.EvidenceReference{{
		EvidenceID: "trace-2",
		Kind:       domain.EvidenceKindObservation,
	}}
	invalid.UpdatedAt = hypothesis.UpdatedAt.Add(time.Minute)
	if err := store.UpdateIncidentHypothesis(ctx, invalid); err == nil ||
		!strings.Contains(err.Error(), "cannot transition from validated to invalidated") {
		t.Fatalf("expected guarded status transition, got %v", err)
	}

	events, err := store.IncidentEvents(ctx, domain.IncidentEventFilter{
		WorkspaceID: hypothesis.WorkspaceID,
		ProjectID:   hypothesis.ProjectID,
		IncidentID:  hypothesis.IncidentID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 ||
		events[1].Type != domain.IncidentEventHypothesisCreated ||
		events[2].Type != domain.IncidentEventHypothesisUpdated {
		t.Fatalf("unexpected hypothesis events: %+v", events)
	}
	var revision struct {
		Before domain.IncidentHypothesis `json:"before"`
		After  domain.IncidentHypothesis `json:"after"`
	}
	if err := json.Unmarshal(events[2].Payload, &revision); err != nil {
		t.Fatal(err)
	}
	if revision.Before.Version != 1 || revision.After.Version != 2 {
		t.Fatalf("event did not preserve hypothesis revision: %+v", revision)
	}
}

func TestIncidentHypothesisValidationAndTerminalGuard(t *testing.T) {
	ctx := t.Context()
	store := openMigratedStore(t)
	start := time.Date(2026, 8, 20, 10, 0, 0, 0, time.UTC)
	incident := domain.Incident{
		ID:              "incident-1",
		WorkspaceID:     "workspace",
		ProjectID:       "project",
		Status:          domain.IncidentStatusInvestigating,
		Title:           "Checkout unavailable",
		StartedAt:       start,
		UpdatedAt:       start,
		StatusChangedAt: start,
	}
	if err := store.CreateIncident(ctx, incident); err != nil {
		t.Fatal(err)
	}
	hypothesis := domain.IncidentHypothesis{
		ID:          "hypothesis-1",
		WorkspaceID: incident.WorkspaceID,
		ProjectID:   incident.ProjectID,
		IncidentID:  incident.ID,
		Version:     1,
		Status:      domain.HypothesisStatusValidated,
		Claim:       "A deployment caused the failure.",
		Rationale:   "Timing matches.",
		Confidence:  0.9,
		AuthorType:  domain.HypothesisAuthorOperator,
		CreatedAt:   start.Add(time.Minute),
		UpdatedAt:   start.Add(time.Minute),
	}
	if err := store.CreateIncidentHypothesis(ctx, hypothesis); err == nil ||
		!strings.Contains(err.Error(), "requires supporting evidence") {
		t.Fatalf("expected evidence validation error, got %v", err)
	}
	if _, err := store.TransitionIncident(
		ctx,
		incident.WorkspaceID,
		incident.ProjectID,
		incident.ID,
		domain.IncidentStatusCancelled,
		start.Add(2*time.Minute),
	); err != nil {
		t.Fatal(err)
	}
	hypothesis.Status = domain.HypothesisStatusCandidate
	hypothesis.Rationale = ""
	hypothesis.CreatedAt = start.Add(3 * time.Minute)
	hypothesis.UpdatedAt = hypothesis.CreatedAt
	if err := store.CreateIncidentHypothesis(ctx, hypothesis); err == nil ||
		!strings.Contains(err.Error(), "is cancelled") {
		t.Fatalf("expected terminal incident guard, got %v", err)
	}
}

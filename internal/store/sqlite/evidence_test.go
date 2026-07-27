package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestEvidenceProjectionSearchPruningAndScopeFilters(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	projection := domain.EvidenceProjection{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		OwnerKind:   "catalog_source",
		OwnerID:     "opslens.catalog.json",
		Documents: []domain.SearchEvidence{
			searchEvidence(now, "workspace-a", "checkout", "service-1", domain.EvidenceKindService, "shop/payment", "", "Payment service", "Processes payments."),
			searchEvidence(now, "workspace-a", "checkout", "signal-1", domain.EvidenceKindSignal, "shop/payment", "", "Payment failures", "Metric payment_request_failures_total counts unavailable payments."),
		},
	}
	if err := s.ReplaceEvidenceProjection(ctx, projection); err != nil {
		t.Fatal(err)
	}
	otherScope := projection
	otherScope.Documents = append([]domain.SearchEvidence(nil), projection.Documents...)
	otherScope.WorkspaceID = "workspace-b"
	for index := range otherScope.Documents {
		otherScope.Documents[index].WorkspaceID = "workspace-b"
	}
	if err := s.ReplaceEvidenceProjection(ctx, otherScope); err != nil {
		t.Fatal(err)
	}
	observation := domain.EvidenceProjection{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		OwnerKind:   "observation",
		OwnerID:     "capture-1",
		Documents: []domain.SearchEvidence{
			searchEvidence(now, "workspace-a", "checkout", "observation-1", domain.EvidenceKindObservation, "shop/payment", "incident-1", "Payment incident", "Connection refused appeared 20 times."),
		},
	}
	if err := s.ReplaceEvidenceProjection(ctx, observation); err != nil {
		t.Fatal(err)
	}

	results, err := s.LexicalEvidenceSearch(ctx, "payment failures", domain.EvidenceFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		ServiceKey:  "shop/payment",
		Kind:        domain.EvidenceKindSignal,
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 ||
		results[0].ChunkID != "signal-1" ||
		results[0].EvidenceKind != domain.EvidenceKindSignal ||
		results[0].ServiceKey != "shop/payment" {
		t.Fatalf("unexpected scoped signal search: %+v", results)
	}

	results, err = s.LexicalEvidenceSearch(ctx, "connection refused", domain.EvidenceFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		IncidentID:  "incident-1",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 ||
		results[0].EvidenceKind != domain.EvidenceKindObservation ||
		results[0].IncidentID != "incident-1" {
		t.Fatalf("unexpected incident search: %+v", results)
	}

	projection.Documents = projection.Documents[:1]
	if err := s.ReplaceEvidenceProjection(ctx, projection); err != nil {
		t.Fatal(err)
	}
	results, err = s.LexicalEvidenceSearch(ctx, "payment_request_failures_total", domain.EvidenceFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 0 {
		t.Fatalf("stale projected evidence remained: %+v", results)
	}
	results, err = s.LexicalEvidenceSearch(ctx, "payment_request_failures_total", domain.EvidenceFilter{
		WorkspaceID: "workspace-b",
		ProjectID:   "checkout",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("projection pruning crossed workspace boundary: %+v", results)
	}

	stats, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.SearchEvidence != 4 {
		t.Fatalf("search evidence count = %d, want 4", stats.SearchEvidence)
	}
}

func searchEvidence(
	now time.Time,
	workspaceID string,
	projectID string,
	id string,
	kind domain.EvidenceKind,
	serviceKey string,
	incidentID string,
	title string,
	content string,
) domain.SearchEvidence {
	return domain.SearchEvidence{
		ID:          id,
		WorkspaceID: workspaceID,
		ProjectID:   projectID,
		OwnerKind:   ownerKind(kind),
		OwnerID:     ownerID(kind),
		Kind:        kind,
		ServiceKey:  serviceKey,
		IncidentID:  incidentID,
		Title:       title,
		Content:     content,
		Path:        "source.json",
		StartLine:   1,
		EndLine:     10,
		ContentHash: "hash-" + id,
		UpdatedAt:   now,
	}
}

func ownerKind(kind domain.EvidenceKind) string {
	if kind == domain.EvidenceKindObservation {
		return "observation"
	}
	return "catalog_source"
}

func ownerID(kind domain.EvidenceKind) string {
	if kind == domain.EvidenceKindObservation {
		return "capture-1"
	}
	return "opslens.catalog.json"
}

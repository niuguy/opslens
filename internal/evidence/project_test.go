package evidence

import (
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestCatalogProjectionPreservesScopeFiltersAndSource(t *testing.T) {
	now := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	projection := Catalog(domain.CatalogSnapshot{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		SourcePath:  "opslens.catalog.json",
		Services: []domain.Service{{
			ID:          "service-1",
			WorkspaceID: "workspace-a",
			ProjectID:   "checkout",
			Key:         "shop/payment",
			Namespace:   "shop",
			Name:        "payment",
			DisplayName: "Payment",
			Source:      domain.SourceRef{Path: "opslens.catalog.json", StartLine: 1, EndLine: 20},
			UpdatedAt:   now,
		}},
		Signals: []domain.SignalDefinition{{
			ID:            "signal-1",
			WorkspaceID:   "workspace-a",
			ProjectID:     "checkout",
			ServiceKey:    "shop/payment",
			Kind:          domain.SignalKindMetric,
			Name:          "payment_request_failures_total",
			Description:   "Failed payment requests.",
			Instrument:    "counter",
			Unit:          "requests",
			AttributeKeys: []string{"method", "status"},
			Confidence:    "explicit",
			Source:        domain.SourceRef{Path: "opslens.catalog.json", StartLine: 1, EndLine: 20},
			UpdatedAt:     now,
		}},
		Queries: []domain.QueryDefinition{{
			ID:          "query-1",
			WorkspaceID: "workspace-a",
			ProjectID:   "checkout",
			ServiceKey:  "shop/payment",
			Name:        "payment failure rate",
			Language:    domain.QueryLanguagePromQL,
			Provider:    "prometheus",
			Purpose:     "incident",
			Query:       "sum(rate(payment_request_failures_total[5m]))",
			Description: "Recent payment request failure rate.",
			Source:      domain.SourceRef{Path: "opslens.catalog.json", StartLine: 8, EndLine: 10},
			UpdatedAt:   now,
		}},
	})

	if projection.OwnerKind != OwnerKindCatalogSource ||
		projection.OwnerID != "opslens.catalog.json" ||
		len(projection.Documents) != 3 {
		t.Fatalf("unexpected catalog projection: %+v", projection)
	}
	signal := projection.Documents[1]
	if signal.Kind != domain.EvidenceKindSignal ||
		signal.ServiceKey != "shop/payment" ||
		signal.Path != "opslens.catalog.json" ||
		signal.StartLine != 1 ||
		!strings.Contains(signal.Content, "payment_request_failures_total") ||
		!strings.Contains(signal.Content, "Attributes: method, status") ||
		signal.ContentHash == "" {
		t.Fatalf("unexpected signal evidence: %+v", signal)
	}
	query := projection.Documents[2]
	if query.Kind != domain.EvidenceKindQuery ||
		query.ServiceKey != "shop/payment" ||
		query.Path != "opslens.catalog.json" ||
		query.StartLine != 8 ||
		!strings.Contains(query.Content, "Language: promql") ||
		!strings.Contains(query.Content, "payment_request_failures_total") ||
		query.ContentHash == "" {
		t.Fatalf("unexpected query evidence: %+v", query)
	}
}

func TestObservationProjectionContainsOnlyCompactEvidence(t *testing.T) {
	now := time.Date(2026, 7, 26, 9, 1, 0, 0, time.UTC)
	projection := Observation(domain.ObservationWindow{
		ID:          "capture-1",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		IncidentID:  "incident-1",
		ServiceKey:  "shop/payment",
		Provider:    "jsonl",
		StartTime:   now.Add(-time.Minute),
		EndTime:     now,
		CapturedAt:  now,
		Summary:     "Payment failures increased.",
		SourceQuery: "file=incident.jsonl service=shop/payment",
		RepresentativeLogs: []domain.LogObservation{{
			Name:        "payment_connection_refused",
			Severity:    "ERROR",
			Body:        "payment connection refused",
			Fingerprint: "fingerprint-1",
			Count:       20,
		}},
		MetricSummaries: []domain.MetricSummary{{
			Name:        "payment_request_failures_total",
			Maximum:     22,
			Average:     11,
			SampleCount: 60,
		}},
		TraceReferences: []domain.TraceReference{{
			Name:    "payment.process",
			TraceID: "trace-1",
		}},
	})

	if len(projection.Documents) != 1 {
		t.Fatalf("unexpected observation projection: %+v", projection)
	}
	document := projection.Documents[0]
	if document.Kind != domain.EvidenceKindObservation ||
		document.IncidentID != "incident-1" ||
		document.Path != "observation:capture-1" ||
		!strings.Contains(document.Content, "count=20") ||
		!strings.Contains(document.Content, "samples=60") ||
		!strings.Contains(document.Content, "trace_id=trace-1") {
		t.Fatalf("unexpected observation evidence: %+v", document)
	}
}

func TestIncidentProjectionPreservesLifecycleAndScope(t *testing.T) {
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	closed := start.Add(time.Hour)
	projection := Incident(domain.Incident{
		ID:          "incident-1",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		Status:      domain.IncidentStatusClosed,
		Severity:    domain.IncidentSeverityCritical,
		Title:       "Checkout payment failures",
		Summary:     "Payment recovered after the endpoint was corrected.",
		AffectedServices: []string{
			"shop/checkout",
			"shop/payment",
		},
		StartedAt: start,
		UpdatedAt: closed,
		ClosedAt:  &closed,
	}, domain.IncidentNote{
		ID:          "note-1",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		IncidentID:  "incident-1",
		Kind:        domain.IncidentNoteMitigation,
		Body:        "Rolled back the payment endpoint.",
		CreatedAt:   start.Add(30 * time.Minute),
	})
	if projection.OwnerKind != OwnerKindIncident ||
		projection.OwnerID != "incident-1" ||
		len(projection.Documents) != 1 {
		t.Fatalf("unexpected incident projection: %+v", projection)
	}
	document := projection.Documents[0]
	if document.Kind != domain.EvidenceKindIncident ||
		document.IncidentID != "incident-1" ||
		document.Path != "incident:incident-1" ||
		!strings.Contains(document.Content, "Status: closed") ||
		!strings.Contains(document.Content, "Severity: critical") ||
		!strings.Contains(document.Content, "Affected service: shop/payment") ||
		!strings.Contains(document.Content, "[mitigation]: Rolled back") ||
		!strings.Contains(document.Content, "Payment recovered") {
		t.Fatalf("unexpected incident evidence: %+v", document)
	}
}

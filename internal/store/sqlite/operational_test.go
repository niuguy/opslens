package sqlite

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/store"
)

var _ store.OperationalStore = (*Store)(nil)

func TestReconcileCatalogSourcePrunesOnlyItsPriorRecords(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)

	initial := catalogSnapshot(now, "workspace-a", "checkout", "telemetry.go")
	initial.Signals = append(initial.Signals, domain.SignalDefinition{
		ID:          "checkout/payment/payment-latency",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		ServiceKey:  "shop/payment",
		Kind:        domain.SignalKindMetric,
		Name:        "payment_request_duration_seconds",
		Description: "Duration of payment requests.",
		Instrument:  "histogram",
		Unit:        "seconds",
		Source:      domain.SourceRef{Path: "telemetry.go", StartLine: 20, EndLine: 24},
		ContentHash: "signal-latency-v1",
		UpdatedAt:   now,
	})
	initial.Queries = append(initial.Queries, domain.QueryDefinition{
		ID:          "checkout/payment/payment-errors-logql",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		ServiceKey:  "shop/payment",
		Name:        "payment connection errors",
		Language:    domain.QueryLanguageLogQL,
		Provider:    "loki",
		Purpose:     "incident",
		Query:       `{service_name="payment"} |= "connection refused"`,
		Source:      domain.SourceRef{Path: "telemetry.go", StartLine: 30, EndLine: 34},
		ContentHash: "query-logql-v1",
		UpdatedAt:   now,
	})
	if err := s.ReconcileCatalogSource(ctx, initial); err != nil {
		t.Fatal(err)
	}

	otherScope := catalogSnapshot(now, "workspace-b", "checkout", "telemetry.go")
	if err := s.ReconcileCatalogSource(ctx, otherScope); err != nil {
		t.Fatal(err)
	}

	replacement := catalogSnapshot(now.Add(time.Minute), "workspace-a", "checkout", "telemetry.go")
	replacement.ContentHash = "source-v2"
	replacement.Signals[0].ContentHash = "signal-errors-v2"
	if err := s.ReconcileCatalogSource(ctx, replacement); err != nil {
		t.Fatal(err)
	}

	filter := domain.CatalogFilter{WorkspaceID: "workspace-a", ProjectID: "checkout"}
	services, err := s.Services(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(services) != 1 || services[0].Key != "shop/payment" {
		t.Fatalf("unexpected reconciled services: %+v", services)
	}
	signals, err := s.SignalDefinitions(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 1 || signals[0].Name != "payment_request_failures_total" ||
		signals[0].ContentHash != "signal-errors-v2" {
		t.Fatalf("unexpected reconciled signals: %+v", signals)
	}

	metricSignals, err := s.SignalDefinitions(ctx, domain.CatalogFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		ServiceKey:  "shop/payment",
		Kind:        domain.SignalKindMetric,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(metricSignals) != 1 || metricSignals[0].ID != replacement.Signals[0].ID {
		t.Fatalf("unexpected filtered signals: %+v", metricSignals)
	}
	queries, err := s.QueryDefinitions(ctx, domain.QueryFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		ServiceKey:  "shop/payment",
		Language:    domain.QueryLanguagePromQL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 ||
		queries[0].ID != replacement.Queries[0].ID ||
		queries[0].Query != "sum(rate(payment_request_failures_total[5m]))" {
		t.Fatalf("unexpected reconciled queries: %+v", queries)
	}

	otherSignals, err := s.SignalDefinitions(ctx, domain.CatalogFilter{
		WorkspaceID: "workspace-b",
		ProjectID:   "checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(otherSignals) != 1 {
		t.Fatalf("reconciliation crossed workspace boundary: %+v", otherSignals)
	}
	otherQueries, err := s.QueryDefinitions(ctx, domain.QueryFilter{
		WorkspaceID: "workspace-b",
		ProjectID:   "checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(otherQueries) != 1 {
		t.Fatalf("query reconciliation crossed workspace boundary: %+v", otherQueries)
	}
}

func TestReconcileCatalogSourceIsAtomicOnInvalidReplacement(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	snapshot := catalogSnapshot(now, "workspace-a", "checkout", "telemetry.go")
	if err := s.ReconcileCatalogSource(ctx, snapshot); err != nil {
		t.Fatal(err)
	}

	invalid := catalogSnapshot(now.Add(time.Minute), "workspace-a", "checkout", "telemetry.go")
	invalid.Signals[0].Source.Path = "another.go"
	if err := s.ReconcileCatalogSource(ctx, invalid); err == nil ||
		!strings.Contains(err.Error(), "does not match snapshot source") {
		t.Fatalf("expected source validation error, got %v", err)
	}

	signals, err := s.SignalDefinitions(ctx, domain.CatalogFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(signals) != 1 || signals[0].ContentHash != snapshot.Signals[0].ContentHash {
		t.Fatalf("invalid reconciliation changed prior records: %+v", signals)
	}
	queries, err := s.QueryDefinitions(ctx, domain.QueryFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 || queries[0].ContentHash != snapshot.Queries[0].ContentHash {
		t.Fatalf("invalid reconciliation changed prior query records: %+v", queries)
	}
}

func TestObservationWindowRoundTripAndScopeIsolation(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	expires := start.Add(24 * time.Hour)
	want := domain.ObservationWindow{
		ID:          "capture-1",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		IncidentID:  "incident-1",
		ServiceKey:  "shop/payment",
		Provider:    "prometheus+loki",
		StartTime:   start,
		EndTime:     start.Add(10 * time.Minute),
		CapturedAt:  start.Add(11 * time.Minute),
		Summary:     "Payment failures increased while checkout reported connection errors.",
		SourceQuery: `sum(rate(payment_request_failures_total[5m]))`,
		SourceURL:   "https://observability.example/explore/capture-1",
		Filters: map[string]string{
			"cluster": "production-eu",
			"service": "payment",
		},
		RepresentativeLogs: []domain.LogObservation{{
			Timestamp:   start.Add(2 * time.Minute),
			Name:        "payment_connection_refused",
			Severity:    "ERROR",
			Body:        "payment connection refused",
			Fingerprint: "payment-connection-refused",
			Count:       37,
			Attributes:  map[string]string{"service.name": "payment"},
		}},
		MetricSummaries: []domain.MetricSummary{{
			Name:        "payment_request_failures_total",
			Unit:        "requests",
			Minimum:     0.1,
			Maximum:     22,
			Average:     11,
			P50:         10,
			P95:         21,
			Last:        22,
			SampleCount: 60,
			Labels:      map[string]string{"status": "unavailable"},
		}},
		TraceReferences: []domain.TraceReference{{
			Name:    "payment.process",
			TraceID: "abc123",
			SpanID:  "def456",
			URL:     "https://traces.example/abc123",
			Summary: "checkout call to payment failed",
		}},
		UnmatchedSignals: []string{"legacy_payment_errors"},
		ExpiresAt:        &expires,
	}
	if err := s.PutObservationWindow(ctx, want); err != nil {
		t.Fatal(err)
	}

	got, found, err := s.ObservationWindow(ctx, "workspace-a", "checkout", "capture-1")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("observation window was not found")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("observation round trip mismatch:\n got: %#v\nwant: %#v", got, want)
	}

	if _, found, err := s.ObservationWindow(ctx, "workspace-b", "checkout", "capture-1"); err != nil {
		t.Fatal(err)
	} else if found {
		t.Fatal("observation lookup crossed workspace boundary")
	}
	windows, err := s.ObservationWindows(ctx, domain.ObservationFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		IncidentID:  "incident-1",
		ServiceKey:  "shop/payment",
		Provider:    "prometheus+loki",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(windows) != 1 || !reflect.DeepEqual(windows[0], want) {
		t.Fatalf("unexpected filtered observation windows: %+v", windows)
	}
}

func TestIncidentLifecycleRoundTripAndScopeIsolation(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	want := domain.Incident{
		ID:          "incident-1",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		Status:      domain.IncidentStatusInvestigating,
		Severity:    domain.IncidentSeverityHigh,
		Title:       "Checkout payment failures",
		Summary:     "Customers cannot complete checkout.",
		AffectedServices: []string{
			"shop/checkout",
			"shop/payment",
		},
		StartedAt:       start,
		UpdatedAt:       start,
		StatusChangedAt: start,
	}
	if err := s.CreateIncident(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, found, err := s.Incident(ctx, "workspace-a", "checkout", "incident-1")
	if err != nil {
		t.Fatal(err)
	}
	if !found || !reflect.DeepEqual(got, want) {
		t.Fatalf("incident round trip mismatch: got=%+v want=%+v", got, want)
	}
	if _, found, err := s.Incident(ctx, "workspace-b", "checkout", "incident-1"); err != nil {
		t.Fatal(err)
	} else if found {
		t.Fatal("incident lookup crossed workspace boundary")
	}
	incidents, err := s.Incidents(ctx, domain.IncidentFilter{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		Status:      domain.IncidentStatusInvestigating,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(incidents) != 1 || incidents[0].ID != want.ID {
		t.Fatalf("unexpected incident list: %+v", incidents)
	}

	updatedAt := start.Add(5 * time.Minute)
	want.Title = "Checkout payment endpoint unavailable"
	want.Summary = "Checkout cannot connect to payment."
	want.Severity = domain.IncidentSeverityCritical
	want.AffectedServices = []string{"shop/checkout", "shop/payment", "infra/dns"}
	want.UpdatedAt = updatedAt
	if err := s.UpdateIncident(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, found, err = s.Incident(ctx, "workspace-a", "checkout", "incident-1")
	if err != nil {
		t.Fatal(err)
	}
	if !found || !reflect.DeepEqual(got, want) {
		t.Fatalf("incident update mismatch: got=%+v want=%+v", got, want)
	}

	notes := []domain.IncidentNote{
		{
			ID:          "note-2",
			WorkspaceID: want.WorkspaceID,
			ProjectID:   want.ProjectID,
			IncidentID:  want.ID,
			Kind:        domain.IncidentNoteMitigation,
			Body:        "Rolled back the endpoint configuration.",
			CreatedAt:   start.Add(15 * time.Minute),
		},
		{
			ID:          "note-1",
			WorkspaceID: want.WorkspaceID,
			ProjectID:   want.ProjectID,
			IncidentID:  want.ID,
			Kind:        domain.IncidentNoteObservation,
			Body:        "Payment connection refused.",
			CreatedAt:   start.Add(10 * time.Minute),
		},
	}
	for _, note := range notes {
		if _, err := s.AddIncidentNote(ctx, note); err != nil {
			t.Fatal(err)
		}
	}
	storedNotes, err := s.IncidentNotes(
		ctx,
		want.WorkspaceID,
		want.ProjectID,
		want.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(storedNotes) != 2 ||
		storedNotes[0].ID != "note-1" ||
		storedNotes[1].ID != "note-2" {
		t.Fatalf("incident notes are not chronological: %+v", storedNotes)
	}

	closedAt := start.Add(30 * time.Minute)
	closed, err := s.CloseIncident(
		ctx,
		"workspace-a",
		"checkout",
		"incident-1",
		"Payment endpoint recovered.",
		closedAt,
	)
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != domain.IncidentStatusClosed ||
		closed.Summary != "Payment endpoint recovered." ||
		closed.Severity != domain.IncidentSeverityCritical ||
		len(closed.AffectedServices) != 3 ||
		closed.ClosedAt == nil ||
		!closed.ClosedAt.Equal(closedAt) ||
		!closed.UpdatedAt.Equal(closedAt) {
		t.Fatalf("unexpected closed incident: %+v", closed)
	}
	if _, err := s.CloseIncident(
		ctx,
		"workspace-a",
		"checkout",
		"incident-1",
		"",
		closedAt.Add(time.Minute),
	); err == nil || !strings.Contains(err.Error(), "cannot transition from closed to closed") {
		t.Fatalf("expected already-closed error, got %v", err)
	}
	if _, err := s.AddIncidentNote(ctx, domain.IncidentNote{
		ID:          "note-closed",
		WorkspaceID: want.WorkspaceID,
		ProjectID:   want.ProjectID,
		IncidentID:  want.ID,
		Kind:        domain.IncidentNoteAction,
		Body:        "Must not append.",
		CreatedAt:   closedAt.Add(time.Minute),
	}); err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Fatalf("expected closed-note rejection, got %v", err)
	}
	events, err := s.IncidentEvents(ctx, domain.IncidentEventFilter{
		WorkspaceID: want.WorkspaceID,
		ProjectID:   want.ProjectID,
		IncidentID:  want.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantTypes := []domain.IncidentEventType{
		domain.IncidentEventCreated,
		domain.IncidentEventDetailsUpdated,
		domain.IncidentEventNoteAdded,
		domain.IncidentEventNoteAdded,
		domain.IncidentEventStatusChanged,
		domain.IncidentEventStatusChanged,
	}
	if len(events) != len(wantTypes) {
		t.Fatalf("incident event count = %d, want %d: %+v", len(events), len(wantTypes), events)
	}
	for index, event := range events {
		if event.Sequence != index+1 || event.Type != wantTypes[index] || len(event.Payload) == 0 {
			t.Fatalf("unexpected incident event %d: %+v", index, event)
		}
	}
	otherEvents, err := s.IncidentEvents(ctx, domain.IncidentEventFilter{
		WorkspaceID: "workspace-b",
		ProjectID:   want.ProjectID,
		IncidentID:  want.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(otherEvents) != 0 {
		t.Fatalf("incident events crossed workspace scope: %+v", otherEvents)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE incident_events SET type = 'changed'`); err == nil ||
		!strings.Contains(err.Error(), "append-only") {
		t.Fatalf("expected append-only update rejection, got %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM incident_events`); err == nil ||
		!strings.Contains(err.Error(), "append-only") {
		t.Fatalf("expected append-only delete rejection, got %v", err)
	}
}

func TestPutObservationWindowRejectsUnboundedTimeRange(t *testing.T) {
	ctx := context.Background()
	s := openMigratedStore(t)
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	err := s.PutObservationWindow(ctx, domain.ObservationWindow{
		ID:          "capture-1",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		Provider:    "prometheus",
		StartTime:   start,
		EndTime:     start.Add(-time.Minute),
		CapturedAt:  start,
		Summary:     "Invalid reversed window.",
	})
	if err == nil || !strings.Contains(err.Error(), "cannot precede") {
		t.Fatalf("expected bounded-window validation error, got %v", err)
	}
}

func openMigratedStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func catalogSnapshot(
	now time.Time,
	workspaceID string,
	projectID string,
	sourcePath string,
) domain.CatalogSnapshot {
	return domain.CatalogSnapshot{
		WorkspaceID: workspaceID,
		ProjectID:   projectID,
		SourcePath:  sourcePath,
		ContentHash: "source-v1",
		CapturedAt:  now,
		Services: []domain.Service{{
			ID:          projectID + "/payment",
			WorkspaceID: workspaceID,
			ProjectID:   projectID,
			Key:         "shop/payment",
			Namespace:   "shop",
			Name:        "payment",
			DisplayName: "Payment",
			Source:      domain.SourceRef{Path: sourcePath, StartLine: 1, EndLine: 4},
			ContentHash: "service-v1",
			UpdatedAt:   now,
		}},
		Signals: []domain.SignalDefinition{{
			ID:            projectID + "/payment/payment-errors",
			WorkspaceID:   workspaceID,
			ProjectID:     projectID,
			ServiceKey:    "shop/payment",
			Kind:          domain.SignalKindMetric,
			Name:          "payment_request_failures_total",
			Description:   "Failed payment requests.",
			Instrument:    "counter",
			Unit:          "requests",
			AttributeKeys: []string{"method", "status"},
			Confidence:    "explicit",
			Source:        domain.SourceRef{Path: sourcePath, StartLine: 10, EndLine: 14},
			ContentHash:   "signal-errors-v1",
			UpdatedAt:     now,
		}},
		Queries: []domain.QueryDefinition{{
			ID:          projectID + "/payment/payment-errors-query",
			WorkspaceID: workspaceID,
			ProjectID:   projectID,
			ServiceKey:  "shop/payment",
			Name:        "payment failure rate",
			Language:    domain.QueryLanguagePromQL,
			Provider:    "prometheus",
			Purpose:     "incident",
			Query:       "sum(rate(payment_request_failures_total[5m]))",
			Description: "Recent payment failure rate.",
			Source:      domain.SourceRef{Path: sourcePath, StartLine: 16, EndLine: 18},
			ContentHash: "query-errors-v1",
			UpdatedAt:   now,
		}},
	}
}

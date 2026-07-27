package telemetry

import (
	"reflect"
	"testing"

	"github.com/niuguy/opslens/internal/domain"
)

func TestAlignCatalogFindsCapturedSignalsWithoutDefinitions(t *testing.T) {
	window := domain.ObservationWindow{
		RepresentativeLogs: []domain.LogObservation{
			{Name: "payment_connection_refused"},
			{Name: "unknown_log"},
		},
		MetricSummaries: []domain.MetricSummary{
			{Name: "payment_request_failures_total"},
			{Name: "PaymentFailuresHigh"},
		},
		TraceReferences: []domain.TraceReference{
			{Name: "payment.process"},
		},
	}
	definitions := []domain.SignalDefinition{
		{Kind: domain.SignalKindLog, Name: "payment_connection_refused"},
		{Kind: domain.SignalKindMetric, Name: "payment_request_failures_total"},
		{Kind: domain.SignalKindAlert, Name: "PaymentFailuresHigh"},
		{Kind: domain.SignalKindSpan, Name: "payment.process"},
	}

	AlignCatalog(&window, definitions)

	want := []string{"log:unknown_log"}
	if !reflect.DeepEqual(window.UnmatchedSignals, want) {
		t.Fatalf("unmatched signals = %v, want %v", window.UnmatchedSignals, want)
	}
}

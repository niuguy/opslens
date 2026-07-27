package telemetry

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

type TimeWindow struct {
	Start time.Time
	End   time.Time
}

func (w TimeWindow) Validate() error {
	if w.Start.IsZero() || w.End.IsZero() {
		return fmt.Errorf("telemetry start and end times are required")
	}
	if w.End.Before(w.Start) {
		return fmt.Errorf("telemetry end time cannot precede start time")
	}
	return nil
}

type Filter struct {
	ServiceKey string
}

type Source interface {
	CaptureWindow(context.Context, TimeWindow, Filter) (domain.ObservationWindow, error)
}

// AlignCatalog records the captured signals that have no matching static
// definition. Providers remain storage-independent; callers obtain definitions
// from the configured CatalogStore and align after capture.
func AlignCatalog(window *domain.ObservationWindow, definitions []domain.SignalDefinition) {
	known := make(map[string]struct{}, len(definitions))
	for _, definition := range definitions {
		known[signalKey(definition.Kind, definition.Name)] = struct{}{}
		if definition.Kind == domain.SignalKindAlert {
			// Prometheus evaluates an alert expression as metric series. Treat a
			// result named after its alert definition as catalog-aligned.
			known[signalKey(domain.SignalKindMetric, definition.Name)] = struct{}{}
		}
	}
	captured := make(map[string]struct{})
	for _, log := range window.RepresentativeLogs {
		captured[signalKey(domain.SignalKindLog, log.Name)] = struct{}{}
	}
	for _, metric := range window.MetricSummaries {
		captured[signalKey(domain.SignalKindMetric, metric.Name)] = struct{}{}
	}
	for _, trace := range window.TraceReferences {
		captured[signalKey(domain.SignalKindSpan, trace.Name)] = struct{}{}
	}

	window.UnmatchedSignals = window.UnmatchedSignals[:0]
	for key := range captured {
		if _, exists := known[key]; !exists {
			window.UnmatchedSignals = append(window.UnmatchedSignals, key)
		}
	}
	sort.Strings(window.UnmatchedSignals)
}

func signalKey(kind domain.SignalKind, name string) string {
	return string(kind) + ":" + name
}

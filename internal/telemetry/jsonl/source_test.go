package jsonl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/telemetry"
)

func TestCaptureWindowAggregatesBoundedTelemetry(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "incident.jsonl")
	data := strings.Join([]string{
		`{"timestamp":"2026-07-26T09:00:01Z","serviceKey":"shop/payment","kind":"log","name":"payment_connection_refused","severity":"ERROR","body":"payment connection refused","attributes":{"service.name":"payment"}}`,
		`{"timestamp":"2026-07-26T09:00:02Z","serviceKey":"shop/payment","kind":"log","name":"payment_connection_refused","severity":"ERROR","body":"payment connection refused","attributes":{"service.name":"payment"}}`,
		`{"timestamp":"2026-07-26T09:00:03Z","serviceKey":"shop/payment","kind":"metric","name":"payment_request_failures_total","value":1,"unit":"requests","labels":{"status":"unavailable"}}`,
		`{"timestamp":"2026-07-26T09:00:05Z","serviceKey":"shop/payment","kind":"metric","name":"payment_request_failures_total","value":5,"unit":"requests","labels":{"status":"unavailable"}}`,
		`{"timestamp":"2026-07-26T09:00:04Z","serviceKey":"shop/payment","kind":"metric","name":"payment_request_failures_total","value":9,"unit":"requests","labels":{"status":"unavailable"}}`,
		`{"timestamp":"2026-07-26T09:00:06Z","serviceKey":"shop/payment","kind":"span","name":"payment.process","traceId":"trace-1","spanId":"span-1","url":"https://traces.example/trace-1","summary":"payment processing failed"}`,
		`{"timestamp":"2026-07-26T09:00:07Z","serviceKey":"shop/payment","kind":"span","name":"payment.process","traceId":"trace-1","spanId":"span-1","summary":"duplicate trace reference"}`,
		`{"timestamp":"2026-07-26T08:59:59Z","serviceKey":"shop/payment","kind":"log","name":"before_window","body":"outside the requested window"}`,
		`{"timestamp":"2026-07-26T09:00:05Z","serviceKey":"shop/checkout","kind":"log","name":"other_service","body":"not selected"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	capturedAt := time.Date(2026, 7, 26, 9, 1, 0, 0, time.UTC)
	source := New(root, "incident.jsonl")
	source.now = func() time.Time { return capturedAt }
	window := telemetry.TimeWindow{
		Start: time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 7, 26, 9, 0, 10, 0, time.UTC),
	}

	got, err := source.CaptureWindow(
		context.Background(),
		window,
		telemetry.Filter{ServiceKey: "shop/payment"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == "" ||
		got.Provider != "jsonl" ||
		got.ServiceKey != "shop/payment" ||
		!got.StartTime.Equal(window.Start) ||
		!got.EndTime.Equal(window.End) ||
		!got.CapturedAt.Equal(capturedAt) ||
		!strings.Contains(got.SourceQuery, "file=incident.jsonl") ||
		!strings.Contains(got.Summary, "selected 7 events") {
		t.Fatalf("unexpected observation metadata: %+v", got)
	}
	if len(got.RepresentativeLogs) != 1 {
		t.Fatalf("unexpected representative logs: %+v", got.RepresentativeLogs)
	}
	log := got.RepresentativeLogs[0]
	if log.Name != "payment_connection_refused" ||
		log.Count != 2 ||
		log.Fingerprint == "" ||
		log.Body != "payment connection refused" {
		t.Fatalf("unexpected grouped log: %+v", log)
	}
	if len(got.MetricSummaries) != 1 {
		t.Fatalf("unexpected metric summaries: %+v", got.MetricSummaries)
	}
	metric := got.MetricSummaries[0]
	if metric.Name != "payment_request_failures_total" ||
		metric.Minimum != 1 ||
		metric.Maximum != 9 ||
		metric.Average != 5 ||
		metric.P50 != 5 ||
		metric.P95 != 9 ||
		metric.Last != 5 ||
		metric.SampleCount != 3 {
		t.Fatalf("unexpected metric aggregation: %+v", metric)
	}
	if len(got.TraceReferences) != 1 ||
		got.TraceReferences[0].Name != "payment.process" ||
		got.TraceReferences[0].TraceID != "trace-1" {
		t.Fatalf("unexpected trace references: %+v", got.TraceReferences)
	}

	again, err := source.CaptureWindow(
		context.Background(),
		window,
		telemetry.Filter{ServiceKey: "shop/payment"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != got.ID {
		t.Fatalf("observation ID is not deterministic: first=%q second=%q", got.ID, again.ID)
	}
}

func TestCaptureWindowRejectsInvalidOrEmptyReplay(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{
			name: "unknown field",
			line: `{"timestamp":"2026-07-26T09:00:01Z","serviceKey":"shop/payment","kind":"log","name":"failure","body":"failed","unknown":true}`,
			want: "unknown field",
		},
		{
			name: "unsupported kind",
			line: `{"timestamp":"2026-07-26T09:00:01Z","serviceKey":"shop/payment","kind":"alert","name":"failure"}`,
			want: "unsupported event kind",
		},
		{
			name: "missing metric value",
			line: `{"timestamp":"2026-07-26T09:00:01Z","serviceKey":"shop/payment","kind":"metric","name":"failures"}`,
			want: "metric event value is required",
		},
		{
			name: "no matching events",
			line: `{"timestamp":"2026-07-26T09:00:01Z","serviceKey":"shop/checkout","kind":"log","name":"failure","body":"failed"}`,
			want: "no telemetry events matched",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(
				filepath.Join(root, "incident.jsonl"),
				[]byte(test.line+"\n"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			_, err := New(root, "incident.jsonl").CaptureWindow(
				context.Background(),
				telemetry.TimeWindow{
					Start: time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC),
					End:   time.Date(2026, 7, 26, 9, 1, 0, 0, time.UTC),
				},
				telemetry.Filter{ServiceKey: "shop/payment"},
			)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected error containing %q, got %v", test.want, err)
			}
		})
	}
}

func TestCaptureWindowRejectsSourceOutsideProject(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "incident.jsonl")
	if err := os.WriteFile(outside, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := New(root, outside).CaptureWindow(
		context.Background(),
		telemetry.TimeWindow{Start: time.Now(), End: time.Now().Add(time.Minute)},
		telemetry.Filter{ServiceKey: "shop/payment"},
	)
	if err == nil || !strings.Contains(err.Error(), "inside the project root") {
		t.Fatalf("expected outside-project error, got %v", err)
	}
}

var _ telemetry.Source = (*Source)(nil)

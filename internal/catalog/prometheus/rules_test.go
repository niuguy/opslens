package prometheus

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestLoadRulesExtractsAlertsRecordingRulesAndQueries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "payment.rules.yml")
	data := `groups:
  - name: payment
    interval: 30s
    query_offset: 1m
    limit: 100
    labels:
      team: checkout
    rules:
      - alert: PaymentUnavailable
        expr: rate(payment_request_failures_total[5m]) > 1
        for: 5m
        keep_firing_for: 2m
        labels:
          severity: critical
        annotations:
          summary: Payment requests are failing
          description: Checkout cannot complete payments
      - record: service:payment_failure_rate5m
        expr: |
          sum(rate(payment_request_failures_total[5m]))
        labels:
          status: unavailable
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	modifiedAt := time.Date(2026, 7, 26, 8, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, modifiedAt, modifiedAt); err != nil {
		t.Fatal(err)
	}
	snapshot, err := LoadRules(LoadOptions{
		ProjectRoot: root,
		Path:        "payment.rules.yml",
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		ServiceKey:  "shop/payment",
		CapturedAt:  modifiedAt.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.SourcePath != "payment.rules.yml" ||
		len(snapshot.Signals) != 2 ||
		len(snapshot.Queries) != 2 {
		t.Fatalf("unexpected rule snapshot: %+v", snapshot)
	}
	alert := snapshot.Signals[0]
	if alert.Kind != domain.SignalKindAlert ||
		alert.Name != "PaymentUnavailable" ||
		alert.Severity != "critical" ||
		alert.ServiceKey != "shop/payment" ||
		!strings.Contains(alert.Description, "Checkout cannot complete") ||
		alert.Source.StartLine != 9 ||
		alert.Source.EndLine < alert.Source.StartLine ||
		!alert.UpdatedAt.Equal(modifiedAt) {
		t.Fatalf("unexpected alert signal: %+v", alert)
	}
	recording := snapshot.Signals[1]
	if recording.Kind != domain.SignalKindMetric ||
		recording.Name != "service:payment_failure_rate5m" ||
		recording.Instrument != "recording_rule" {
		t.Fatalf("unexpected recording signal: %+v", recording)
	}
	query := snapshot.Queries[0]
	if query.Language != domain.QueryLanguagePromQL ||
		query.Provider != "prometheus" ||
		query.Purpose != "alert" ||
		!strings.Contains(query.Query, "payment_request_failures_total") ||
		query.Source.Path != snapshot.SourcePath {
		t.Fatalf("unexpected query definition: %+v", query)
	}
}

func TestLoadRulesRejectsUnknownAndAmbiguousRules(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "unknown group field",
			data: "groups:\n  - name: payment\n    unsupported: true\n    rules: []\n",
			want: "unknown field",
		},
		{
			name: "both alert and record",
			data: "groups:\n  - name: payment\n    rules:\n      - alert: Broken\n        record: broken\n        expr: vector(1)\n",
			want: "exactly one",
		},
		{
			name: "missing expression",
			data: "groups:\n  - name: payment\n    rules:\n      - alert: Broken\n",
			want: "expr is required",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "rules.yml")
			if err := os.WriteFile(path, []byte(test.data), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadRules(LoadOptions{
				ProjectRoot: root,
				Path:        path,
				WorkspaceID: "workspace-a",
				ProjectID:   "checkout",
				ServiceKey:  "shop/payment",
			})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected error containing %q, got %v", test.want, err)
			}
		})
	}
}

func TestLoadRulesRejectsPathOutsideProject(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "rules.yml")
	if err := os.WriteFile(outside, []byte("groups: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadRules(LoadOptions{
		ProjectRoot: root,
		Path:        outside,
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		ServiceKey:  "shop/payment",
	})
	if err == nil || !strings.Contains(err.Error(), "inside the project root") {
		t.Fatalf("expected outside-project error, got %v", err)
	}
}

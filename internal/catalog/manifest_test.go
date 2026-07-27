package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestLoadManifestBuildsScopedStableCatalogSnapshot(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "opslens.catalog.json")
	data := `{
  "version": 1,
  "services": [
    {
      "namespace": "shop",
      "name": "payment",
      "displayName": "Payment",
      "signals": [
        {
          "kind": "metric",
          "name": "payment_request_failures_total",
          "description": "Failed payment requests.",
          "instrument": "counter",
          "unit": "requests",
          "attributes": ["status", "method"]
        },
        {
          "kind": "log",
          "name": "payment_connection_refused",
          "template": "payment connection refused: {error}",
          "severity": "ERROR"
        }
      ],
      "queries": [
        {
          "name": "payment failures",
          "language": "promql",
          "provider": "prometheus",
          "purpose": "incident",
          "query": "rate(payment_request_failures_total[5m])",
          "description": "Inspect payment failure rate."
        }
      ]
    }
  ]
}
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	modifiedAt := time.Date(2026, 7, 26, 8, 30, 0, 0, time.UTC)
	if err := os.Chtimes(path, modifiedAt, modifiedAt); err != nil {
		t.Fatal(err)
	}
	capturedAt := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)

	snapshot, err := LoadManifest(LoadOptions{
		ProjectRoot:  root,
		ManifestPath: path,
		WorkspaceID:  "workspace-a",
		ProjectID:    "checkout",
		CapturedAt:   capturedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.WorkspaceID != "workspace-a" ||
		snapshot.ProjectID != "checkout" ||
		snapshot.SourcePath != "opslens.catalog.json" ||
		snapshot.ContentHash == "" ||
		!snapshot.CapturedAt.Equal(capturedAt) {
		t.Fatalf("unexpected snapshot metadata: %+v", snapshot)
	}
	if len(snapshot.Services) != 1 || len(snapshot.Signals) != 2 || len(snapshot.Queries) != 1 {
		t.Fatalf("unexpected catalog size: %+v", snapshot)
	}
	service := snapshot.Services[0]
	if service.ID == "" || service.Key != "shop/payment" ||
		service.Source.Path != snapshot.SourcePath ||
		service.Source.StartLine != 1 ||
		service.Source.EndLine != sourceLineCount([]byte(data)) ||
		!service.UpdatedAt.Equal(modifiedAt) {
		t.Fatalf("unexpected service: %+v", service)
	}
	metric := snapshot.Signals[0]
	if metric.ID == "" ||
		metric.Kind != domain.SignalKindMetric ||
		metric.ServiceKey != service.Key ||
		metric.Confidence != "explicit" ||
		strings.Join(metric.AttributeKeys, ",") != "method,status" {
		t.Fatalf("unexpected metric signal: %+v", metric)
	}
	query := snapshot.Queries[0]
	if query.Language != domain.QueryLanguagePromQL ||
		query.ServiceKey != service.Key ||
		query.Provider != "prometheus" ||
		!strings.Contains(query.Query, "payment_request_failures_total") {
		t.Fatalf("unexpected query definition: %+v", query)
	}

	again, err := LoadManifest(LoadOptions{
		ProjectRoot:  root,
		ManifestPath: "opslens.catalog.json",
		WorkspaceID:  "workspace-a",
		ProjectID:    "checkout",
		CapturedAt:   capturedAt.Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Services[0].ID != service.ID ||
		again.Signals[0].ID != metric.ID ||
		again.Queries[0].ID != query.ID {
		t.Fatalf("manifest identities changed: first=%+v second=%+v", snapshot, again)
	}
}

func TestLoadManifestAllowsEmptyCatalogForPruning(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(root, "opslens.catalog.json"),
		[]byte("{\"version\":1,\"services\":[]}\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	snapshot, err := LoadManifest(LoadOptions{
		ProjectRoot:  root,
		ManifestPath: "opslens.catalog.json",
		WorkspaceID:  "workspace-a",
		ProjectID:    "checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Services) != 0 || len(snapshot.Signals) != 0 || len(snapshot.Queries) != 0 {
		t.Fatalf("empty manifest produced catalog records: %+v", snapshot)
	}
}

func TestLoadManifestRejectsInvalidDefinitions(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		want     string
	}{
		{
			name:     "unknown field",
			manifest: `{"version":1,"unexpected":true,"services":[]}`,
			want:     "unknown field",
		},
		{
			name:     "unsupported version",
			manifest: `{"version":2,"services":[]}`,
			want:     "unsupported version",
		},
		{
			name: "duplicate service",
			manifest: `{"version":1,"services":[
				{"namespace":"shop","name":"payment"},
				{"namespace":"shop","name":"payment"}
			]}`,
			want: "duplicate service",
		},
		{
			name: "invalid signal kind",
			manifest: `{"version":1,"services":[{
				"namespace":"shop","name":"payment",
				"signals":[{"kind":"gauge","name":"payments"}]
			}]}`,
			want: "invalid kind",
		},
		{
			name: "duplicate signal",
			manifest: `{"version":1,"services":[{
				"namespace":"shop","name":"payment",
				"signals":[
					{"kind":"metric","name":"payments"},
					{"kind":"metric","name":"payments"}
				]
			}]}`,
			want: "duplicate signal",
		},
		{
			name: "invalid query language",
			manifest: `{"version":1,"services":[{
				"namespace":"shop","name":"payment",
				"queries":[{"name":"failures","language":"sql","query":"select 1"}]
			}]}`,
			want: "invalid language",
		},
		{
			name: "duplicate query",
			manifest: `{"version":1,"services":[{
				"namespace":"shop","name":"payment",
				"queries":[
					{"name":"failures","language":"promql","query":"vector(1)"},
					{"name":"failures","language":"promql","query":"vector(2)"}
				]
			}]}`,
			want: "duplicate query",
		},
		{
			name:     "trailing value",
			manifest: `{"version":1,"services":[]} {}`,
			want:     "multiple JSON values",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "opslens.catalog.json")
			if err := os.WriteFile(path, []byte(test.manifest), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadManifest(LoadOptions{
				ProjectRoot:  root,
				ManifestPath: path,
				WorkspaceID:  "workspace-a",
				ProjectID:    "checkout",
			})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected error containing %q, got %v", test.want, err)
			}
		})
	}
}

func TestLoadManifestRejectsPathOutsideProject(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "outside.json")
	if err := os.WriteFile(outside, []byte(`{"version":1,"services":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadManifest(LoadOptions{
		ProjectRoot:  root,
		ManifestPath: outside,
		WorkspaceID:  "workspace-a",
		ProjectID:    "checkout",
	})
	if err == nil || !strings.Contains(err.Error(), "inside the project root") {
		t.Fatalf("expected outside-project error, got %v", err)
	}
}

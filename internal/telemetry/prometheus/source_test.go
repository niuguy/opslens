package prometheus

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/telemetry"
)

func TestCaptureWindowAggregatesBoundedPrometheusMatrix(t *testing.T) {
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost ||
			request.URL.Path != "/prometheus/api/v1/query_range" {
			t.Errorf("unexpected request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected authorization: %q", request.Header.Get("Authorization"))
		}
		if err := request.ParseForm(); err != nil {
			t.Error(err)
		}
		if request.Form.Get("query") != "sum(rate(payment_failures_total[5m]))" ||
			request.Form.Get("start") != start.Format(time.RFC3339Nano) ||
			request.Form.Get("end") != start.Add(time.Minute).Format(time.RFC3339Nano) ||
			request.Form.Get("step") != "30" {
			t.Errorf("unexpected query form: %v", request.Form)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{
  "status": "success",
  "warnings": ["partial response from one replica"],
  "data": {
    "resultType": "matrix",
    "result": [
      {
        "metric": {"__name__": "payment_failure_rate", "cluster": "eu", "status": "failed"},
        "values": [[1785056400, "1"], [1785056430, "5"], [1785056460, "3"]]
      },
      {
        "metric": {"cluster": "us"},
        "values": [[1785056400, "2"], [1785056430, "NaN"], [1785056460, "4"]]
      }
    ]
  }
}`)
	}))
	defer server.Close()

	query := domain.QueryDefinition{
		ID:         "query-1",
		ServiceKey: "shop/payment",
		Name:       "payment failure rate",
		Language:   domain.QueryLanguagePromQL,
		Query:      "sum(rate(payment_failures_total[5m]))",
	}
	source := New(server.URL+"/prometheus", "test-token", query, 30*time.Second)
	source.client = server.Client()
	source.now = func() time.Time { return start.Add(2 * time.Minute) }
	window := telemetry.TimeWindow{Start: start, End: start.Add(time.Minute)}

	got, err := source.CaptureWindow(
		context.Background(),
		window,
		telemetry.Filter{ServiceKey: "shop/payment"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != "prometheus" ||
		got.ServiceKey != "shop/payment" ||
		got.SourceQuery != query.Query ||
		got.SourceURL != server.URL+"/prometheus/api/v1/query_range" ||
		got.Filters["queryDefinitionId"] != query.ID ||
		got.Filters["step"] != "30s" ||
		!got.CapturedAt.Equal(start.Add(2*time.Minute)) ||
		len(got.MetricSummaries) != 2 ||
		!strings.Contains(got.Summary, "5 finite samples") ||
		!strings.Contains(got.Summary, "Skipped 1 non-finite") ||
		!strings.Contains(got.Summary, "partial response") {
		t.Fatalf("unexpected observation: %+v", got)
	}
	first := got.MetricSummaries[0]
	if first.Name != "payment failure rate" ||
		first.SampleCount != 2 ||
		first.Minimum != 2 ||
		first.Maximum != 4 ||
		first.Average != 3 ||
		first.P50 != 2 ||
		first.P95 != 4 ||
		first.Last != 4 ||
		first.Labels["cluster"] != "us" {
		t.Fatalf("unexpected fallback-name metric summary: %+v", first)
	}
	second := got.MetricSummaries[1]
	if second.Name != "payment_failure_rate" ||
		second.SampleCount != 3 ||
		second.Minimum != 1 ||
		second.Maximum != 5 ||
		second.Average != 3 ||
		second.P50 != 3 ||
		second.P95 != 5 ||
		second.Last != 3 ||
		second.Labels["__name__"] != "" {
		t.Fatalf("unexpected named metric summary: %+v", second)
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
		t.Fatalf("observation ID is not deterministic: first=%s second=%s", got.ID, again.ID)
	}
}

func TestCaptureWindowPreservesEmptyQueryResult(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(writer, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
	}))
	defer server.Close()
	source := New(server.URL, "", testQuery(), time.Minute)
	source.client = server.Client()
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	got, err := source.CaptureWindow(
		context.Background(),
		telemetry.TimeWindow{Start: start, End: start.Add(time.Minute)},
		telemetry.Filter{ServiceKey: "shop/payment"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.MetricSummaries) != 0 ||
		!strings.Contains(got.Summary, "0 metric series") {
		t.Fatalf("unexpected empty observation: %+v", got)
	}
}

func TestCaptureWindowRejectsProviderErrorsAndNativeHistograms(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		response   string
		want       string
	}{
		{
			name:       "provider error",
			statusCode: http.StatusUnprocessableEntity,
			response:   `{"status":"error","errorType":"execution","error":"query timed out"}`,
			want:       "execution: query timed out",
		},
		{
			name:       "native histogram",
			statusCode: http.StatusOK,
			response:   `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"job":"api"},"histograms":[[1,{"count":"1","sum":"2","buckets":[]}]]}]}}`,
			want:       "native histogram",
		},
		{
			name:       "wrong result type",
			statusCode: http.StatusOK,
			response:   `{"status":"success","data":{"resultType":"vector","result":[]}}`,
			want:       "expected matrix",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(test.statusCode)
				fmt.Fprint(writer, test.response)
			}))
			defer server.Close()
			source := New(server.URL, "", testQuery(), time.Minute)
			source.client = server.Client()
			start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
			_, err := source.CaptureWindow(
				context.Background(),
				telemetry.TimeWindow{Start: start, End: start.Add(time.Minute)},
				telemetry.Filter{ServiceKey: "shop/payment"},
			)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected error containing %q, got %v", test.want, err)
			}
		})
	}
}

func TestCaptureWindowEnforcesBoundsBeforeRequest(t *testing.T) {
	source := New("http://127.0.0.1:1", "", testQuery(), time.Millisecond)
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	_, err := source.CaptureWindow(
		context.Background(),
		telemetry.TimeWindow{Start: start, End: start.Add(time.Minute)},
		telemetry.Filter{ServiceKey: "shop/payment"},
	)
	if err == nil || !strings.Contains(err.Error(), "at least 1s") {
		t.Fatalf("expected step bound error, got %v", err)
	}

	source = New("http://127.0.0.1:1", "", testQuery(), time.Minute)
	_, err = source.CaptureWindow(
		context.Background(),
		telemetry.TimeWindow{Start: start, End: start.Add(25 * time.Hour)},
		telemetry.Filter{ServiceKey: "shop/payment"},
	)
	if err == nil || !strings.Contains(err.Error(), "exceeds 24h") {
		t.Fatalf("expected window bound error, got %v", err)
	}
}

func testQuery() domain.QueryDefinition {
	return domain.QueryDefinition{
		ID:         "query-1",
		ServiceKey: "shop/payment",
		Name:       "payment failure rate",
		Language:   domain.QueryLanguagePromQL,
		Query:      "sum(rate(payment_failures_total[5m]))",
	}
}

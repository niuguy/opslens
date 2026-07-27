package tempo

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

func TestCaptureWindowReturnsCompactTempoTraceReferences(t *testing.T) {
	start := time.Date(2026, 7, 27, 9, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		if request.Method != http.MethodGet || request.URL.Path != "/tempo/api/search" {
			t.Errorf("unexpected request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer trace-token" ||
			request.Header.Get("X-Scope-OrgID") != "tenant-a" {
			t.Errorf("unexpected authentication headers: %v", request.Header)
		}
		values := request.URL.Query()
		if values.Get("q") != `{ resource.service.name = "payment" && status = error }` ||
			values.Get("start") != fmt.Sprint(start.Unix()) ||
			values.Get("end") != fmt.Sprint(start.Add(time.Minute).Unix()) ||
			values.Get("limit") != "50" {
			t.Errorf("unexpected Tempo query: %v", values)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{
  "traces": [{
    "traceID": "0123456789abcdef0123456789abcdef",
    "rootServiceName": "payment",
    "rootTraceName": "POST /charge",
    "startTimeUnixNano": "1785142800000000000",
    "durationMs": 125.5,
    "spanSets": [{
      "matched": 2,
      "spans": [{"spanID": "0123456789abcdef"}]
    }]
  }]
}`)
	}))
	defer server.Close()

	query := tempoTestQuery()
	source := New(
		server.URL+"/tempo",
		Authentication{BearerToken: "trace-token", TenantID: "tenant-a"},
		query,
		50,
	)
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
	if got.Provider != "tempo" ||
		got.SourceQuery != query.Query ||
		got.SourceURL != server.URL+"/tempo/api/search" ||
		got.Filters["queryDefinitionId"] != query.ID ||
		got.Filters["limit"] != "50" ||
		!got.CapturedAt.Equal(start.Add(2*time.Minute)) ||
		len(got.TraceReferences) != 1 ||
		!strings.Contains(got.Summary, "returned 1 traces") {
		t.Fatalf("unexpected observation: %+v", got)
	}
	trace := got.TraceReferences[0]
	if trace.Name != "POST /charge" ||
		trace.TraceID != "0123456789abcdef0123456789abcdef" ||
		trace.SpanID != "0123456789abcdef" ||
		trace.URL != server.URL+"/tempo/api/traces/"+trace.TraceID ||
		!strings.Contains(trace.Summary, "duration 125.500ms") ||
		!strings.Contains(trace.Summary, "2 matched span(s)") {
		t.Fatalf("unexpected trace reference: %+v", trace)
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

func TestCaptureWindowRejectsInvalidTempoResponsesAndBounds(t *testing.T) {
	start := time.Date(2026, 7, 27, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		response string
		status   int
		end      time.Time
		limit    int
		want     string
	}{
		{
			name:     "upstream",
			response: "tempo unavailable",
			status:   http.StatusBadGateway,
			end:      start.Add(time.Minute),
			limit:    10,
			want:     "tempo unavailable",
		},
		{
			name:     "trace id",
			response: `{"traces":[{"traceID":"not-a-trace"}]}`,
			status:   http.StatusOK,
			end:      start.Add(time.Minute),
			limit:    10,
			want:     "invalid trace ID",
		},
		{
			name:     "window",
			response: `{"traces":[]}`,
			status:   http.StatusOK,
			end:      start.Add(25 * time.Hour),
			limit:    10,
			want:     "exceeds 24h",
		},
		{
			name:     "limit",
			response: `{"traces":[]}`,
			status:   http.StatusOK,
			end:      start.Add(time.Minute),
			limit:    maxResults + 1,
			want:     "between 1",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(
				writer http.ResponseWriter,
				_ *http.Request,
			) {
				writer.WriteHeader(test.status)
				fmt.Fprint(writer, test.response)
			}))
			defer server.Close()
			source := New(server.URL, Authentication{}, tempoTestQuery(), test.limit)
			source.client = server.Client()
			_, err := source.CaptureWindow(
				context.Background(),
				telemetry.TimeWindow{Start: start, End: test.end},
				telemetry.Filter{ServiceKey: "shop/payment"},
			)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected error containing %q, got %v", test.want, err)
			}
		})
	}
}

func tempoTestQuery() domain.QueryDefinition {
	return domain.QueryDefinition{
		ID:         "query-trace-1",
		ServiceKey: "shop/payment",
		Name:       "failed payment traces",
		Language:   domain.QueryLanguageTraceQL,
		Query:      `{ resource.service.name = "payment" && status = error }`,
	}
}

package jaeger

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/telemetry"
)

func TestCaptureWindowReturnsCompactJaegerTraceReferences(t *testing.T) {
	start := time.Date(2026, 7, 27, 9, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		if request.Method != http.MethodPost ||
			request.URL.Path != "/jaeger/api/v3/trace-summaries" {
			t.Errorf("unexpected request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer trace-token" {
			t.Errorf("unexpected authorization: %q", request.Header.Get("Authorization"))
		}
		var body struct {
			Query struct {
				ServiceName   string            `json:"service_name"`
				OperationName string            `json:"operation_name"`
				Attributes    map[string]string `json:"attributes"`
				Start         string            `json:"start_time_min"`
				End           string            `json:"start_time_max"`
				SearchDepth   int               `json:"search_depth"`
				RawTraces     bool              `json:"raw_traces"`
			} `json:"query"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Query.ServiceName != "payment" ||
			body.Query.OperationName != "POST /charge" ||
			body.Query.Attributes["error"] != "true" ||
			body.Query.Start != start.Format(time.RFC3339Nano) ||
			body.Query.End != start.Add(time.Minute).Format(time.RFC3339Nano) ||
			body.Query.SearchDepth != 50 ||
			!body.Query.RawTraces {
			t.Errorf("unexpected Jaeger query: %+v", body.Query)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(writer, `{"result":{"summaries":[{
  "traceId":"0123456789abcdef0123456789abcdef",
  "rootServiceName":"payment",
  "rootOperationName":"POST /charge",
  "minStartTimeUnixNano":"1785142800000000000",
  "maxEndTimeUnixNano":"1785142800125000000",
  "spanCount":12,
  "errorSpanCount":2,
  "orphanSpanCount":0,
  "services":[{"name":"payment","spanCount":7,"errorSpanCount":2}]
}]}}`)
	}))
	defer server.Close()

	query := jaegerTestQuery()
	source := New(server.URL+"/jaeger", "trace-token", query, 50)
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
	if got.Provider != "jaeger" ||
		got.SourceQuery != query.Query ||
		got.SourceURL != server.URL+"/jaeger/api/v3/trace-summaries" ||
		got.Filters["queryDefinitionId"] != query.ID ||
		got.Filters["searchDepth"] != "50" ||
		got.Filters["serviceName"] != "payment" ||
		len(got.TraceReferences) != 1 {
		t.Fatalf("unexpected observation: %+v", got)
	}
	trace := got.TraceReferences[0]
	if trace.Name != "POST /charge" ||
		trace.TraceID != "0123456789abcdef0123456789abcdef" ||
		trace.URL != server.URL+"/jaeger/api/v3/traces/"+trace.TraceID ||
		!strings.Contains(trace.Summary, "12 span(s), 2 error span(s)") ||
		!strings.Contains(trace.Summary, "duration 125ms") ||
		!strings.Contains(trace.Summary, "payment:7 spans/2 errors") {
		t.Fatalf("unexpected trace reference: %+v", trace)
	}
}

func TestCaptureWindowRejectsInvalidJaegerQueriesResponsesAndBounds(t *testing.T) {
	start := time.Date(2026, 7, 27, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		query    string
		response string
		status   int
		end      time.Time
		want     string
	}{
		{
			name:     "unknown catalog field",
			query:    `{"serviceName":"payment","unsupported":true}`,
			response: `{}`,
			status:   http.StatusOK,
			end:      start.Add(time.Minute),
			want:     "unknown field",
		},
		{
			name:     "service required",
			query:    `{"operationName":"POST /charge"}`,
			response: `{}`,
			status:   http.StatusOK,
			end:      start.Add(time.Minute),
			want:     "requires serviceName",
		},
		{
			name:     "provider error",
			query:    jaegerTestQuery().Query,
			response: `{"error":{"message":"query rejected"}}`,
			status:   http.StatusOK,
			end:      start.Add(time.Minute),
			want:     "query rejected",
		},
		{
			name:     "invalid trace id",
			query:    jaegerTestQuery().Query,
			response: `{"result":{"summaries":[{"traceId":"invalid"}]}}`,
			status:   http.StatusOK,
			end:      start.Add(time.Minute),
			want:     "invalid trace ID",
		},
		{
			name:  "invalid timestamps",
			query: jaegerTestQuery().Query,
			response: `{"result":{"summaries":[{
			  "traceId":"0123456789abcdef",
			  "minStartTimeUnixNano":"20",
			  "maxEndTimeUnixNano":"10"
			}]}}`,
			status: http.StatusOK,
			end:    start.Add(time.Minute),
			want:   "invalid nanosecond timestamps",
		},
		{
			name:     "window",
			query:    jaegerTestQuery().Query,
			response: `{}`,
			status:   http.StatusOK,
			end:      start.Add(25 * time.Hour),
			want:     "exceeds 24h",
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
			query := jaegerTestQuery()
			query.Query = test.query
			source := New(server.URL, "", query, 10)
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

func jaegerTestQuery() domain.QueryDefinition {
	return domain.QueryDefinition{
		ID:         "query-jaeger-1",
		ServiceKey: "shop/payment",
		Name:       "failed payment traces",
		Language:   domain.QueryLanguageJaeger,
		Query: `{
  "serviceName": "payment",
  "operationName": "POST /charge",
  "attributes": {"error": "true"}
}`,
	}
}

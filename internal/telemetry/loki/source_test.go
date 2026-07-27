package loki

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/telemetry"
)

func TestCaptureWindowGroupsBoundedLokiStreams(t *testing.T) {
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet ||
			request.URL.Path != "/logs/loki/api/v1/query_range" {
			t.Errorf("unexpected request: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer test-token" ||
			request.Header.Get("X-Scope-OrgID") != "tenant-a" {
			t.Errorf("unexpected authentication headers: %v", request.Header)
		}
		query := request.URL.Query()
		if query.Get("query") != `{service_name="payment"} |= "connection refused"` ||
			query.Get("start") != start.Format(time.RFC3339Nano) ||
			query.Get("end") != start.Add(time.Minute).Format(time.RFC3339Nano) ||
			query.Get("direction") != "forward" ||
			query.Get("limit") != "100" {
			t.Errorf("unexpected Loki query: %v", query)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{
  "status": "success",
  "warnings": ["one store shard was slow"],
  "data": {
    "resultType": "streams",
    "result": [
      {
        "stream": {
          "service_name": "payment",
          "signal": "payment_connection_refused",
          "level": "error"
        },
        "values": [
          ["1785056400000000000", "payment connection refused", {"cluster": "eu"}],
          ["1785056430000000000", "payment connection refused", {"cluster": "eu"}],
          ["1785056460000000000", "payment timeout", {"cluster": "eu"}]
        ]
      }
    ]
  }
}`)
	}))
	defer server.Close()

	query := domain.QueryDefinition{
		ID:         "query-1",
		ServiceKey: "shop/payment",
		Name:       "payment errors",
		Language:   domain.QueryLanguageLogQL,
		Query:      `{service_name="payment"} |= "connection refused"`,
	}
	source := New(
		server.URL+"/logs",
		Authentication{BearerToken: "test-token", TenantID: "tenant-a"},
		query,
		100,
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
	if got.Provider != "loki" ||
		got.SourceQuery != query.Query ||
		got.SourceURL != server.URL+"/logs/loki/api/v1/query_range" ||
		got.Filters["queryDefinitionId"] != query.ID ||
		got.Filters["limit"] != "100" ||
		got.Filters["direction"] != "forward" ||
		!got.CapturedAt.Equal(start.Add(2*time.Minute)) ||
		len(got.RepresentativeLogs) != 2 ||
		!strings.Contains(got.Summary, "3 log entries") ||
		!strings.Contains(got.Summary, "one store shard was slow") {
		t.Fatalf("unexpected observation: %+v", got)
	}
	first := got.RepresentativeLogs[0]
	if first.Name != "payment_connection_refused" ||
		first.Severity != "ERROR" ||
		first.Body != "payment connection refused" ||
		first.Count != 2 ||
		first.Attributes["service_name"] != "payment" ||
		first.Attributes["cluster"] != "eu" ||
		first.Fingerprint == "" {
		t.Fatalf("unexpected grouped log: %+v", first)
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

func TestCaptureWindowSupportsBasicAuthAndEmptyResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("tenant:secret"))
		if request.Header.Get("Authorization") != want {
			t.Errorf("authorization = %q, want %q", request.Header.Get("Authorization"), want)
		}
		fmt.Fprint(writer, `{"status":"success","data":{"resultType":"streams","result":[]}}`)
	}))
	defer server.Close()
	source := New(
		server.URL,
		Authentication{Username: "tenant", Password: "secret"},
		testQuery(),
		10,
	)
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
	if len(got.RepresentativeLogs) != 0 ||
		!strings.Contains(got.Summary, "0 log entries") {
		t.Fatalf("unexpected empty observation: %+v", got)
	}
}

func TestCaptureWindowRejectsProviderAndResultErrors(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		response   string
		want       string
	}{
		{
			name:       "provider error",
			statusCode: http.StatusBadRequest,
			response:   `{"status":"error","errorType":"parse","error":"invalid LogQL"}`,
			want:       "parse: invalid LogQL",
		},
		{
			name:       "plain upstream error",
			statusCode: http.StatusBadGateway,
			response:   "upstream unavailable",
			want:       "upstream unavailable",
		},
		{
			name:       "metric result",
			statusCode: http.StatusOK,
			response:   `{"status":"success","data":{"resultType":"matrix","result":[]}}`,
			want:       "expected streams",
		},
		{
			name:       "malformed timestamp",
			statusCode: http.StatusOK,
			response:   `{"status":"success","data":{"resultType":"streams","result":[{"stream":{},"values":[["seconds","line"]]}]}}`,
			want:       "nanosecond timestamp",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(test.statusCode)
				fmt.Fprint(writer, test.response)
			}))
			defer server.Close()
			source := New(server.URL, Authentication{}, testQuery(), 10)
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

func TestCaptureWindowEnforcesBoundsAndAuthentication(t *testing.T) {
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		source *Source
		end    time.Time
		want   string
	}{
		{
			name:   "window",
			source: New("http://127.0.0.1:1", Authentication{}, testQuery(), 10),
			end:    start.Add(25 * time.Hour),
			want:   "exceeds 24h",
		},
		{
			name:   "limit",
			source: New("http://127.0.0.1:1", Authentication{}, testQuery(), maxEntries+1),
			end:    start.Add(time.Minute),
			want:   "between 1",
		},
		{
			name: "incomplete basic auth",
			source: New(
				"http://127.0.0.1:1",
				Authentication{Username: "tenant"},
				testQuery(),
				10,
			),
			end:  start.Add(time.Minute),
			want: "configured together",
		},
		{
			name: "conflicting auth",
			source: New(
				"http://127.0.0.1:1",
				Authentication{BearerToken: "token", Username: "tenant", Password: "secret"},
				testQuery(),
				10,
			),
			end:  start.Add(time.Minute),
			want: "cannot be configured together",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := test.source.CaptureWindow(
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

func TestTruncateUTF8PreservesValidTextAndLimit(t *testing.T) {
	got := truncateUTF8(strings.Repeat("界", 10), 10)
	if !utf8.ValidString(got) || len(got) > 10 || !strings.HasSuffix(got, "...") {
		t.Fatalf("unexpected truncation %q (%d bytes)", got, len(got))
	}
}

func testQuery() domain.QueryDefinition {
	return domain.QueryDefinition{
		ID:         "query-1",
		ServiceKey: "shop/payment",
		Name:       "payment errors",
		Language:   domain.QueryLanguageLogQL,
		Query:      `{service_name="payment"} |= "error"`,
	}
}

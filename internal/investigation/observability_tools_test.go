package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/telemetry/query"
)

func TestLiveTelemetryToolRunsBoundedCatalogQuery(t *testing.T) {
	live := &stubLiveTelemetryQuery{
		observation: domain.ObservationWindow{
			ID:          "observation-live",
			WorkspaceID: "workspace-a",
			ProjectID:   "checkout",
			Provider:    "loki",
			Summary:     "one representative error",
		},
	}
	tools := NewObservabilityTools(
		live,
		nil,
		"workspace-a",
		"checkout",
	)
	result, err := observabilityTool(t, tools, "query_loki").Execute(
		context.Background(),
		json.RawMessage(`{
  "service": "shop/payment",
  "query": "payment connection errors",
  "start": "2026-07-26T09:00:00Z",
  "end": "2026-07-26T09:01:00Z"
}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if live.lokiCalls != 1 ||
		live.request.ServiceKey != "shop/payment" ||
		live.request.QueryName != "payment connection errors" ||
		live.request.Limit != agentLokiLimit ||
		!live.request.Window.End.Equal(
			time.Date(2026, 7, 26, 9, 1, 0, 0, time.UTC),
		) {
		t.Fatalf("unexpected live query: calls=%d request=%+v", live.lokiCalls, live.request)
	}
	var got domain.ObservationWindow
	if err := json.Unmarshal(result, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != "observation-live" || got.Summary != "one representative error" {
		t.Fatalf("unexpected compact result: %+v", got)
	}
}

func TestLiveTelemetryToolRejectsWindowOverOneHour(t *testing.T) {
	live := &stubLiveTelemetryQuery{}
	tools := NewObservabilityTools(live, nil, "workspace-a", "checkout")
	_, err := observabilityTool(t, tools, "query_prometheus").Execute(
		context.Background(),
		json.RawMessage(`{
  "service": "shop/payment",
  "query": "failure rate",
  "start": "2026-07-26T09:00:00Z",
  "end": "2026-07-26T10:00:01Z"
}`),
	)
	if err == nil || !strings.Contains(err.Error(), "exceeds 1h") {
		t.Fatalf("expected one-hour bound error, got %v", err)
	}
	if live.prometheusCalls != 0 {
		t.Fatalf("query ran despite invalid window")
	}
}

func TestLiveTelemetryToolExplainsUnavailableOptionalBackend(t *testing.T) {
	live := &stubLiveTelemetryQuery{
		err: errors.New("Loki URL is required"),
	}
	tool := observabilityTool(
		t,
		NewObservabilityTools(live, nil, "workspace-a", "checkout"),
		"query_loki",
	)
	_, err := tool.Execute(
		context.Background(),
		json.RawMessage(`{
  "service": "shop/payment",
  "query": "payment errors",
  "start": "2026-07-26T09:00:00Z",
  "end": "2026-07-26T09:01:00Z"
}`),
	)
	if err == nil ||
		!strings.Contains(err.Error(), "loki telemetry is unavailable") ||
		!strings.Contains(err.Error(), "continue with indexed evidence") ||
		!strings.Contains(err.Error(), "configure and verify") {
		t.Fatalf("unexpected unavailable-backend error: %v", err)
	}
}

func TestLiveTraceToolsUseCompactReferenceLimit(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(*stubLiveTelemetryQuery) int
	}{
		{name: "query_tempo", run: func(q *stubLiveTelemetryQuery) int { return q.tempoCalls }},
		{name: "query_jaeger", run: func(q *stubLiveTelemetryQuery) int { return q.jaegerCalls }},
	} {
		t.Run(test.name, func(t *testing.T) {
			live := &stubLiveTelemetryQuery{
				observation: domain.ObservationWindow{
					Provider:        strings.TrimPrefix(test.name, "query_"),
					TraceReferences: []domain.TraceReference{{TraceID: "0123456789abcdef"}},
				},
			}
			tool := observabilityTool(
				t,
				NewObservabilityTools(live, nil, "workspace-a", "checkout"),
				test.name,
			)
			result, err := tool.Execute(
				context.Background(),
				json.RawMessage(`{
  "service": "shop/payment",
  "query": "failed traces",
  "start": "2026-07-26T09:00:00Z",
  "end": "2026-07-26T09:01:00Z"
}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			if test.run(live) != 1 ||
				live.request.Limit != agentTraceLimit ||
				!strings.Contains(string(result), "0123456789abcdef") {
				t.Fatalf("unexpected trace tool result: calls=%d request=%+v result=%s",
					test.run(live),
					live.request,
					result,
				)
			}
		})
	}
}

func TestObservationToolLoadsStoredCompactEvidence(t *testing.T) {
	reader := &stubObservationReader{
		observation: domain.ObservationWindow{
			ID:          "observation-1",
			WorkspaceID: "workspace-a",
			ProjectID:   "checkout",
			Provider:    "jsonl",
			Summary:     "stored evidence",
		},
		found: true,
	}
	tools := NewObservabilityTools(nil, reader, "workspace-a", "checkout")
	result, err := observabilityTool(t, tools, "inspect_observation").Execute(
		context.Background(),
		json.RawMessage(`{"id":"observation-1"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if reader.workspaceID != "workspace-a" ||
		reader.projectID != "checkout" ||
		reader.id != "observation-1" ||
		!strings.Contains(string(result), "stored evidence") {
		t.Fatalf("unexpected observation lookup: reader=%+v result=%s", reader, result)
	}
}

func TestObservabilityToolSchemasAreStrict(t *testing.T) {
	tools := NewObservabilityTools(nil, nil, "workspace-a", "checkout")
	for _, tool := range tools {
		var schema struct {
			Properties           map[string]json.RawMessage `json:"properties"`
			Required             []string                   `json:"required"`
			AdditionalProperties bool                       `json:"additionalProperties"`
		}
		if err := json.Unmarshal(tool.Definition().InputSchema, &schema); err != nil {
			t.Fatalf("%s schema: %v", tool.Definition().Name, err)
		}
		if schema.AdditionalProperties {
			t.Fatalf("%s permits additional properties", tool.Definition().Name)
		}
		required := make(map[string]bool, len(schema.Required))
		for _, name := range schema.Required {
			required[name] = true
		}
		for name := range schema.Properties {
			if !required[name] {
				t.Fatalf("%s property %q is not required", tool.Definition().Name, name)
			}
		}
	}
}

func TestCompactObservationJSONBoundsLogsAndPreservesUTF8(t *testing.T) {
	logs := make([]domain.LogObservation, 30)
	for index := range logs {
		logs[index] = domain.LogObservation{
			Name: "oversized_error",
			Body: strings.Repeat("故障", 2000),
		}
	}
	result, err := compactObservationJSON(domain.ObservationWindow{
		ID:                 "observation-large",
		WorkspaceID:        "workspace-a",
		ProjectID:          "checkout",
		Provider:           "loki",
		Summary:            "bounded",
		RepresentativeLogs: logs,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) > maxAgentObservationJSON || !utf8.Valid(result) {
		t.Fatalf("invalid compact result: bytes=%d validUTF8=%t", len(result), utf8.Valid(result))
	}
	var got domain.ObservationWindow
	if err := json.Unmarshal(result, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.RepresentativeLogs) > 20 {
		t.Fatalf("retained %d logs, want at most 20", len(got.RepresentativeLogs))
	}
	for _, log := range got.RepresentativeLogs {
		if len(log.Body) > 2048 || !utf8.ValidString(log.Body) {
			t.Fatalf("invalid compact log body: bytes=%d", len(log.Body))
		}
	}
}

type stubLiveTelemetryQuery struct {
	request         query.LiveQueryRequest
	observation     domain.ObservationWindow
	err             error
	prometheusCalls int
	lokiCalls       int
	tempoCalls      int
	jaegerCalls     int
}

func (q *stubLiveTelemetryQuery) Prometheus(
	_ context.Context,
	request query.LiveQueryRequest,
) (domain.ObservationWindow, error) {
	q.prometheusCalls++
	q.request = request
	return q.observation, q.err
}

func (q *stubLiveTelemetryQuery) Loki(
	_ context.Context,
	request query.LiveQueryRequest,
) (domain.ObservationWindow, error) {
	q.lokiCalls++
	q.request = request
	return q.observation, q.err
}

func (q *stubLiveTelemetryQuery) Tempo(
	_ context.Context,
	request query.LiveQueryRequest,
) (domain.ObservationWindow, error) {
	q.tempoCalls++
	q.request = request
	return q.observation, q.err
}

func (q *stubLiveTelemetryQuery) Jaeger(
	_ context.Context,
	request query.LiveQueryRequest,
) (domain.ObservationWindow, error) {
	q.jaegerCalls++
	q.request = request
	return q.observation, q.err
}

func observabilityTool(
	t *testing.T,
	tools []AgentTool,
	name string,
) AgentTool {
	t.Helper()
	for _, tool := range tools {
		if tool.Definition().Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not found", name)
	return nil
}

type stubObservationReader struct {
	observation domain.ObservationWindow
	found       bool
	err         error
	workspaceID string
	projectID   string
	id          string
}

func (r *stubObservationReader) ObservationWindow(
	_ context.Context,
	workspaceID string,
	projectID string,
	id string,
) (domain.ObservationWindow, bool, error) {
	r.workspaceID = workspaceID
	r.projectID = projectID
	r.id = id
	return r.observation, r.found, r.err
}

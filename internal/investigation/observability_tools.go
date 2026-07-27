package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/model"
	"github.com/niuguy/opslens/internal/telemetry"
	telemetryquery "github.com/niuguy/opslens/internal/telemetry/query"
)

const (
	maxAgentTelemetryWindow = time.Hour
	agentPrometheusStep     = 30 * time.Second
	agentLokiLimit          = 1000
	agentTraceLimit         = 50
	maxAgentObservationJSON = 60 * 1024
)

type LiveTelemetryQuery interface {
	Prometheus(context.Context, telemetryquery.LiveQueryRequest) (domain.ObservationWindow, error)
	Loki(context.Context, telemetryquery.LiveQueryRequest) (domain.ObservationWindow, error)
	Tempo(context.Context, telemetryquery.LiveQueryRequest) (domain.ObservationWindow, error)
	Jaeger(context.Context, telemetryquery.LiveQueryRequest) (domain.ObservationWindow, error)
}

type ObservationReader interface {
	ObservationWindow(
		context.Context,
		string,
		string,
		string,
	) (domain.ObservationWindow, bool, error)
}

func NewObservabilityTools(
	queries LiveTelemetryQuery,
	observations ObservationReader,
	workspaceID string,
	projectID string,
) []AgentTool {
	return []AgentTool{
		&liveTelemetryTool{
			name:        "query_prometheus",
			description: "Run one checked-in cataloged PromQL metric or alert query over an explicit window of at most one hour. Returns a compact read-only observation and does not attach or persist it as incident evidence.",
			provider:    "prometheus",
			queries:     queries,
		},
		&liveTelemetryTool{
			name:        "query_loki",
			description: "Run one checked-in cataloged LogQL query over an explicit window of at most one hour. Returns compact representative log groups and does not attach or persist them as incident evidence.",
			provider:    "loki",
			queries:     queries,
		},
		&liveTelemetryTool{
			name:        "query_tempo",
			description: "Run one checked-in cataloged TraceQL query over an explicit window of at most one hour. Returns compact trace references and does not attach or persist them as incident evidence.",
			provider:    "tempo",
			queries:     queries,
		},
		&liveTelemetryTool{
			name:        "query_jaeger",
			description: "Run one checked-in cataloged Jaeger trace query over an explicit window of at most one hour. Returns compact trace references and does not attach or persist them as incident evidence.",
			provider:    "jaeger",
			queries:     queries,
		},
		&observationTool{
			observations: observations,
			workspaceID:  workspaceID,
			projectID:    projectID,
		},
	}
}

type liveTelemetryTool struct {
	name        string
	description string
	provider    string
	queries     LiveTelemetryQuery
}

func (t *liveTelemetryTool) Definition() model.ToolDefinition {
	return model.ToolDefinition{
		Name:        t.name,
		Description: t.description,
		InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "service": {
      "type": "string",
      "description": "Exact catalog service key, for example shop/payment."
    },
    "query": {
      "type": "string",
      "description": "Exact checked-in query definition name or ID returned by catalog search."
    },
    "start": {
      "type": "string",
      "description": "Inclusive RFC3339 window start."
    },
    "end": {
      "type": "string",
      "description": "Inclusive RFC3339 window end."
    }
  },
  "required": ["service", "query", "start", "end"],
  "additionalProperties": false
}`),
	}
}

func (t *liveTelemetryTool) SideEffect() domain.ToolSideEffect {
	return domain.ToolSideEffectRead
}

func (t *liveTelemetryTool) Execute(
	ctx context.Context,
	raw json.RawMessage,
) (json.RawMessage, error) {
	if t.queries == nil {
		return nil, errors.New("live telemetry query service is not configured")
	}
	var arguments struct {
		Service string `json:"service"`
		Query   string `json:"query"`
		Start   string `json:"start"`
		End     string `json:"end"`
	}
	if err := json.Unmarshal(raw, &arguments); err != nil {
		return nil, errors.New(
			"telemetry tool arguments require service, query, start, and end strings",
		)
	}
	arguments.Service = strings.TrimSpace(arguments.Service)
	arguments.Query = strings.TrimSpace(arguments.Query)
	if arguments.Service == "" || arguments.Query == "" {
		return nil, errors.New("telemetry service and catalog query are required")
	}
	start, err := time.Parse(time.RFC3339, strings.TrimSpace(arguments.Start))
	if err != nil {
		return nil, fmt.Errorf("parse telemetry start as RFC3339: %w", err)
	}
	end, err := time.Parse(time.RFC3339, strings.TrimSpace(arguments.End))
	if err != nil {
		return nil, fmt.Errorf("parse telemetry end as RFC3339: %w", err)
	}
	window := telemetry.TimeWindow{Start: start.UTC(), End: end.UTC()}
	if err := window.Validate(); err != nil {
		return nil, err
	}
	if window.End.Sub(window.Start) > maxAgentTelemetryWindow {
		return nil, fmt.Errorf(
			"agent telemetry window exceeds %s",
			maxAgentTelemetryWindow,
		)
	}
	request := telemetryquery.LiveQueryRequest{
		QueryName:  arguments.Query,
		ServiceKey: arguments.Service,
		Window:     window,
	}
	var observation domain.ObservationWindow
	switch t.provider {
	case "prometheus":
		request.Step = agentPrometheusStep
		observation, err = t.queries.Prometheus(ctx, request)
	case "loki":
		request.Limit = agentLokiLimit
		observation, err = t.queries.Loki(ctx, request)
	case "tempo":
		request.Limit = agentTraceLimit
		observation, err = t.queries.Tempo(ctx, request)
	case "jaeger":
		request.Limit = agentTraceLimit
		observation, err = t.queries.Jaeger(ctx, request)
	default:
		return nil, fmt.Errorf("unsupported live telemetry provider %q", t.provider)
	}
	if err != nil {
		return nil, fmt.Errorf(
			"%s telemetry is unavailable: %w; continue with indexed evidence, or configure and verify the optional %s backend before retrying",
			t.provider,
			err,
			t.provider,
		)
	}
	return compactObservationJSON(observation)
}

type observationTool struct {
	observations ObservationReader
	workspaceID  string
	projectID    string
}

func (t *observationTool) Definition() model.ToolDefinition {
	return model.ToolDefinition{
		Name:        "inspect_observation",
		Description: "Load one previously stored compact telemetry observation by exact ID. This is read-only and returns representative logs, metric statistics, trace references, query provenance, and source links.",
		InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "id": {
      "type": "string",
      "description": "Exact stored observation ID."
    }
  },
  "required": ["id"],
  "additionalProperties": false
}`),
	}
}

func (t *observationTool) SideEffect() domain.ToolSideEffect {
	return domain.ToolSideEffectRead
}

func (t *observationTool) Execute(
	ctx context.Context,
	raw json.RawMessage,
) (json.RawMessage, error) {
	if t.observations == nil ||
		strings.TrimSpace(t.workspaceID) == "" ||
		strings.TrimSpace(t.projectID) == "" {
		return nil, errors.New("stored observation reader and scope are required")
	}
	var arguments struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &arguments); err != nil {
		return nil, errors.New("observation tool arguments require an ID string")
	}
	arguments.ID = strings.TrimSpace(arguments.ID)
	if arguments.ID == "" {
		return nil, errors.New("observation ID is required")
	}
	observation, found, err := t.observations.ObservationWindow(
		ctx,
		t.workspaceID,
		t.projectID,
		arguments.ID,
	)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("observation %q was not found", arguments.ID)
	}
	return compactObservationJSON(observation)
}

func compactObservationJSON(
	observation domain.ObservationWindow,
) (json.RawMessage, error) {
	compact := observation
	compact.RepresentativeLogs = compactLogs(observation.RepresentativeLogs, 20, 2048)
	compact.MetricSummaries = firstMetrics(observation.MetricSummaries, 50)
	compact.TraceReferences = firstTraces(observation.TraceReferences, 50)
	if len(compact.UnmatchedSignals) > 100 {
		compact.UnmatchedSignals = compact.UnmatchedSignals[:100]
	}
	encoded, err := json.Marshal(compact)
	if err != nil {
		return nil, err
	}
	if len(encoded) <= maxAgentObservationJSON {
		return encoded, nil
	}
	compact.RepresentativeLogs = compactLogs(observation.RepresentativeLogs, 10, 512)
	compact.MetricSummaries = firstMetrics(observation.MetricSummaries, 20)
	compact.TraceReferences = firstTraces(observation.TraceReferences, 20)
	compact.UnmatchedSignals = nil
	encoded, err = json.Marshal(compact)
	if err != nil {
		return nil, err
	}
	if len(encoded) <= maxAgentObservationJSON {
		return encoded, nil
	}
	compact.RepresentativeLogs = nil
	compact.MetricSummaries = nil
	compact.TraceReferences = nil
	compact.Filters = nil
	compact.UnmatchedSignals = nil
	encoded, err = json.Marshal(compact)
	if err != nil {
		return nil, err
	}
	if len(encoded) > maxAgentObservationJSON {
		return nil, fmt.Errorf(
			"compact observation exceeds %d bytes",
			maxAgentObservationJSON,
		)
	}
	return encoded, nil
}

func compactLogs(
	logs []domain.LogObservation,
	limit int,
	bodyBytes int,
) []domain.LogObservation {
	if len(logs) > limit {
		logs = logs[:limit]
	}
	out := make([]domain.LogObservation, len(logs))
	copy(out, logs)
	for index := range out {
		out[index].Body = truncateUTF8(out[index].Body, bodyBytes)
	}
	return out
}

func firstMetrics(
	metrics []domain.MetricSummary,
	limit int,
) []domain.MetricSummary {
	if len(metrics) > limit {
		metrics = metrics[:limit]
	}
	return append([]domain.MetricSummary(nil), metrics...)
}

func firstTraces(
	traces []domain.TraceReference,
	limit int,
) []domain.TraceReference {
	if len(traces) > limit {
		traces = traces[:limit]
	}
	return append([]domain.TraceReference(nil), traces...)
}

func truncateUTF8(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	if limit <= 3 {
		return strings.Repeat(".", limit)
	}
	value = value[:limit-3]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value + "..."
}

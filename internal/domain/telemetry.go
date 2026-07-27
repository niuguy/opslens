package domain

import "time"

type SignalKind string

const (
	SignalKindLog    SignalKind = "log"
	SignalKindMetric SignalKind = "metric"
	SignalKindSpan   SignalKind = "span"
	SignalKindAlert  SignalKind = "alert"
)

func (k SignalKind) Valid() bool {
	switch k {
	case SignalKindLog, SignalKindMetric, SignalKindSpan, SignalKindAlert:
		return true
	default:
		return false
	}
}

type SourceRef struct {
	Path      string `json:"path"`
	StartLine int    `json:"startLine,omitempty"`
	EndLine   int    `json:"endLine,omitempty"`
}

type Service struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	ProjectID   string    `json:"projectId"`
	Key         string    `json:"key"`
	Namespace   string    `json:"namespace,omitempty"`
	Name        string    `json:"name"`
	DisplayName string    `json:"displayName,omitempty"`
	Source      SourceRef `json:"source"`
	ContentHash string    `json:"contentHash"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type SignalDefinition struct {
	ID            string     `json:"id"`
	WorkspaceID   string     `json:"workspaceId"`
	ProjectID     string     `json:"projectId"`
	ServiceKey    string     `json:"serviceKey,omitempty"`
	Kind          SignalKind `json:"kind"`
	Name          string     `json:"name"`
	Description   string     `json:"description,omitempty"`
	Template      string     `json:"template,omitempty"`
	Instrument    string     `json:"instrument,omitempty"`
	Unit          string     `json:"unit,omitempty"`
	Severity      string     `json:"severity,omitempty"`
	AttributeKeys []string   `json:"attributeKeys,omitempty"`
	SchemaURL     string     `json:"schemaUrl,omitempty"`
	Confidence    string     `json:"confidence,omitempty"`
	Source        SourceRef  `json:"source"`
	ContentHash   string     `json:"contentHash"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type QueryLanguage string

const (
	QueryLanguagePromQL  QueryLanguage = "promql"
	QueryLanguageLogQL   QueryLanguage = "logql"
	QueryLanguageTraceQL QueryLanguage = "traceql"
	QueryLanguageJaeger  QueryLanguage = "jaeger"
)

func (language QueryLanguage) Valid() bool {
	return language == QueryLanguagePromQL ||
		language == QueryLanguageLogQL ||
		language == QueryLanguageTraceQL ||
		language == QueryLanguageJaeger
}

type QueryDefinition struct {
	ID          string        `json:"id"`
	WorkspaceID string        `json:"workspaceId"`
	ProjectID   string        `json:"projectId"`
	ServiceKey  string        `json:"serviceKey,omitempty"`
	Name        string        `json:"name"`
	Language    QueryLanguage `json:"language"`
	Provider    string        `json:"provider,omitempty"`
	Purpose     string        `json:"purpose,omitempty"`
	Query       string        `json:"query"`
	Description string        `json:"description,omitempty"`
	Source      SourceRef     `json:"source"`
	ContentHash string        `json:"contentHash"`
	UpdatedAt   time.Time     `json:"updatedAt"`
}

// CatalogSnapshot is the complete set of catalog records discovered in one
// authoritative source. Reconciliation replaces only records previously
// attributed to SourcePath within the same workspace and project.
type CatalogSnapshot struct {
	WorkspaceID string             `json:"workspaceId"`
	ProjectID   string             `json:"projectId"`
	SourcePath  string             `json:"sourcePath"`
	ContentHash string             `json:"contentHash"`
	CapturedAt  time.Time          `json:"capturedAt"`
	Services    []Service          `json:"services,omitempty"`
	Signals     []SignalDefinition `json:"signals,omitempty"`
	Queries     []QueryDefinition  `json:"queries,omitempty"`
}

type CatalogFilter struct {
	WorkspaceID string
	ProjectID   string
	ServiceKey  string
	Kind        SignalKind
}

type QueryFilter struct {
	WorkspaceID string
	ProjectID   string
	ServiceKey  string
	Language    QueryLanguage
}

type LogObservation struct {
	Timestamp   time.Time         `json:"timestamp"`
	Name        string            `json:"name"`
	Severity    string            `json:"severity,omitempty"`
	Body        string            `json:"body"`
	Fingerprint string            `json:"fingerprint,omitempty"`
	Count       int               `json:"count,omitempty"`
	Attributes  map[string]string `json:"attributes,omitempty"`
}

type MetricSummary struct {
	Name        string            `json:"name"`
	Unit        string            `json:"unit,omitempty"`
	Minimum     float64           `json:"minimum"`
	Maximum     float64           `json:"maximum"`
	Average     float64           `json:"average"`
	P50         float64           `json:"p50,omitempty"`
	P95         float64           `json:"p95,omitempty"`
	Last        float64           `json:"last"`
	SampleCount int               `json:"sampleCount"`
	Labels      map[string]string `json:"labels,omitempty"`
}

type TraceReference struct {
	Name    string `json:"name"`
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId,omitempty"`
	URL     string `json:"url,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// ObservationWindow is compact, bounded evidence captured from an external
// telemetry provider. It intentionally stores representative logs, aggregate
// metric statistics, and trace references rather than continuous raw events.
type ObservationWindow struct {
	ID                 string            `json:"id"`
	WorkspaceID        string            `json:"workspaceId"`
	ProjectID          string            `json:"projectId"`
	IncidentID         string            `json:"incidentId,omitempty"`
	ServiceKey         string            `json:"serviceKey,omitempty"`
	Provider           string            `json:"provider"`
	StartTime          time.Time         `json:"startTime"`
	EndTime            time.Time         `json:"endTime"`
	CapturedAt         time.Time         `json:"capturedAt"`
	Summary            string            `json:"summary"`
	SourceQuery        string            `json:"sourceQuery,omitempty"`
	SourceURL          string            `json:"sourceUrl,omitempty"`
	Filters            map[string]string `json:"filters,omitempty"`
	RepresentativeLogs []LogObservation  `json:"representativeLogs,omitempty"`
	MetricSummaries    []MetricSummary   `json:"metricSummaries,omitempty"`
	TraceReferences    []TraceReference  `json:"traceReferences,omitempty"`
	UnmatchedSignals   []string          `json:"unmatchedSignals,omitempty"`
	ExpiresAt          *time.Time        `json:"expiresAt,omitempty"`
}

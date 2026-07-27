package jsonl

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/telemetry"
)

const (
	maxJSONLBytes         = 64 * 1024 * 1024
	maxLineBytes          = 1024 * 1024
	maxLogBodyBytes       = 16 * 1024
	maxRepresentativeLogs = 50
	maxMetricSeries       = 200
	maxTraceReferences    = 100
)

type Event struct {
	Timestamp   time.Time         `json:"timestamp"`
	ServiceKey  string            `json:"serviceKey"`
	Kind        domain.SignalKind `json:"kind"`
	Name        string            `json:"name"`
	Severity    string            `json:"severity,omitempty"`
	Body        string            `json:"body,omitempty"`
	Fingerprint string            `json:"fingerprint,omitempty"`
	Value       *float64          `json:"value,omitempty"`
	Unit        string            `json:"unit,omitempty"`
	Attributes  map[string]string `json:"attributes,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	TraceID     string            `json:"traceId,omitempty"`
	SpanID      string            `json:"spanId,omitempty"`
	URL         string            `json:"url,omitempty"`
	Summary     string            `json:"summary,omitempty"`
}

type Source struct {
	projectRoot string
	path        string
	now         func() time.Time
}

func New(projectRoot, path string) *Source {
	return &Source{
		projectRoot: projectRoot,
		path:        path,
		now:         time.Now,
	}
}

func (s *Source) CaptureWindow(
	ctx context.Context,
	window telemetry.TimeWindow,
	filter telemetry.Filter,
) (domain.ObservationWindow, error) {
	if err := window.Validate(); err != nil {
		return domain.ObservationWindow{}, err
	}
	if strings.TrimSpace(filter.ServiceKey) == "" {
		return domain.ObservationWindow{}, errors.New("telemetry service key is required")
	}
	sourcePath, absolutePath, err := resolveSourcePath(s.projectRoot, s.path)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	info, err := os.Stat(absolutePath)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("stat JSONL telemetry source: %w", err)
	}
	if info.IsDir() {
		return domain.ObservationWindow{}, fmt.Errorf("JSONL telemetry source %q is a directory", sourcePath)
	}
	if info.Size() > maxJSONLBytes {
		return domain.ObservationWindow{}, fmt.Errorf("JSONL telemetry source %q exceeds %d bytes", sourcePath, maxJSONLBytes)
	}
	file, err := os.Open(absolutePath)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("open JSONL telemetry source: %w", err)
	}
	defer file.Close()

	contentHasher := sha256.New()
	scanner := bufio.NewScanner(io.TeeReader(file, contentHasher))
	scanner.Buffer(make([]byte, 64*1024), maxLineBytes)
	aggregation := newAggregation()
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		if err := ctx.Err(); err != nil {
			return domain.ObservationWindow{}, err
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		event, err := decodeEvent(line)
		if err != nil {
			return domain.ObservationWindow{}, fmt.Errorf("%s:%d: %w", sourcePath, lineNumber, err)
		}
		if err := validateEvent(event); err != nil {
			return domain.ObservationWindow{}, fmt.Errorf("%s:%d: %w", sourcePath, lineNumber, err)
		}
		if event.ServiceKey != filter.ServiceKey ||
			event.Timestamp.Before(window.Start) ||
			event.Timestamp.After(window.End) {
			continue
		}
		aggregation.add(event)
	}
	if err := scanner.Err(); err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("scan JSONL telemetry source %q: %w", sourcePath, err)
	}
	if aggregation.events == 0 {
		return domain.ObservationWindow{}, fmt.Errorf(
			"no telemetry events matched service %q in %s to %s",
			filter.ServiceKey,
			window.Start.UTC().Format(time.RFC3339Nano),
			window.End.UTC().Format(time.RFC3339Nano),
		)
	}

	logs, metrics, traces := aggregation.results()
	query := fmt.Sprintf(
		"file=%s service=%s start=%s end=%s",
		sourcePath,
		filter.ServiceKey,
		window.Start.UTC().Format(time.RFC3339Nano),
		window.End.UTC().Format(time.RFC3339Nano),
	)
	return domain.ObservationWindow{
		ID:                 observationID(contentHasher, query),
		ServiceKey:         filter.ServiceKey,
		Provider:           "jsonl",
		StartTime:          window.Start.UTC(),
		EndTime:            window.End.UTC(),
		CapturedAt:         s.now().UTC(),
		Summary:            aggregation.summary(len(logs), len(metrics), len(traces)),
		SourceQuery:        query,
		Filters:            map[string]string{"serviceKey": filter.ServiceKey},
		RepresentativeLogs: logs,
		MetricSummaries:    metrics,
		TraceReferences:    traces,
	}, nil
}

type aggregation struct {
	events        int
	logEvents     int
	metricSamples int
	logs          map[string]*domain.LogObservation
	metrics       map[string]*metricAggregation
	traces        map[string]domain.TraceReference
}

type metricAggregation struct {
	name      string
	unit      string
	labels    map[string]string
	values    []float64
	sum       float64
	minimum   float64
	maximum   float64
	last      float64
	lastAt    time.Time
	lastOrder int
}

func newAggregation() *aggregation {
	return &aggregation{
		logs:    make(map[string]*domain.LogObservation),
		metrics: make(map[string]*metricAggregation),
		traces:  make(map[string]domain.TraceReference),
	}
}

func (a *aggregation) add(event Event) {
	a.events++
	switch event.Kind {
	case domain.SignalKindLog:
		a.logEvents++
		fingerprint := event.Fingerprint
		if fingerprint == "" {
			fingerprint = digest(
				event.Name,
				event.Severity,
				event.Body,
				canonicalMap(event.Attributes),
			)
		}
		existing, found := a.logs[fingerprint]
		if !found {
			a.logs[fingerprint] = &domain.LogObservation{
				Timestamp:   event.Timestamp.UTC(),
				Name:        event.Name,
				Severity:    event.Severity,
				Body:        event.Body,
				Fingerprint: fingerprint,
				Count:       1,
				Attributes:  cloneMap(event.Attributes),
			}
			return
		}
		existing.Count++
		if event.Timestamp.Before(existing.Timestamp) {
			existing.Timestamp = event.Timestamp.UTC()
			existing.Name = event.Name
			existing.Severity = event.Severity
			existing.Body = event.Body
			existing.Attributes = cloneMap(event.Attributes)
		}
	case domain.SignalKindMetric:
		a.metricSamples++
		key := event.Name + "\x00" + event.Unit + "\x00" + canonicalMap(event.Labels)
		value := *event.Value
		metric, found := a.metrics[key]
		if !found {
			metric = &metricAggregation{
				name:    event.Name,
				unit:    event.Unit,
				labels:  cloneMap(event.Labels),
				minimum: value,
				maximum: value,
			}
			a.metrics[key] = metric
		}
		metric.values = append(metric.values, value)
		metric.sum += value
		if value < metric.minimum {
			metric.minimum = value
		}
		if value > metric.maximum {
			metric.maximum = value
		}
		if event.Timestamp.After(metric.lastAt) ||
			(event.Timestamp.Equal(metric.lastAt) && a.events > metric.lastOrder) {
			metric.last = value
			metric.lastAt = event.Timestamp
			metric.lastOrder = a.events
		}
	case domain.SignalKindSpan:
		key := event.TraceID + "\x00" + event.SpanID
		if _, found := a.traces[key]; !found {
			a.traces[key] = domain.TraceReference{
				Name:    event.Name,
				TraceID: event.TraceID,
				SpanID:  event.SpanID,
				URL:     event.URL,
				Summary: event.Summary,
			}
		}
	}
}

func (a *aggregation) results() (
	[]domain.LogObservation,
	[]domain.MetricSummary,
	[]domain.TraceReference,
) {
	logs := make([]domain.LogObservation, 0, len(a.logs))
	for _, log := range a.logs {
		logs = append(logs, *log)
	}
	sort.Slice(logs, func(i, j int) bool {
		if logs[i].Timestamp.Equal(logs[j].Timestamp) {
			return logs[i].Fingerprint < logs[j].Fingerprint
		}
		return logs[i].Timestamp.Before(logs[j].Timestamp)
	})
	if len(logs) > maxRepresentativeLogs {
		logs = logs[:maxRepresentativeLogs]
	}

	metrics := make([]domain.MetricSummary, 0, len(a.metrics))
	for _, metric := range a.metrics {
		sort.Float64s(metric.values)
		metrics = append(metrics, domain.MetricSummary{
			Name:        metric.name,
			Unit:        metric.unit,
			Minimum:     metric.minimum,
			Maximum:     metric.maximum,
			Average:     metric.sum / float64(len(metric.values)),
			P50:         percentile(metric.values, 0.50),
			P95:         percentile(metric.values, 0.95),
			Last:        metric.last,
			SampleCount: len(metric.values),
			Labels:      metric.labels,
		})
	}
	sort.Slice(metrics, func(i, j int) bool {
		left := metrics[i].Name + "\x00" + metrics[i].Unit + "\x00" + canonicalMap(metrics[i].Labels)
		right := metrics[j].Name + "\x00" + metrics[j].Unit + "\x00" + canonicalMap(metrics[j].Labels)
		return left < right
	})
	if len(metrics) > maxMetricSeries {
		metrics = metrics[:maxMetricSeries]
	}

	traces := make([]domain.TraceReference, 0, len(a.traces))
	for _, trace := range a.traces {
		traces = append(traces, trace)
	}
	sort.Slice(traces, func(i, j int) bool {
		left := traces[i].Name + "\x00" + traces[i].TraceID + "\x00" + traces[i].SpanID
		right := traces[j].Name + "\x00" + traces[j].TraceID + "\x00" + traces[j].SpanID
		return left < right
	})
	if len(traces) > maxTraceReferences {
		traces = traces[:maxTraceReferences]
	}
	return logs, metrics, traces
}

func (a *aggregation) summary(logs, metrics, traces int) string {
	return fmt.Sprintf(
		"JSONL replay selected %d events: retained %d of %d representative logs from %d log events, %d of %d metric series from %d samples, and %d of %d trace references.",
		a.events,
		logs,
		len(a.logs),
		a.logEvents,
		metrics,
		len(a.metrics),
		a.metricSamples,
		traces,
		len(a.traces),
	)
}

func decodeEvent(line []byte) (Event, error) {
	var event Event
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&event); err != nil {
		return Event{}, fmt.Errorf("decode event: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return Event{}, errors.New("multiple JSON values are not allowed")
		}
		return Event{}, fmt.Errorf("decode event: %w", err)
	}
	return event, nil
}

func validateEvent(event Event) error {
	if event.Timestamp.IsZero() {
		return errors.New("event timestamp is required")
	}
	if strings.TrimSpace(event.ServiceKey) == "" {
		return errors.New("event serviceKey is required")
	}
	if strings.TrimSpace(event.Name) == "" {
		return errors.New("event name is required")
	}
	switch event.Kind {
	case domain.SignalKindLog:
		if strings.TrimSpace(event.Body) == "" {
			return errors.New("log event body is required")
		}
		if len(event.Body) > maxLogBodyBytes {
			return fmt.Errorf("log event body exceeds %d bytes", maxLogBodyBytes)
		}
	case domain.SignalKindMetric:
		if event.Value == nil {
			return errors.New("metric event value is required")
		}
		if math.IsNaN(*event.Value) || math.IsInf(*event.Value, 0) {
			return errors.New("metric event value must be finite")
		}
	case domain.SignalKindSpan:
		if strings.TrimSpace(event.TraceID) == "" {
			return errors.New("span event traceId is required")
		}
	default:
		return fmt.Errorf("unsupported event kind %q; expected log, metric, or span", event.Kind)
	}
	return nil
}

func resolveSourcePath(projectRoot, source string) (string, string, error) {
	if strings.TrimSpace(projectRoot) == "" || strings.TrimSpace(source) == "" {
		return "", "", errors.New("project root and JSONL telemetry source are required")
	}
	root, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", "", fmt.Errorf("resolve project root: %w", err)
	}
	absolutePath := source
	if !filepath.IsAbs(absolutePath) {
		absolutePath = filepath.Join(root, absolutePath)
	}
	absolutePath, err = filepath.Abs(absolutePath)
	if err != nil {
		return "", "", fmt.Errorf("resolve JSONL telemetry source: %w", err)
	}
	relativePath, err := filepath.Rel(root, absolutePath)
	if err != nil {
		return "", "", fmt.Errorf("resolve JSONL telemetry source path: %w", err)
	}
	if outside(relativePath) {
		return "", "", errors.New("JSONL telemetry source must be inside the project root")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", fmt.Errorf("resolve project root symlinks: %w", err)
	}
	resolvedPath, err := filepath.EvalSymlinks(absolutePath)
	if err != nil {
		return "", "", fmt.Errorf("resolve JSONL telemetry source symlinks: %w", err)
	}
	resolvedRelative, err := filepath.Rel(resolvedRoot, resolvedPath)
	if err != nil {
		return "", "", fmt.Errorf("resolve JSONL telemetry source real path: %w", err)
	}
	if outside(resolvedRelative) {
		return "", "", errors.New("JSONL telemetry source must be inside the project root")
	}
	return filepath.ToSlash(relativePath), absolutePath, nil
}

func outside(relativePath string) bool {
	return relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator))
}

func observationID(contentHasher hash.Hash, query string) string {
	hasher := sha256.New()
	_, _ = hasher.Write(contentHasher.Sum(nil))
	_, _ = hasher.Write([]byte{0})
	_, _ = hasher.Write([]byte(query))
	return "observation:" + hex.EncodeToString(hasher.Sum(nil)[:12])
}

func percentile(sorted []float64, quantile float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	index := int(math.Ceil(quantile*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	return sorted[index]
}

func digest(parts ...string) string {
	hasher := sha256.New()
	for _, part := range parts {
		_, _ = hasher.Write([]byte(part))
		_, _ = hasher.Write([]byte{0})
	}
	return hex.EncodeToString(hasher.Sum(nil)[:16])
}

func canonicalMap(values map[string]string) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var builder strings.Builder
	for _, key := range keys {
		builder.WriteString(strconv.Quote(key))
		builder.WriteByte('=')
		builder.WriteString(strconv.Quote(values[key]))
		builder.WriteByte(';')
	}
	return builder.String()
}

func cloneMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

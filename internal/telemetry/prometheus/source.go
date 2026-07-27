package prometheus

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/telemetry"
)

const (
	maxWindow       = 24 * time.Hour
	maxPoints       = 10_000
	maxSeries       = 200
	maxSamples      = 100_000
	maxResponseBody = 8 * 1024 * 1024
)

type Source struct {
	baseURL     string
	bearerToken string
	query       domain.QueryDefinition
	step        time.Duration
	client      *http.Client
	now         func() time.Time
}

func New(
	baseURL string,
	bearerToken string,
	query domain.QueryDefinition,
	step time.Duration,
) *Source {
	return &Source{
		baseURL:     strings.TrimSpace(baseURL),
		bearerToken: bearerToken,
		query:       query,
		step:        step,
		client: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now: time.Now,
	}
}

func (s *Source) CaptureWindow(
	ctx context.Context,
	window telemetry.TimeWindow,
	filter telemetry.Filter,
) (domain.ObservationWindow, error) {
	if err := s.validate(window, filter); err != nil {
		return domain.ObservationWindow{}, err
	}
	endpoint, err := queryRangeEndpoint(s.baseURL)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	form := url.Values{
		"query": {s.query.Query},
		"start": {window.Start.UTC().Format(time.RFC3339Nano)},
		"end":   {window.End.UTC().Format(time.RFC3339Nano)},
		"step":  {strconv.FormatFloat(s.step.Seconds(), 'f', -1, 64)},
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("create Prometheus range query: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if strings.TrimSpace(s.bearerToken) != "" {
		request.Header.Set("Authorization", "Bearer "+s.bearerToken)
	}

	response, err := s.client.Do(request)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("execute Prometheus range query: %w", err)
	}
	defer response.Body.Close()
	body, err := readResponseBody(response.Body)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	var result apiResponse
	if err := decodeResponse(body, &result); err != nil {
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return domain.ObservationWindow{}, fmt.Errorf(
				"Prometheus query failed (HTTP %s): %s",
				response.Status,
				compactBody(body),
			)
		}
		return domain.ObservationWindow{}, fmt.Errorf("decode Prometheus response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 || result.Status != "success" {
		return domain.ObservationWindow{}, prometheusError(response.Status, result, body)
	}
	if result.Data.ResultType != "matrix" {
		return domain.ObservationWindow{}, fmt.Errorf(
			"Prometheus range query returned result type %q; expected matrix",
			result.Data.ResultType,
		)
	}
	if len(result.Data.Result) > maxSeries {
		return domain.ObservationWindow{}, fmt.Errorf(
			"Prometheus range query returned %d series; limit is %d",
			len(result.Data.Result),
			maxSeries,
		)
	}

	metrics, sampleCount, skipped, err := summarize(result.Data.Result, s.query.Name)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	summary := fmt.Sprintf(
		"Prometheus range query returned %d metric series and %d finite samples at %s resolution.",
		len(metrics),
		sampleCount,
		s.step,
	)
	if skipped > 0 {
		summary += fmt.Sprintf(" Skipped %d non-finite samples.", skipped)
	}
	if warnings := compactMessages(result.Warnings); warnings != "" {
		summary += " Warnings: " + warnings
	}
	if infos := compactMessages(result.Infos); infos != "" {
		summary += " Info: " + infos
	}
	queryIdentity := strings.Join([]string{
		endpoint,
		s.query.ID,
		s.query.Query,
		filter.ServiceKey,
		window.Start.UTC().Format(time.RFC3339Nano),
		window.End.UTC().Format(time.RFC3339Nano),
		s.step.String(),
	}, "\x00")
	return domain.ObservationWindow{
		ID:          stableObservationID(queryIdentity),
		ServiceKey:  filter.ServiceKey,
		Provider:    "prometheus",
		StartTime:   window.Start.UTC(),
		EndTime:     window.End.UTC(),
		CapturedAt:  s.now().UTC(),
		Summary:     summary,
		SourceQuery: s.query.Query,
		SourceURL:   endpoint,
		Filters: map[string]string{
			"queryDefinitionId": s.query.ID,
			"queryName":         s.query.Name,
			"serviceKey":        filter.ServiceKey,
			"step":              s.step.String(),
		},
		MetricSummaries: metrics,
	}, nil
}

func (s *Source) validate(window telemetry.TimeWindow, filter telemetry.Filter) error {
	if err := window.Validate(); err != nil {
		return err
	}
	if window.End.Sub(window.Start) > maxWindow {
		return fmt.Errorf("Prometheus query window exceeds %s", maxWindow)
	}
	if strings.TrimSpace(filter.ServiceKey) == "" {
		return errors.New("telemetry service key is required")
	}
	if s.query.Language != domain.QueryLanguagePromQL ||
		strings.TrimSpace(s.query.ID) == "" ||
		strings.TrimSpace(s.query.Name) == "" ||
		strings.TrimSpace(s.query.Query) == "" {
		return errors.New("a cataloged PromQL query definition is required")
	}
	if s.query.ServiceKey != "" && s.query.ServiceKey != filter.ServiceKey {
		return fmt.Errorf(
			"query %q belongs to service %q, not %q",
			s.query.Name,
			s.query.ServiceKey,
			filter.ServiceKey,
		)
	}
	if s.step < time.Second {
		return errors.New("Prometheus query step must be at least 1s")
	}
	points := int(window.End.Sub(window.Start)/s.step) + 1
	if points > maxPoints {
		return fmt.Errorf(
			"Prometheus query requests %d points per series; limit is %d",
			points,
			maxPoints,
		)
	}
	return nil
}

type apiResponse struct {
	Status    string   `json:"status"`
	Data      apiData  `json:"data"`
	ErrorType string   `json:"errorType"`
	Error     string   `json:"error"`
	Warnings  []string `json:"warnings"`
	Infos     []string `json:"infos"`
}

type apiData struct {
	ResultType string      `json:"resultType"`
	Result     []apiSeries `json:"result"`
}

type apiSeries struct {
	Metric     map[string]string   `json:"metric"`
	Values     [][]json.RawMessage `json:"values"`
	Histograms []json.RawMessage   `json:"histograms"`
}

type metricAccumulator struct {
	name      string
	labels    map[string]string
	values    []float64
	sum       float64
	minimum   float64
	maximum   float64
	last      float64
	lastAt    float64
	hasSample bool
}

func summarize(
	series []apiSeries,
	fallbackName string,
) ([]domain.MetricSummary, int, int, error) {
	metrics := make([]domain.MetricSummary, 0, len(series))
	totalSamples := 0
	skipped := 0
	for seriesIndex, item := range series {
		if len(item.Histograms) > 0 {
			return nil, 0, 0, fmt.Errorf(
				"Prometheus series[%d] contains native histogram samples, which are not supported yet",
				seriesIndex,
			)
		}
		name := strings.TrimSpace(item.Metric["__name__"])
		if name == "" {
			name = fallbackName
		}
		labels := cloneLabels(item.Metric)
		delete(labels, "__name__")
		accumulator := metricAccumulator{name: name, labels: labels}
		for sampleIndex, raw := range item.Values {
			totalSamples++
			if totalSamples > maxSamples {
				return nil, 0, 0, fmt.Errorf(
					"Prometheus response exceeds %d samples",
					maxSamples,
				)
			}
			timestamp, value, finite, err := decodeSample(raw)
			if err != nil {
				return nil, 0, 0, fmt.Errorf(
					"Prometheus series[%d] sample[%d]: %w",
					seriesIndex,
					sampleIndex,
					err,
				)
			}
			if !finite {
				skipped++
				continue
			}
			accumulator.add(timestamp, value)
		}
		if accumulator.hasSample {
			metrics = append(metrics, accumulator.result())
		}
	}
	sort.Slice(metrics, func(i, j int) bool {
		left := metrics[i].Name + "\x00" + canonicalLabels(metrics[i].Labels)
		right := metrics[j].Name + "\x00" + canonicalLabels(metrics[j].Labels)
		return left < right
	})
	return metrics, totalSamples - skipped, skipped, nil
}

func (a *metricAccumulator) add(timestamp, value float64) {
	if !a.hasSample {
		a.minimum = value
		a.maximum = value
		a.hasSample = true
	}
	a.values = append(a.values, value)
	a.sum += value
	if value < a.minimum {
		a.minimum = value
	}
	if value > a.maximum {
		a.maximum = value
	}
	if len(a.values) == 1 || timestamp >= a.lastAt {
		a.lastAt = timestamp
		a.last = value
	}
}

func (a *metricAccumulator) result() domain.MetricSummary {
	sort.Float64s(a.values)
	return domain.MetricSummary{
		Name:        a.name,
		Minimum:     a.minimum,
		Maximum:     a.maximum,
		Average:     a.sum / float64(len(a.values)),
		P50:         percentile(a.values, 0.50),
		P95:         percentile(a.values, 0.95),
		Last:        a.last,
		SampleCount: len(a.values),
		Labels:      a.labels,
	}
}

func decodeSample(raw []json.RawMessage) (float64, float64, bool, error) {
	if len(raw) != 2 {
		return 0, 0, false, errors.New("expected [timestamp, value]")
	}
	var timestamp json.Number
	if err := json.Unmarshal(raw[0], &timestamp); err != nil {
		return 0, 0, false, fmt.Errorf("decode timestamp: %w", err)
	}
	timestampValue, err := strconv.ParseFloat(string(timestamp), 64)
	if err != nil || math.IsNaN(timestampValue) || math.IsInf(timestampValue, 0) {
		return 0, 0, false, errors.New("timestamp must be finite")
	}
	var encodedValue string
	if err := json.Unmarshal(raw[1], &encodedValue); err != nil {
		return 0, 0, false, fmt.Errorf("decode value: %w", err)
	}
	value, err := strconv.ParseFloat(encodedValue, 64)
	if err != nil {
		return 0, 0, false, fmt.Errorf("decode value %q: %w", encodedValue, err)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return timestampValue, 0, false, nil
	}
	return timestampValue, value, true, nil
}

func queryRangeEndpoint(baseURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", fmt.Errorf("parse Prometheus URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("Prometheus URL must be an absolute HTTP(S) URL")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("Prometheus URL cannot contain a query string or fragment")
	}
	if parsed.User != nil {
		return "", errors.New("Prometheus URL cannot contain credentials; use an environment variable")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/api/v1/query_range"
	return parsed.String(), nil
}

func readResponseBody(reader io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, maxResponseBody+1))
	if err != nil {
		return nil, fmt.Errorf("read Prometheus response: %w", err)
	}
	if len(body) > maxResponseBody {
		return nil, fmt.Errorf("Prometheus response exceeds %d bytes", maxResponseBody)
	}
	return body, nil
}

func decodeResponse(body []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values are not allowed")
		}
		return err
	}
	return nil
}

func prometheusError(status string, response apiResponse, body []byte) error {
	message := strings.TrimSpace(response.Error)
	if message == "" {
		message = strings.TrimSpace(string(body))
	}
	if len(message) > 1024 {
		message = message[:1024] + "..."
	}
	if response.ErrorType != "" {
		message = response.ErrorType + ": " + message
	}
	return fmt.Errorf("Prometheus query failed (HTTP %s): %s", status, message)
}

func compactBody(body []byte) string {
	message := strings.TrimSpace(string(body))
	if len(message) > 1024 {
		message = message[:1024] + "..."
	}
	return message
}

func compactMessages(messages []string) string {
	if len(messages) > 5 {
		messages = messages[:5]
	}
	compacted := make([]string, 0, len(messages))
	for _, message := range messages {
		message = strings.TrimSpace(message)
		if len(message) > 256 {
			message = message[:256] + "..."
		}
		if message != "" {
			compacted = append(compacted, message)
		}
	}
	return strings.Join(compacted, "; ")
}

func stableObservationID(value string) string {
	sum := sha256.Sum256([]byte(value))
	return "observation:" + hex.EncodeToString(sum[:12])
}

func cloneLabels(labels map[string]string) map[string]string {
	cloned := make(map[string]string, len(labels))
	for key, value := range labels {
		cloned[key] = value
	}
	return cloned
}

func canonicalLabels(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var builder strings.Builder
	for _, key := range keys {
		builder.WriteString(key)
		builder.WriteByte('=')
		builder.WriteString(labels[key])
		builder.WriteByte(0)
	}
	return builder.String()
}

func percentile(sortedValues []float64, quantile float64) float64 {
	index := int(math.Ceil(quantile*float64(len(sortedValues)))) - 1
	if index < 0 {
		index = 0
	}
	return sortedValues[index]
}

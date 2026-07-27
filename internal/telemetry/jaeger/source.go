package jaeger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/telemetry"
)

const (
	maxWindow         = 24 * time.Hour
	maxResults        = 100
	maxQueryBytes     = 8 * 1024
	maxResponseBody   = 8 * 1024 * 1024
	maxAttributes     = 32
	maxAttributeBytes = 2 * 1024
	maxTextBytes      = 2 * 1024
)

type Source struct {
	baseURL     string
	bearerToken string
	query       domain.QueryDefinition
	limit       int
	client      *http.Client
	now         func() time.Time
}

type CatalogQuery struct {
	ServiceName   string            `json:"serviceName"`
	OperationName string            `json:"operationName,omitempty"`
	Attributes    map[string]string `json:"attributes,omitempty"`
}

func New(
	baseURL string,
	bearerToken string,
	query domain.QueryDefinition,
	limit int,
) *Source {
	return &Source{
		baseURL:     strings.TrimSpace(baseURL),
		bearerToken: bearerToken,
		query:       query,
		limit:       limit,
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
	catalogQuery, err := s.validate(window, filter)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	endpoint, err := summariesEndpoint(s.baseURL)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	payload, err := json.Marshal(map[string]any{
		"query": map[string]any{
			"service_name":   catalogQuery.ServiceName,
			"operation_name": catalogQuery.OperationName,
			"attributes":     catalogQuery.Attributes,
			"start_time_min": window.Start.UTC().Format(time.RFC3339Nano),
			"start_time_max": window.End.UTC().Format(time.RFC3339Nano),
			"search_depth":   s.limit,
			"raw_traces":     true,
		},
	})
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint,
		bytes.NewReader(payload),
	)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf(
			"create Jaeger trace-summary request: %w",
			err,
		)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(s.bearerToken) != "" {
		request.Header.Set("Authorization", "Bearer "+s.bearerToken)
	}

	response, err := s.client.Do(request)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf(
			"execute Jaeger trace-summary search: %w",
			err,
		)
	}
	defer response.Body.Close()
	body, err := readResponseBody(response.Body)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return domain.ObservationWindow{}, fmt.Errorf(
			"Jaeger trace-summary search failed (HTTP %s): %s",
			response.Status,
			compactBody(body),
		)
	}
	summaries, err := decodeSummaries(body)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf(
			"decode Jaeger trace-summary response: %w",
			err,
		)
	}
	references, err := summarize(summaries, endpoint, s.limit)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	summary := fmt.Sprintf(
		"Jaeger trace-summary search returned %d traces; retained %d compact references.",
		len(summaries),
		len(references),
	)
	if len(summaries) >= s.limit {
		summary += " Reached the search-depth limit; additional matching traces may exist."
	}
	queryIdentity := strings.Join([]string{
		endpoint,
		s.query.ID,
		s.query.Query,
		filter.ServiceKey,
		window.Start.UTC().Format(time.RFC3339Nano),
		window.End.UTC().Format(time.RFC3339Nano),
		strconv.Itoa(s.limit),
	}, "\x00")
	return domain.ObservationWindow{
		ID:              stableObservationID(queryIdentity),
		ServiceKey:      filter.ServiceKey,
		Provider:        "jaeger",
		StartTime:       window.Start.UTC(),
		EndTime:         window.End.UTC(),
		CapturedAt:      s.now().UTC(),
		Summary:         summary,
		SourceQuery:     s.query.Query,
		SourceURL:       endpoint,
		TraceReferences: references,
		Filters: map[string]string{
			"queryDefinitionId": s.query.ID,
			"searchDepth":       strconv.Itoa(s.limit),
			"serviceName":       catalogQuery.ServiceName,
		},
	}, nil
}

func (s *Source) validate(
	window telemetry.TimeWindow,
	filter telemetry.Filter,
) (CatalogQuery, error) {
	if err := window.Validate(); err != nil {
		return CatalogQuery{}, err
	}
	if window.End.Sub(window.Start) > maxWindow {
		return CatalogQuery{}, fmt.Errorf("Jaeger query window exceeds %s", maxWindow)
	}
	if strings.TrimSpace(filter.ServiceKey) == "" {
		return CatalogQuery{}, errors.New("telemetry service key is required")
	}
	if s.query.Language != domain.QueryLanguageJaeger ||
		strings.TrimSpace(s.query.ID) == "" ||
		strings.TrimSpace(s.query.Name) == "" ||
		strings.TrimSpace(s.query.Query) == "" {
		return CatalogQuery{}, errors.New(
			"a cataloged Jaeger query definition is required",
		)
	}
	if len(s.query.Query) > maxQueryBytes {
		return CatalogQuery{}, fmt.Errorf(
			"Jaeger query definition exceeds %d bytes",
			maxQueryBytes,
		)
	}
	if s.query.ServiceKey != "" && s.query.ServiceKey != filter.ServiceKey {
		return CatalogQuery{}, fmt.Errorf(
			"query %q belongs to service %q, not %q",
			s.query.Name,
			s.query.ServiceKey,
			filter.ServiceKey,
		)
	}
	if s.limit <= 0 || s.limit > maxResults {
		return CatalogQuery{}, fmt.Errorf(
			"Jaeger trace limit must be between 1 and %d",
			maxResults,
		)
	}
	var catalogQuery CatalogQuery
	decoder := json.NewDecoder(strings.NewReader(s.query.Query))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&catalogQuery); err != nil {
		return CatalogQuery{}, fmt.Errorf(
			"decode cataloged Jaeger query: %w",
			err,
		)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return CatalogQuery{}, errors.New(
				"cataloged Jaeger query contains multiple JSON values",
			)
		}
		return CatalogQuery{}, fmt.Errorf(
			"decode cataloged Jaeger query: %w",
			err,
		)
	}
	catalogQuery.ServiceName = strings.TrimSpace(catalogQuery.ServiceName)
	catalogQuery.OperationName = strings.TrimSpace(catalogQuery.OperationName)
	if catalogQuery.ServiceName == "" {
		return CatalogQuery{}, errors.New(
			"cataloged Jaeger query requires serviceName",
		)
	}
	if len(catalogQuery.ServiceName) > maxAttributeBytes ||
		len(catalogQuery.OperationName) > maxAttributeBytes {
		return CatalogQuery{}, fmt.Errorf(
			"Jaeger service or operation name exceeds %d bytes",
			maxAttributeBytes,
		)
	}
	if len(catalogQuery.Attributes) > maxAttributes {
		return CatalogQuery{}, fmt.Errorf(
			"Jaeger query has %d attributes; limit is %d",
			len(catalogQuery.Attributes),
			maxAttributes,
		)
	}
	for key, value := range catalogQuery.Attributes {
		if strings.TrimSpace(key) == "" ||
			strings.TrimSpace(key) != key ||
			len(key) > maxAttributeBytes ||
			len(value) > maxAttributeBytes {
			return CatalogQuery{}, fmt.Errorf(
				"Jaeger query has an invalid or oversized attribute",
			)
		}
	}
	return catalogQuery, nil
}

type apiEnvelope struct {
	Result apiResult       `json:"result"`
	Error  *apiErrorHolder `json:"error,omitempty"`
}

type apiResult struct {
	Summaries []apiSummary `json:"summaries"`
}

type apiErrorHolder struct {
	Message string `json:"message"`
}

type apiSummary struct {
	TraceID              string       `json:"traceId"`
	RootServiceName      string       `json:"rootServiceName"`
	RootOperationName    string       `json:"rootOperationName"`
	MinStartTimeUnixNano string       `json:"minStartTimeUnixNano"`
	MaxEndTimeUnixNano   string       `json:"maxEndTimeUnixNano"`
	SpanCount            int          `json:"spanCount"`
	ErrorSpanCount       int          `json:"errorSpanCount"`
	OrphanSpanCount      int          `json:"orphanSpanCount"`
	Services             []apiService `json:"services"`
}

type apiService struct {
	Name           string `json:"name"`
	SpanCount      int    `json:"spanCount"`
	ErrorSpanCount int    `json:"errorSpanCount"`
}

func decodeSummaries(body []byte) ([]apiSummary, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	var summaries []apiSummary
	for {
		var envelope apiEnvelope
		if err := decoder.Decode(&envelope); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		if envelope.Error != nil {
			return nil, errors.New(strings.TrimSpace(envelope.Error.Message))
		}
		summaries = append(summaries, envelope.Result.Summaries...)
		if len(summaries) > maxResults {
			return nil, fmt.Errorf(
				"Jaeger returned more than %d trace summaries",
				maxResults,
			)
		}
	}
	return summaries, nil
}

func summarize(
	summaries []apiSummary,
	endpoint string,
	limit int,
) ([]domain.TraceReference, error) {
	seen := make(map[string]struct{}, len(summaries))
	references := make([]domain.TraceReference, 0, min(len(summaries), limit))
	for index, summary := range summaries {
		if len(references) >= limit {
			break
		}
		traceID := strings.TrimSpace(summary.TraceID)
		if !validHexID(traceID, 16, 32) {
			return nil, fmt.Errorf(
				"Jaeger summary[%d] has invalid trace ID %q",
				index,
				traceID,
			)
		}
		if _, exists := seen[traceID]; exists {
			continue
		}
		seen[traceID] = struct{}{}
		duration := ""
		if summary.MinStartTimeUnixNano != "" &&
			summary.MaxEndTimeUnixNano != "" {
			start, startErr := strconv.ParseUint(
				summary.MinStartTimeUnixNano,
				10,
				64,
			)
			end, endErr := strconv.ParseUint(
				summary.MaxEndTimeUnixNano,
				10,
				64,
			)
			if startErr != nil || endErr != nil || end < start {
				return nil, fmt.Errorf(
					"Jaeger summary[%d] has invalid nanosecond timestamps",
					index,
				)
			}
			duration = time.Duration(end - start).String()
		}
		parts := []string{
			fmt.Sprintf(
				"%d span(s), %d error span(s), %d orphan span(s)",
				summary.SpanCount,
				summary.ErrorSpanCount,
				summary.OrphanSpanCount,
			),
		}
		if duration != "" {
			parts = append(parts, "duration "+duration)
		}
		if serviceSummary := summarizeServices(summary.Services); serviceSummary != "" {
			parts = append(parts, serviceSummary)
		}
		references = append(references, domain.TraceReference{
			Name: truncateUTF8(
				firstNonEmpty(
					summary.RootOperationName,
					summary.RootServiceName,
					"trace",
				),
				maxTextBytes,
			),
			TraceID: traceID,
			URL:     traceURL(endpoint, traceID),
			Summary: truncateUTF8(strings.Join(parts, "; "), maxTextBytes),
		})
	}
	return references, nil
}

func summarizeServices(services []apiService) string {
	if len(services) == 0 {
		return ""
	}
	if len(services) > 10 {
		services = services[:10]
	}
	parts := make([]string, 0, len(services))
	for _, service := range services {
		name := strings.TrimSpace(service.Name)
		if name == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf(
			"%s:%d spans/%d errors",
			name,
			service.SpanCount,
			service.ErrorSpanCount,
		))
	}
	if len(parts) == 0 {
		return ""
	}
	return "services " + strings.Join(parts, ", ")
}

func summariesEndpoint(baseURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", fmt.Errorf("parse Jaeger URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" {
		return "", errors.New("Jaeger URL must be an absolute HTTP(S) URL")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("Jaeger URL cannot contain a query string or fragment")
	}
	if parsed.User != nil {
		return "", errors.New(
			"Jaeger URL cannot contain credentials; use an environment variable",
		)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/api/v3/trace-summaries"
	return parsed.String(), nil
}

func traceURL(endpoint string, traceID string) string {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	parsed.Path = strings.TrimSuffix(parsed.Path, "/api/v3/trace-summaries") +
		"/api/v3/traces/" + traceID
	parsed.RawQuery = ""
	return parsed.String()
}

func readResponseBody(reader io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, maxResponseBody+1))
	if err != nil {
		return nil, fmt.Errorf("read Jaeger response: %w", err)
	}
	if len(body) > maxResponseBody {
		return nil, fmt.Errorf("Jaeger response exceeds %d bytes", maxResponseBody)
	}
	return body, nil
}

func compactBody(body []byte) string {
	message := strings.TrimSpace(string(body))
	if len(message) > 1024 {
		message = message[:1024] + "..."
	}
	return message
}

func stableObservationID(value string) string {
	sum := sha256.Sum256([]byte(value))
	return "observation:" + hex.EncodeToString(sum[:12])
}

func validHexID(value string, minimum int, maximum int) bool {
	if len(value) < minimum || len(value) > maximum || len(value)%2 != 0 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func truncateUTF8(value string, maximum int) string {
	if len(value) <= maximum {
		return value
	}
	if maximum <= 3 {
		return strings.Repeat(".", maximum)
	}
	truncated := []byte(value)[:maximum-3]
	for !utf8.Valid(truncated) {
		truncated = truncated[:len(truncated)-1]
	}
	return string(truncated) + "..."
}

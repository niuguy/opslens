package tempo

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
	maxWindow       = 24 * time.Hour
	maxResults      = 100
	maxQueryBytes   = 8 * 1024
	maxResponseBody = 8 * 1024 * 1024
	maxTextBytes    = 2 * 1024
)

type Authentication struct {
	BearerToken string
	TenantID    string
}

type Source struct {
	baseURL string
	auth    Authentication
	query   domain.QueryDefinition
	limit   int
	client  *http.Client
	now     func() time.Time
}

func New(
	baseURL string,
	auth Authentication,
	query domain.QueryDefinition,
	limit int,
) *Source {
	return &Source{
		baseURL: strings.TrimSpace(baseURL),
		auth:    auth,
		query:   query,
		limit:   limit,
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
	endpoint, err := searchEndpoint(s.baseURL)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	requestURL, err := url.Parse(endpoint)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf(
			"parse Tempo search endpoint: %w",
			err,
		)
	}
	parameters := requestURL.Query()
	parameters.Set("q", s.query.Query)
	parameters.Set("start", strconv.FormatInt(window.Start.UTC().Unix(), 10))
	parameters.Set("end", strconv.FormatInt(window.End.UTC().Unix(), 10))
	parameters.Set("limit", strconv.Itoa(s.limit))
	requestURL.RawQuery = parameters.Encode()
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		requestURL.String(),
		nil,
	)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf(
			"create Tempo search request: %w",
			err,
		)
	}
	request.Header.Set("Accept", "application/json")
	if strings.TrimSpace(s.auth.BearerToken) != "" {
		request.Header.Set("Authorization", "Bearer "+s.auth.BearerToken)
	}
	if strings.TrimSpace(s.auth.TenantID) != "" {
		request.Header.Set("X-Scope-OrgID", s.auth.TenantID)
	}

	response, err := s.client.Do(request)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf(
			"execute Tempo trace search: %w",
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
			"Tempo trace search failed (HTTP %s): %s",
			response.Status,
			compactBody(body),
		)
	}
	var result apiResponse
	if err := decodeResponse(body, &result); err != nil {
		return domain.ObservationWindow{}, fmt.Errorf(
			"decode Tempo trace search response: %w",
			err,
		)
	}
	references, err := summarize(result.Traces, endpoint, s.limit)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	summary := fmt.Sprintf(
		"Tempo TraceQL search returned %d traces; retained %d compact references.",
		len(result.Traces),
		len(references),
	)
	if len(result.Traces) >= s.limit {
		summary += " Reached the result limit; additional matching traces may exist."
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
		Provider:        "tempo",
		StartTime:       window.Start.UTC(),
		EndTime:         window.End.UTC(),
		CapturedAt:      s.now().UTC(),
		Summary:         summary,
		SourceQuery:     s.query.Query,
		SourceURL:       endpoint,
		TraceReferences: references,
		Filters: map[string]string{
			"queryDefinitionId": s.query.ID,
			"limit":             strconv.Itoa(s.limit),
		},
	}, nil
}

func (s *Source) validate(
	window telemetry.TimeWindow,
	filter telemetry.Filter,
) error {
	if err := window.Validate(); err != nil {
		return err
	}
	if window.End.Sub(window.Start) > maxWindow {
		return fmt.Errorf("Tempo query window exceeds %s", maxWindow)
	}
	if strings.TrimSpace(filter.ServiceKey) == "" {
		return errors.New("telemetry service key is required")
	}
	if s.query.Language != domain.QueryLanguageTraceQL ||
		strings.TrimSpace(s.query.ID) == "" ||
		strings.TrimSpace(s.query.Name) == "" ||
		strings.TrimSpace(s.query.Query) == "" {
		return errors.New("a cataloged TraceQL query definition is required")
	}
	if len(s.query.Query) > maxQueryBytes {
		return fmt.Errorf("TraceQL query exceeds %d bytes", maxQueryBytes)
	}
	if s.query.ServiceKey != "" && s.query.ServiceKey != filter.ServiceKey {
		return fmt.Errorf(
			"query %q belongs to service %q, not %q",
			s.query.Name,
			s.query.ServiceKey,
			filter.ServiceKey,
		)
	}
	if s.limit <= 0 || s.limit > maxResults {
		return fmt.Errorf(
			"Tempo trace limit must be between 1 and %d",
			maxResults,
		)
	}
	return nil
}

type apiResponse struct {
	Traces []apiTrace `json:"traces"`
}

type apiTrace struct {
	TraceID           string       `json:"traceID"`
	RootServiceName   string       `json:"rootServiceName"`
	RootTraceName     string       `json:"rootTraceName"`
	StartTimeUnixNano json.Number  `json:"startTimeUnixNano"`
	DurationMs        float64      `json:"durationMs"`
	SpanSets          []apiSpanSet `json:"spanSets"`
}

type apiSpanSet struct {
	Spans   []apiSpan `json:"spans"`
	Matched int       `json:"matched"`
}

type apiSpan struct {
	SpanID string `json:"spanID"`
}

func summarize(
	traces []apiTrace,
	endpoint string,
	limit int,
) ([]domain.TraceReference, error) {
	if len(traces) > maxResults {
		return nil, fmt.Errorf(
			"Tempo returned %d traces; response limit is %d",
			len(traces),
			maxResults,
		)
	}
	seen := make(map[string]struct{}, len(traces))
	references := make([]domain.TraceReference, 0, min(len(traces), limit))
	for index, trace := range traces {
		if len(references) >= limit {
			break
		}
		traceID := strings.TrimSpace(trace.TraceID)
		if !validHexID(traceID, 16, 32) {
			return nil, fmt.Errorf(
				"Tempo trace[%d] has invalid trace ID %q",
				index,
				traceID,
			)
		}
		if _, exists := seen[traceID]; exists {
			continue
		}
		seen[traceID] = struct{}{}
		spanID := ""
		matched := 0
		for _, spanSet := range trace.SpanSets {
			matched += spanSet.Matched
			if spanID == "" && len(spanSet.Spans) > 0 {
				candidate := strings.TrimSpace(spanSet.Spans[0].SpanID)
				if candidate != "" && !validHexID(candidate, 16, 16) {
					return nil, fmt.Errorf(
						"Tempo trace[%d] has invalid span ID %q",
						index,
						candidate,
					)
				}
				spanID = candidate
			}
		}
		name := firstNonEmpty(trace.RootTraceName, trace.RootServiceName, "trace")
		parts := make([]string, 0, 3)
		if strings.TrimSpace(trace.RootServiceName) != "" {
			parts = append(parts, "root service "+strings.TrimSpace(trace.RootServiceName))
		}
		if trace.DurationMs >= 0 {
			parts = append(parts, fmt.Sprintf("duration %.3fms", trace.DurationMs))
		}
		if matched > 0 {
			parts = append(parts, fmt.Sprintf("%d matched span(s)", matched))
		}
		references = append(references, domain.TraceReference{
			Name:    truncateUTF8(name, maxTextBytes),
			TraceID: traceID,
			SpanID:  spanID,
			URL:     traceURL(endpoint, traceID),
			Summary: truncateUTF8(strings.Join(parts, "; "), maxTextBytes),
		})
	}
	return references, nil
}

func searchEndpoint(baseURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", fmt.Errorf("parse Tempo URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" {
		return "", errors.New("Tempo URL must be an absolute HTTP(S) URL")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("Tempo URL cannot contain a query string or fragment")
	}
	if parsed.User != nil {
		return "", errors.New(
			"Tempo URL cannot contain credentials; use an environment variable",
		)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/api/search"
	return parsed.String(), nil
}

func traceURL(endpoint string, traceID string) string {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	parsed.Path = strings.TrimSuffix(parsed.Path, "/api/search") +
		"/api/traces/" + traceID
	parsed.RawQuery = ""
	return parsed.String()
}

func readResponseBody(reader io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, maxResponseBody+1))
	if err != nil {
		return nil, fmt.Errorf("read Tempo response: %w", err)
	}
	if len(body) > maxResponseBody {
		return nil, fmt.Errorf("Tempo response exceeds %d bytes", maxResponseBody)
	}
	return body, nil
}

func decodeResponse(body []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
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

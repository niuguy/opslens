package loki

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
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/telemetry"
)

const (
	maxWindow             = 24 * time.Hour
	maxStreams            = 200
	maxEntries            = 5_000
	maxRepresentativeLogs = 50
	maxLogBodyBytes       = 16 * 1024
	maxQueryBytes         = 8 * 1024
	maxResponseBody       = 8 * 1024 * 1024
)

type Authentication struct {
	BearerToken string
	TenantID    string
	Username    string
	Password    string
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
	endpoint, err := queryRangeEndpoint(s.baseURL)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	requestURL, err := url.Parse(endpoint)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("parse Loki query endpoint: %w", err)
	}
	parameters := requestURL.Query()
	parameters.Set("query", s.query.Query)
	parameters.Set("start", window.Start.UTC().Format(time.RFC3339Nano))
	parameters.Set("end", window.End.UTC().Format(time.RFC3339Nano))
	parameters.Set("direction", "forward")
	parameters.Set("limit", strconv.Itoa(s.limit))
	requestURL.RawQuery = parameters.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("create Loki range query: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	if strings.TrimSpace(s.auth.BearerToken) != "" {
		request.Header.Set("Authorization", "Bearer "+s.auth.BearerToken)
	}
	if strings.TrimSpace(s.auth.Username) != "" {
		request.SetBasicAuth(s.auth.Username, s.auth.Password)
	}
	if strings.TrimSpace(s.auth.TenantID) != "" {
		request.Header.Set("X-Scope-OrgID", s.auth.TenantID)
	}

	response, err := s.client.Do(request)
	if err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("execute Loki range query: %w", err)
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
				"Loki query failed (HTTP %s): %s",
				response.Status,
				compactBody(body),
			)
		}
		return domain.ObservationWindow{}, fmt.Errorf("decode Loki response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 || result.Status != "success" {
		return domain.ObservationWindow{}, lokiError(response.Status, result, body)
	}
	if result.Data.ResultType != "streams" {
		return domain.ObservationWindow{}, fmt.Errorf(
			"Loki log query returned result type %q; expected streams",
			result.Data.ResultType,
		)
	}
	if len(result.Data.Result) > maxStreams {
		return domain.ObservationWindow{}, fmt.Errorf(
			"Loki query returned %d streams; limit is %d",
			len(result.Data.Result),
			maxStreams,
		)
	}

	logs, entryCount, groupCount, truncated, err := summarize(
		result.Data.Result,
		s.query.Name,
		s.limit,
	)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	summary := fmt.Sprintf(
		"Loki range query returned %d log entries across %d streams; retained %d of %d fingerprint groups.",
		entryCount,
		len(result.Data.Result),
		len(logs),
		groupCount,
	)
	if truncated > 0 {
		summary += fmt.Sprintf(" Truncated %d oversized log lines.", truncated)
	}
	if entryCount == s.limit {
		summary += " Reached the entry limit; additional matching logs may exist."
	}
	if warnings := compactMessages(result.Warnings); warnings != "" {
		summary += " Warnings: " + warnings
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
		ID:          stableObservationID(queryIdentity),
		ServiceKey:  filter.ServiceKey,
		Provider:    "loki",
		StartTime:   window.Start.UTC(),
		EndTime:     window.End.UTC(),
		CapturedAt:  s.now().UTC(),
		Summary:     summary,
		SourceQuery: s.query.Query,
		SourceURL:   endpoint,
		Filters: map[string]string{
			"direction":         "forward",
			"limit":             strconv.Itoa(s.limit),
			"queryDefinitionId": s.query.ID,
			"queryName":         s.query.Name,
			"serviceKey":        filter.ServiceKey,
		},
		RepresentativeLogs: logs,
	}, nil
}

func (s *Source) validate(window telemetry.TimeWindow, filter telemetry.Filter) error {
	if err := window.Validate(); err != nil {
		return err
	}
	if window.End.Sub(window.Start) > maxWindow {
		return fmt.Errorf("Loki query window exceeds %s", maxWindow)
	}
	if strings.TrimSpace(filter.ServiceKey) == "" {
		return errors.New("telemetry service key is required")
	}
	if s.query.Language != domain.QueryLanguageLogQL ||
		strings.TrimSpace(s.query.ID) == "" ||
		strings.TrimSpace(s.query.Name) == "" ||
		strings.TrimSpace(s.query.Query) == "" {
		return errors.New("a cataloged LogQL query definition is required")
	}
	if len(s.query.Query) > maxQueryBytes {
		return fmt.Errorf("LogQL query exceeds %d bytes", maxQueryBytes)
	}
	if s.query.ServiceKey != "" && s.query.ServiceKey != filter.ServiceKey {
		return fmt.Errorf(
			"query %q belongs to service %q, not %q",
			s.query.Name,
			s.query.ServiceKey,
			filter.ServiceKey,
		)
	}
	if s.limit <= 0 || s.limit > maxEntries {
		return fmt.Errorf("Loki entry limit must be between 1 and %d", maxEntries)
	}
	bearer := strings.TrimSpace(s.auth.BearerToken) != ""
	username := strings.TrimSpace(s.auth.Username) != ""
	password := strings.TrimSpace(s.auth.Password) != ""
	if username != password {
		return errors.New("Loki basic-auth username and password must be configured together")
	}
	if bearer && username {
		return errors.New("Loki bearer and basic authentication cannot be configured together")
	}
	return nil
}

type apiResponse struct {
	Status    string   `json:"status"`
	Data      apiData  `json:"data"`
	ErrorType string   `json:"errorType"`
	Error     string   `json:"error"`
	Warnings  []string `json:"warnings"`
}

type apiData struct {
	ResultType string      `json:"resultType"`
	Result     []apiStream `json:"result"`
}

type apiStream struct {
	Stream map[string]string   `json:"stream"`
	Values [][]json.RawMessage `json:"values"`
}

type groupedLog struct {
	log domain.LogObservation
}

func summarize(
	streams []apiStream,
	fallbackName string,
	requestLimit int,
) ([]domain.LogObservation, int, int, int, error) {
	groups := make(map[string]*groupedLog)
	entryCount := 0
	truncated := 0
	for streamIndex, stream := range streams {
		for entryIndex, raw := range stream.Values {
			entryCount++
			if entryCount > requestLimit || entryCount > maxEntries {
				return nil, 0, 0, 0, fmt.Errorf(
					"Loki response exceeds the requested %d-entry limit",
					requestLimit,
				)
			}
			timestamp, body, metadata, err := decodeEntry(raw)
			if err != nil {
				return nil, 0, 0, 0, fmt.Errorf(
					"Loki stream[%d] entry[%d]: %w",
					streamIndex,
					entryIndex,
					err,
				)
			}
			fingerprintBody := body
			if len(body) > maxLogBodyBytes {
				body = truncateUTF8(body, maxLogBodyBytes)
				truncated++
			}
			attributes := cloneMap(stream.Stream)
			for key, value := range metadata {
				attributes[key] = value
			}
			name := firstNonEmpty(
				attributes["signal"],
				attributes["event_name"],
				fallbackName,
			)
			severity := strings.ToUpper(firstNonEmpty(
				attributes["severity"],
				attributes["level"],
				attributes["detected_level"],
			))
			fingerprint := digest(name, severity, fingerprintBody, canonicalMap(attributes))
			existing, found := groups[fingerprint]
			if !found {
				groups[fingerprint] = &groupedLog{log: domain.LogObservation{
					Timestamp:   timestamp,
					Name:        name,
					Severity:    severity,
					Body:        body,
					Fingerprint: fingerprint,
					Count:       1,
					Attributes:  attributes,
				}}
				continue
			}
			existing.log.Count++
			if timestamp.Before(existing.log.Timestamp) {
				existing.log.Timestamp = timestamp
			}
		}
	}
	logs := make([]domain.LogObservation, 0, len(groups))
	for _, group := range groups {
		logs = append(logs, group.log)
	}
	sort.Slice(logs, func(i, j int) bool {
		if logs[i].Timestamp.Equal(logs[j].Timestamp) {
			return logs[i].Fingerprint < logs[j].Fingerprint
		}
		return logs[i].Timestamp.Before(logs[j].Timestamp)
	})
	groupCount := len(logs)
	if len(logs) > maxRepresentativeLogs {
		logs = logs[:maxRepresentativeLogs]
	}
	return logs, entryCount, groupCount, truncated, nil
}

func decodeEntry(raw []json.RawMessage) (time.Time, string, map[string]string, error) {
	if len(raw) != 2 && len(raw) != 3 {
		return time.Time{}, "", nil, errors.New(
			"expected [nanosecond timestamp, log line, optional structured metadata]",
		)
	}
	var encodedTimestamp string
	if err := json.Unmarshal(raw[0], &encodedTimestamp); err != nil {
		return time.Time{}, "", nil, fmt.Errorf("decode timestamp: %w", err)
	}
	nanoseconds, err := strconv.ParseInt(encodedTimestamp, 10, 64)
	if err != nil {
		return time.Time{}, "", nil, fmt.Errorf(
			"decode nanosecond timestamp %q: %w",
			encodedTimestamp,
			err,
		)
	}
	var line string
	if err := json.Unmarshal(raw[1], &line); err != nil {
		return time.Time{}, "", nil, fmt.Errorf("decode log line: %w", err)
	}
	metadata := map[string]string{}
	if len(raw) == 3 {
		if err := json.Unmarshal(raw[2], &metadata); err != nil {
			return time.Time{}, "", nil, fmt.Errorf("decode structured metadata: %w", err)
		}
	}
	return time.Unix(0, nanoseconds).UTC(), line, metadata, nil
}

func queryRangeEndpoint(baseURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", fmt.Errorf("parse Loki URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("Loki URL must be an absolute HTTP(S) URL")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("Loki URL cannot contain a query string or fragment")
	}
	if parsed.User != nil {
		return "", errors.New("Loki URL cannot contain credentials; use environment variables")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/loki/api/v1/query_range"
	return parsed.String(), nil
}

func readResponseBody(reader io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, maxResponseBody+1))
	if err != nil {
		return nil, fmt.Errorf("read Loki response: %w", err)
	}
	if len(body) > maxResponseBody {
		return nil, fmt.Errorf("Loki response exceeds %d bytes", maxResponseBody)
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

func lokiError(status string, response apiResponse, body []byte) error {
	message := strings.TrimSpace(response.Error)
	if message == "" {
		message = compactBody(body)
	}
	if response.ErrorType != "" {
		message = response.ErrorType + ": " + message
	}
	return fmt.Errorf("Loki query failed (HTTP %s): %s", status, message)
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

func digest(parts ...string) string {
	hasher := sha256.New()
	for _, part := range parts {
		_, _ = hasher.Write([]byte(part))
		_, _ = hasher.Write([]byte{0})
	}
	return hex.EncodeToString(hasher.Sum(nil)[:16])
}

func cloneMap(values map[string]string) map[string]string {
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func canonicalMap(values map[string]string) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var builder strings.Builder
	for _, key := range keys {
		builder.WriteString(key)
		builder.WriteByte('=')
		builder.WriteString(values[key])
		builder.WriteByte(0)
	}
	return builder.String()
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

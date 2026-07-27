package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/catalog"
	"github.com/niuguy/opslens/internal/config"
	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/investigation"
	storesqlite "github.com/niuguy/opslens/internal/store/sqlite"
)

const liveGrafanaE2EEnvironment = "OPSLENS_LIVE_GRAFANA_E2E"

func TestOpsLensLiveInvestigationViaGrafanaLoki(t *testing.T) {
	if os.Getenv(liveGrafanaE2EEnvironment) != "1" {
		t.Skip("set OPSLENS_LIVE_GRAFANA_E2E=1 to use local Grafana, Loki, and OpenAI")
	}
	if strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) == "" {
		t.Fatal("OPENAI_API_KEY is required for the live investigation E2E test")
	}

	lokiURL := environmentOrDefault(
		"OPSLENS_LIVE_LOKI_URL",
		"http://localhost:3100",
	)
	grafanaURL := environmentOrDefault(
		"OPSLENS_LIVE_GRAFANA_URL",
		"http://localhost:3000",
	)
	grafanaLokiURL := strings.TrimRight(grafanaURL, "/") +
		"/api/datasources/proxy/uid/" +
		environmentOrDefault("OPSLENS_LIVE_GRAFANA_LOKI_UID", "local-loki")
	client := &http.Client{Timeout: 10 * time.Second}
	requireLiveEndpoint(t, client, strings.TrimRight(lokiURL, "/")+"/ready")
	requireLiveEndpoint(t, client, strings.TrimRight(grafanaURL, "/")+"/api/health")
	requireLiveEndpoint(
		t,
		client,
		grafanaLokiURL+"/loki/api/v1/labels?since=1h",
	)

	now := time.Now().UTC()
	start := now.Add(-2 * time.Minute).Truncate(time.Second)
	end := now.Add(2 * time.Minute).Truncate(time.Second)
	marker := fmt.Sprintf("opslens-live-%d", now.UnixNano())
	query := fmt.Sprintf(
		`{opslens_run=%q} |= "payment connection refused"`,
		marker,
	)
	pushLiveLokiFixture(t, client, lokiURL, marker, now)
	waitForLiveLokiFixture(t, client, grafanaLokiURL, query, start, end, marker)

	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}

	environment := liveInvestigationEnvironment()
	project := createE2EProject(t)
	runBinary(t, binary, repoRoot, environment, "init", project)
	configureLiveInvestigation(t, project, grafanaLokiURL)
	writeLiveInvestigationCatalog(t, project, query)
	runBinary(t, binary, project, environment, "catalog", "build")

	prompt := fmt.Sprintf(
		"Investigate a payment connection refused alert for service "+
			"opslens-e2e/payment. The incident window is %s through %s. "+
			"Search the catalog first, then run its exact checked-in Loki query. "+
			"Report only observed evidence, mention marker %s, and leave incident "+
			"or issue creation to me.",
		start.Format(time.RFC3339),
		end.Format(time.RFC3339),
		marker,
	)
	output := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "--json", prompt,
	)
	var first struct {
		Session domain.InvestigationSession `json:"session"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(output), &first); err != nil {
		t.Fatalf("decode live investigation: %v\n%s", err, output)
	}
	if first.Session.Status != domain.InvestigationSessionActive ||
		first.Run.StopReason != "complete" ||
		first.Run.ToolCalls < 2 ||
		!strings.Contains(first.Run.Text, marker) {
		t.Fatalf("unexpected live investigation: %+v", first)
	}

	detail := loadLiveInvestigationDetail(
		t,
		binary,
		project,
		environment,
		first.Session.ID,
	)
	assertLiveInvestigationTools(
		t,
		detail.ToolExecutions,
		start,
		end,
		marker,
	)
	assertNoPromotedLiveObservations(t, project)

	followUpOutput := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "-s", first.Session.ID, "--json",
		"Using the evidence already in this session, state what was observed and "+
			"what remains unproven. Include the exact run marker and do not create records.",
	)
	var followUp struct {
		Session domain.InvestigationSession `json:"session"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(followUpOutput), &followUp); err != nil {
		t.Fatalf("decode live investigation follow-up: %v\n%s", err, followUpOutput)
	}
	if followUp.Session.ID != first.Session.ID ||
		followUp.Run.StopReason != "complete" ||
		!strings.Contains(followUp.Run.Text, marker) {
		t.Fatalf("unexpected live investigation follow-up: %+v", followUp)
	}
	afterFollowUp := loadLiveInvestigationDetail(
		t,
		binary,
		project,
		environment,
		first.Session.ID,
	)
	if len(afterFollowUp.Messages) <= len(detail.Messages) {
		t.Fatalf(
			"follow-up did not extend durable history: before=%d after=%d",
			len(detail.Messages),
			len(afterFollowUp.Messages),
		)
	}
	assertNoPromotedLiveObservations(t, project)

	emptyMarker := fmt.Sprintf("opslens-empty-%d", time.Now().UnixNano())
	emptyQuery := fmt.Sprintf(
		`{opslens_run=%q} |= "payment connection refused"`,
		emptyMarker,
	)
	writeLiveInvestigationCatalog(t, project, emptyQuery)
	runBinary(t, binary, project, environment, "catalog", "build")
	emptyOutput := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "--json",
		fmt.Sprintf(
			"Investigate service opslens-e2e/payment between %s and %s. "+
				"Search the catalog first and run the exact Loki query. "+
				"Be explicit if no matching logs are observed, and do not create records.",
			start.Format(time.RFC3339),
			end.Format(time.RFC3339),
		),
	)
	var emptyResult struct {
		Session domain.InvestigationSession `json:"session"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(emptyOutput), &emptyResult); err != nil {
		t.Fatalf("decode empty-evidence investigation: %v\n%s", err, emptyOutput)
	}
	if emptyResult.Run.StopReason != "complete" ||
		emptyResult.Run.ToolCalls < 2 {
		t.Fatalf("unexpected empty-evidence investigation: %+v", emptyResult)
	}
	emptyDetail := loadLiveInvestigationDetail(
		t,
		binary,
		project,
		environment,
		emptyResult.Session.ID,
	)
	emptyLoki := requiredSucceededTool(
		t,
		emptyDetail.ToolExecutions,
		"query_loki",
	)
	requiredSucceededTool(t, emptyDetail.ToolExecutions, "search_catalog")
	if !strings.Contains(string(emptyLoki.Result), "0 log entries") ||
		strings.Contains(string(emptyLoki.Result), marker) ||
		strings.Contains(emptyResult.Run.Text, marker) {
		t.Fatalf(
			"empty investigation reused or invented evidence: run=%+v result=%s",
			emptyResult.Run,
			emptyLoki.Result,
		)
	}
	assertNoPromotedLiveObservations(t, project)
}

type liveInvestigationDetail struct {
	Messages       []domain.InvestigationMessage       `json:"messages"`
	ToolExecutions []domain.InvestigationToolExecution `json:"toolExecutions"`
}

func loadLiveInvestigationDetail(
	t *testing.T,
	binary string,
	project string,
	environment []string,
	sessionID string,
) liveInvestigationDetail {
	t.Helper()
	output := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "show", sessionID, "--json",
	)
	var detail liveInvestigationDetail
	if err := json.Unmarshal([]byte(output), &detail); err != nil {
		t.Fatalf("decode live investigation detail: %v\n%s", err, output)
	}
	return detail
}

func assertLiveInvestigationTools(
	t *testing.T,
	executions []domain.InvestigationToolExecution,
	expectedStart time.Time,
	expectedEnd time.Time,
	marker string,
) {
	t.Helper()
	var catalogSucceeded bool
	var lokiExecution *domain.InvestigationToolExecution
	for index := range executions {
		execution := &executions[index]
		if execution.Status != domain.ToolExecutionSucceeded {
			t.Fatalf("live tool failed: %+v", execution)
		}
		switch execution.ToolName {
		case "search_catalog":
			catalogSucceeded = true
		case "query_loki":
			if lokiExecution != nil {
				t.Fatalf("agent queried Loki more than once: %+v", executions)
			}
			lokiExecution = execution
		}
	}
	if !catalogSucceeded || lokiExecution == nil {
		t.Fatalf("expected catalog-first Loki trajectory: %+v", executions)
	}
	var arguments struct {
		Service string `json:"service"`
		Query   string `json:"query"`
		Start   string `json:"start"`
		End     string `json:"end"`
	}
	if err := json.Unmarshal(lokiExecution.Arguments, &arguments); err != nil {
		t.Fatalf("decode Loki tool arguments: %v", err)
	}
	start, err := time.Parse(time.RFC3339, arguments.Start)
	if err != nil {
		t.Fatalf("parse Loki start: %v", err)
	}
	end, err := time.Parse(time.RFC3339, arguments.End)
	if err != nil {
		t.Fatalf("parse Loki end: %v", err)
	}
	if arguments.Service != "opslens-e2e/payment" ||
		arguments.Query != "live payment connection errors" ||
		start.Before(expectedStart) ||
		end.After(expectedEnd) ||
		end.Sub(start) > time.Hour ||
		!strings.Contains(string(lokiExecution.Result), marker) {
		t.Fatalf(
			"unexpected bounded Loki execution: args=%+v result=%s",
			arguments,
			lokiExecution.Result,
		)
	}
}

func requiredSucceededTool(
	t *testing.T,
	executions []domain.InvestigationToolExecution,
	name string,
) domain.InvestigationToolExecution {
	t.Helper()
	for _, execution := range executions {
		if execution.ToolName == name {
			if execution.Status != domain.ToolExecutionSucceeded {
				t.Fatalf("tool %s did not succeed: %+v", name, execution)
			}
			return execution
		}
	}
	t.Fatalf("tool %s was not executed: %+v", name, executions)
	return domain.InvestigationToolExecution{}
}

func assertNoPromotedLiveObservations(t *testing.T, project string) {
	t.Helper()
	cfg, root, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	db, err := storesqlite.Open(config.DatabasePath(root, cfg))
	if err != nil {
		t.Fatal(err)
	}
	observations, err := db.ObservationWindows(t.Context(), domain.ObservationFilter{
		WorkspaceID: cfg.Catalog.WorkspaceID,
		ProjectID:   cfg.Catalog.ProjectID,
	})
	if closeErr := db.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(observations) != 0 {
		t.Fatalf("agent query unexpectedly promoted observations: %+v", observations)
	}
}

func configureLiveInvestigation(
	t *testing.T,
	project string,
	grafanaLokiURL string,
) {
	t.Helper()
	cfg, root, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Observability.Loki.URL = grafanaLokiURL
	if model := strings.TrimSpace(os.Getenv("OPSLENS_LIVE_OPENAI_MODEL")); model != "" {
		cfg.Models.Agent.Model = model
	}
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(config.ConfigPath(root), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeLiveInvestigationCatalog(
	t *testing.T,
	project string,
	query string,
) {
	t.Helper()
	manifest := catalog.Manifest{
		Version: catalog.ManifestVersion,
		Services: []catalog.ManifestService{{
			Namespace: "opslens-e2e",
			Name:      "payment",
			Signals: []catalog.ManifestSignal{{
				Kind:     domain.SignalKindLog,
				Name:     "payment_connection_refused",
				Severity: "ERROR",
			}},
			Queries: []catalog.ManifestQuery{{
				Name:     "live payment connection errors",
				Language: domain.QueryLanguageLogQL,
				Provider: "loki",
				Purpose:  "incident",
				Query:    query,
			}},
		}},
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(
		filepath.Join(project, "opslens.catalog.json"),
		encoded,
		0o600,
	); err != nil {
		t.Fatal(err)
	}
}

func pushLiveLokiFixture(
	t *testing.T,
	client *http.Client,
	lokiURL string,
	marker string,
	now time.Time,
) {
	t.Helper()
	payload := map[string]any{
		"streams": []any{
			map[string]any{
				"stream": map[string]string{
					"service_name": "payment",
					"signal":       "payment_connection_refused",
					"level":        "error",
					"opslens_run":  marker,
				},
				"values": [][]string{
					{
						strconv.FormatInt(now.Add(-20*time.Second).UnixNano(), 10),
						"payment connection refused marker=" + marker,
					},
					{
						strconv.FormatInt(now.Add(-10*time.Second).UnixNano(), 10),
						"payment connection refused marker=" + marker,
					},
				},
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		strings.TrimRight(lokiURL, "/")+"/loki/api/v1/push",
		bytes.NewReader(body),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("push live Loki fixture: %v", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		t.Fatalf(
			"push live Loki fixture: HTTP %s: %s",
			response.Status,
			responseBody,
		)
	}
}

func waitForLiveLokiFixture(
	t *testing.T,
	client *http.Client,
	grafanaLokiURL string,
	query string,
	start time.Time,
	end time.Time,
	marker string,
) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for {
		request, err := http.NewRequestWithContext(
			ctx,
			http.MethodGet,
			strings.TrimRight(grafanaLokiURL, "/")+
				"/loki/api/v1/query_range",
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		values := request.URL.Query()
		values.Set("query", query)
		values.Set("start", start.Format(time.RFC3339Nano))
		values.Set("end", end.Format(time.RFC3339Nano))
		values.Set("limit", "10")
		request.URL.RawQuery = values.Encode()
		response, err := client.Do(request)
		if err == nil {
			body, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if readErr == nil &&
				response.StatusCode >= 200 &&
				response.StatusCode < 300 &&
				strings.Contains(string(body), marker) {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("live Loki fixture was not queryable through Grafana: %v", ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func requireLiveEndpoint(
	t *testing.T,
	client *http.Client,
	endpoint string,
) {
	t.Helper()
	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		endpoint,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("live endpoint %s: %v", endpoint, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		t.Fatalf("live endpoint %s: HTTP %s: %s", endpoint, response.Status, body)
	}
}

func liveInvestigationEnvironment() []string {
	environment := os.Environ()
	for _, name := range []string{
		"LOKI_BEARER_TOKEN",
		"LOKI_TENANT_ID",
		"LOKI_USERNAME",
		"LOKI_PASSWORD",
	} {
		environment = setEnvironment(environment, name, "")
	}
	return environment
}

func environmentOrDefault(name string, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

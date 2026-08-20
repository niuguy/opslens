package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/niuguy/opslens/internal/config"
	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/evaluation"
	"github.com/niuguy/opslens/internal/ingest"
	"github.com/niuguy/opslens/internal/investigation"
	playbookpkg "github.com/niuguy/opslens/internal/playbook"
	storesqlite "github.com/niuguy/opslens/internal/store/sqlite"
	"github.com/niuguy/opslens/internal/testutil"
)

func TestOpsLensBinaryStructuredPlaybookWorkflow(t *testing.T) {
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	project := t.TempDir()
	runBinary(t, binary, repoRoot, os.Environ(), "init", project)
	source := filepath.Join(
		repoRoot,
		"examples",
		"demo",
		"playbooks",
		"payment-unreachable.opslens-playbook.yaml",
	)
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	targetDir := filepath.Join(project, "playbooks")
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(targetDir, filepath.Base(source))
	if err := os.WriteFile(target, data, 0o600); err != nil {
		t.Fatal(err)
	}

	validateJSON := runBinary(
		t,
		binary,
		project,
		os.Environ(),
		"playbook",
		"validate",
		"playbooks",
		"--json",
	)
	var validations []playbookpkg.ValidationResult
	if err := json.Unmarshal([]byte(validateJSON), &validations); err != nil {
		t.Fatalf("decode playbook validation: %v\n%s", err, validateJSON)
	}
	if len(validations) != 1 ||
		validations[0].ID != "payment-unreachable" ||
		validations[0].Queries != 2 {
		t.Fatalf("unexpected validations: %+v", validations)
	}
	ingestOutput := runBinary(
		t,
		binary,
		project,
		os.Environ(),
		"ingest",
		"playbooks",
		"--no-embeddings",
	)
	if !strings.Contains(ingestOutput, "1 indexed") {
		t.Fatalf("unexpected playbook ingestion:\n%s", ingestOutput)
	}
	searchJSON := runBinary(
		t,
		binary,
		project,
		os.Environ(),
		"search",
		"--mode",
		"lexical",
		"--evidence-kind",
		"query",
		"--service",
		"shop/checkout",
		"--json",
		"playbook-payment-errors",
	)
	var results []domain.SearchResult
	if err := json.Unmarshal([]byte(searchJSON), &results); err != nil {
		t.Fatalf("decode playbook query search: %v\n%s", err, searchJSON)
	}
	if len(results) == 0 ||
		results[0].Path != "playbooks/payment-unreachable.opslens-playbook.yaml" ||
		results[0].EvidenceKind != domain.EvidenceKindQuery ||
		!strings.Contains(results[0].Content, "Query: playbook-payment-errors") {
		t.Fatalf("unexpected playbook query results: %+v", results)
	}
}

func TestOpsLensBinaryVersionMetadata(t *testing.T) {
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command(
		"go",
		"build",
		"-trimpath",
		"-buildvcs=false",
		"-ldflags",
		"-s -w -X main.version=v0.1.0 -X main.commit=abc1234 -X main.buildDate=2026-07-27T12:00:00Z",
		"-o",
		binary,
		"./cmd/opslens",
	)
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build versioned opslens: %v\n%s", err, output)
	}
	output := runBinary(
		t,
		binary,
		repoRoot,
		os.Environ(),
		"--version",
	)
	want := "opslens v0.1.0 (commit=abc1234, built=2026-07-27T12:00:00Z)\n"
	if output != want {
		t.Fatalf("version output = %q, want %q", output, want)
	}
}

func TestOpsLensBinaryUnifiedTerminalPresentation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("terminal presentation coverage requires a Unix pseudo-terminal")
	}
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	project := t.TempDir()
	runBinary(t, binary, repoRoot, os.Environ(), "init", project)

	terminalOutput, err := runBinaryPTY(
		t,
		binary,
		project,
		os.Environ(),
		"stats",
	)
	if err != nil {
		t.Fatalf("terminal stats: %v\n%s", err, terminalOutput)
	}
	for _, expected := range []string{
		"OpsLens",
		"opslens stats",
		"Documents: 0",
		"Search evidence: 0",
	} {
		if !strings.Contains(terminalOutput, expected) {
			t.Fatalf("terminal presentation missing %q:\n%s", expected, terminalOutput)
		}
	}

	plainOutput := runBinary(t, binary, project, os.Environ(), "stats")
	if strings.Contains(plainOutput, "\x1b[") ||
		strings.Contains(plainOutput, "OpsLens ·") ||
		!strings.HasPrefix(plainOutput, "Documents: 0\n") {
		t.Fatalf("non-terminal output changed:\n%q", plainOutput)
	}

	errorOutput, err := runBinaryPTY(
		t,
		binary,
		t.TempDir(),
		os.Environ(),
		"doctor",
	)
	if err == nil ||
		!strings.Contains(errorOutput, "opslens doctor failed") ||
		!strings.Contains(errorOutput, "run `opslens init`") ||
		strings.Contains(errorOutput, "error: no .opslens") {
		t.Fatalf("unexpected terminal error presentation: err=%v\n%s", err, errorOutput)
	}

	uiCommand := exec.Command(binary, "ui", "--no-open", "--port", "0")
	uiCommand.Dir = project
	uiCommand.Env = os.Environ()
	terminal, err := pty.Start(uiCommand)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	lineResult := make(chan string, 1)
	lineError := make(chan error, 1)
	go func() {
		line, readErr := bufio.NewReader(terminal).ReadString('\n')
		if readErr != nil {
			lineError <- readErr
			return
		}
		lineResult <- line
	}()
	var startupLine string
	select {
	case startupLine = <-lineResult:
	case readErr := <-lineError:
		_ = uiCommand.Process.Kill()
		t.Fatalf("read ui startup: %v", readErr)
	case <-time.After(5 * time.Second):
		_ = uiCommand.Process.Kill()
		t.Fatal("ui startup URL was not streamed to the terminal")
	}
	uiURL := strings.TrimSpace(strings.TrimPrefix(startupLine, "OpsLens UI: "))
	if !strings.HasPrefix(uiURL, "http://127.0.0.1:") {
		_ = uiCommand.Process.Kill()
		t.Fatalf("unexpected ui startup line %q", startupLine)
	}
	health, err := http.Get(uiURL + "/api/v1/health")
	if err != nil {
		_ = uiCommand.Process.Kill()
		t.Fatalf("query ui health: %v", err)
	}
	health.Body.Close()
	if health.StatusCode != http.StatusOK {
		_ = uiCommand.Process.Kill()
		t.Fatalf("ui health status = %d, want 200", health.StatusCode)
	}
	if _, err := terminal.Write([]byte{3}); err != nil {
		_ = uiCommand.Process.Kill()
		t.Fatalf("stop ui: %v", err)
	}
	if err := uiCommand.Wait(); err != nil {
		t.Fatalf("wait for ui shutdown: %v", err)
	}
}

func TestOpsLensBinaryInvestigatesExistingIncidentWithoutCatalog(t *testing.T) {
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	project := t.TempDir()
	environment := os.Environ()
	runBinary(t, binary, repoRoot, environment, "init", project)
	runBinary(
		t,
		binary,
		project,
		environment,
		"incident", "create", "Checkout unavailable",
		"--id", "incident-existing",
		"--summary", "Payment requests are timing out.",
	)
	startJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv",
		"--incident", "incident-existing",
		"--record-only",
		"--json",
		"payment connection refused",
	)
	var started investigation.SessionStartResult
	if err := json.Unmarshal([]byte(startJSON), &started); err != nil {
		t.Fatalf("decode linked investigation: %v\n%s", err, startJSON)
	}
	if started.Session.IncidentID != "incident-existing" {
		t.Fatalf("investigation was not linked: %+v", started.Session)
	}

	showJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "show", started.Session.ID,
		"--json",
	)
	var investigationView struct {
		Session   domain.InvestigationSession   `json:"session"`
		Incidents []domain.Incident             `json:"incidents"`
		Outcomes  []domain.InvestigationOutcome `json:"outcomes"`
	}
	if err := json.Unmarshal([]byte(showJSON), &investigationView); err != nil {
		t.Fatalf("decode investigation detail: %v\n%s", err, showJSON)
	}
	if len(investigationView.Incidents) != 1 ||
		investigationView.Incidents[0].ID != "incident-existing" ||
		len(investigationView.Outcomes) != 0 {
		t.Fatalf("unexpected active investigation links: %+v", investigationView)
	}

	incidentJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"incident", "show", "incident-existing",
		"--json",
	)
	var incidentView struct {
		Investigations []domain.InvestigationSession `json:"investigations"`
	}
	if err := json.Unmarshal([]byte(incidentJSON), &incidentView); err != nil {
		t.Fatalf("decode incident detail: %v\n%s", err, incidentJSON)
	}
	if len(incidentView.Investigations) != 1 ||
		incidentView.Investigations[0].ID != started.Session.ID {
		t.Fatalf("incident did not expose investigation: %+v", incidentView)
	}

	resolutionJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "resolve", started.Session.ID,
		"--as", "incident",
		"--json",
	)
	var resolution investigation.ResolutionResult
	if err := json.Unmarshal([]byte(resolutionJSON), &resolution); err != nil {
		t.Fatalf("decode investigation resolution: %v\n%s", err, resolutionJSON)
	}
	if resolution.Incident == nil ||
		resolution.Incident.ID != "incident-existing" ||
		len(resolution.Outcomes) != 1 {
		t.Fatalf("existing incident was not reused: %+v", resolution)
	}
	incidentsJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"incident", "list",
		"--json",
	)
	var incidents []domain.Incident
	if err := json.Unmarshal([]byte(incidentsJSON), &incidents); err != nil {
		t.Fatalf("decode incident list: %v\n%s", err, incidentsJSON)
	}
	if len(incidents) != 1 {
		t.Fatalf("resolution duplicated existing incident: %+v", incidents)
	}

	updatedJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"incident", "update", "incident-existing",
		"--severity", "critical",
		"--service", "shop/checkout",
		"--service", "shop/payment",
		"--summary", "Checkout cannot reach the payment endpoint.",
		"--json",
	)
	var updated struct {
		Incident domain.Incident `json:"incident"`
	}
	if err := json.Unmarshal([]byte(updatedJSON), &updated); err != nil {
		t.Fatalf("decode incident update: %v\n%s", err, updatedJSON)
	}
	if updated.Incident.Severity != domain.IncidentSeverityCritical ||
		len(updated.Incident.AffectedServices) != 2 {
		t.Fatalf("unexpected incident update: %+v", updated)
	}
	noteJSON := runBinaryWithInput(
		t,
		binary,
		project,
		environment,
		"Rolled back the payment endpoint configuration.\n",
		"incident", "note", "incident-existing",
		"--kind", "mitigation",
		"--json",
	)
	var note struct {
		Note domain.IncidentNote `json:"note"`
	}
	if err := json.Unmarshal([]byte(noteJSON), &note); err != nil {
		t.Fatalf("decode incident note: %v\n%s", err, noteJSON)
	}
	if note.Note.Kind != domain.IncidentNoteMitigation {
		t.Fatalf("unexpected incident note: %+v", note)
	}
	incidentJSON = runBinary(
		t,
		binary,
		project,
		environment,
		"incident", "show", "incident-existing",
		"--json",
	)
	var managedIncident struct {
		Incident domain.Incident       `json:"incident"`
		Notes    []domain.IncidentNote `json:"notes"`
	}
	if err := json.Unmarshal([]byte(incidentJSON), &managedIncident); err != nil {
		t.Fatalf("decode managed incident: %v\n%s", err, incidentJSON)
	}
	if len(managedIncident.Notes) != 1 ||
		managedIncident.Incident.Severity != domain.IncidentSeverityCritical {
		t.Fatalf("managed incident state was not retained: %+v", managedIncident)
	}
	searchJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "incident",
		"--json",
		"rolled back payment endpoint",
	)
	var searchResults []domain.SearchResult
	if err := json.Unmarshal([]byte(searchJSON), &searchResults); err != nil {
		t.Fatalf("decode incident history search: %v\n%s", err, searchJSON)
	}
	if len(searchResults) != 1 ||
		searchResults[0].DocumentID != "incident-existing" {
		t.Fatalf("incident note was not searchable: %+v", searchResults)
	}
}

func TestOpsLensBinaryInvestigationLoopHardening(t *testing.T) {
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	environment := environmentWith("OPENAI_API_KEY", testutil.TestAPIKey)
	project := createE2EProject(t)
	runBinary(t, binary, repoRoot, environment, "init", project)
	configureE2EProviders(t, project, fakeOpenAI.URL(), "", "")
	runBinary(t, binary, project, environment, "ingest", "--no-embeddings")

	stdout, stderr := runBinaryStreams(
		t,
		binary,
		project,
		environment,
		"inv",
		"--once",
		"exercise loop hardening for payment connection refused",
	)
	if !strings.Contains(stdout, testutil.TestLoopFinalAnswer) ||
		!strings.Contains(stdout, "Agent: 6 turn(s), 5 tool call(s)") {
		t.Fatalf("unexpected loop-hardening stdout:\n%s", stdout)
	}
	for _, expected := range []string{
		"Investigating (turn 1/6)...",
		"Finished search_runbooks (succeeded).",
		"Finished search_runbooks (failed).",
		"Synthesizing findings (turn 6/6)...",
		"Investigation complete.",
	} {
		if !strings.Contains(stderr, expected) {
			t.Fatalf("progress output missing %q:\n%s", expected, stderr)
		}
	}

	detailJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv",
		"show",
		"latest",
		"--json",
	)
	var detail struct {
		ToolExecutions []domain.InvestigationToolExecution `json:"toolExecutions"`
	}
	if err := json.Unmarshal([]byte(detailJSON), &detail); err != nil {
		t.Fatalf("decode loop-hardening audit: %v\n%s", err, detailJSON)
	}
	if len(detail.ToolExecutions) != 5 ||
		detail.ToolExecutions[0].Status != domain.ToolExecutionSucceeded {
		t.Fatalf("unexpected loop-hardening audit: %+v", detail.ToolExecutions)
	}
	for _, execution := range detail.ToolExecutions[1:] {
		if execution.Status != domain.ToolExecutionFailed ||
			!strings.Contains(execution.Error, "identical arguments") {
			t.Fatalf("duplicate tool call was not rejected: %+v", execution)
		}
	}
}

func TestOpsLensBinaryInteractiveInvestigationChat(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("interactive PTY coverage requires a Unix pseudo-terminal")
	}
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	environment := environmentWith("OPENAI_API_KEY", testutil.TestAPIKey)
	project := createE2EProject(t)
	runBinary(t, binary, repoRoot, environment, "init", project)
	configureE2EProviders(t, project, fakeOpenAI.URL(), "", "")
	runBinary(t, binary, project, environment, "ingest", "--no-embeddings")

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		ctx,
		binary,
	)
	cmd.Dir = project
	cmd.Env = environment
	terminal, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	if err := pty.Setsize(terminal, &pty.Winsize{Rows: 32, Cols: 120}); err != nil {
		t.Fatal(err)
	}
	chunks := make(chan string, 128)
	go func() {
		defer close(chunks)
		buffer := make([]byte, 4096)
		for {
			count, readErr := terminal.Read(buffer)
			if count > 0 {
				chunks <- string(buffer[:count])
			}
			if readErr != nil {
				return
			}
		}
	}()
	output := waitForInteractiveText(
		t,
		chunks,
		"",
		"New investigation",
	)
	if _, err := terminal.Write([]byte("payment connection refused\r")); err != nil {
		t.Fatal(err)
	}
	output = waitForInteractiveText(
		t,
		chunks,
		output,
		"The runbook points to payment-service reachability",
	)
	if _, err := terminal.Write([]byte("/sessions\r")); err != nil {
		t.Fatal(err)
	}
	output = waitForInteractiveText(t, chunks, output, "Recent investigations (1)")
	if _, err := terminal.Write([]byte("Could DNS be involved?\r")); err != nil {
		t.Fatal(err)
	}
	output = waitForInteractiveText(t, chunks, output, "DNS remains a hypothesis")
	output = waitForInteractiveText(t, chunks, output, "1. Keep this investigation as a session only")
	if _, err := terminal.Write([]byte("1\r")); err != nil {
		t.Fatal(err)
	}
	output = waitForInteractiveText(t, chunks, output, "Outcome recorded")
	if _, err := terminal.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("interactive investigation: %v\noutput:\n%s", err, output)
	}

	listJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv",
		"list",
		"--json",
	)
	var sessions []domain.InvestigationSession
	if err := json.Unmarshal([]byte(listJSON), &sessions); err != nil || len(sessions) != 1 {
		t.Fatalf("decode interactive investigation list: %v\n%s", err, listJSON)
	}
	detailJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv",
		"show",
		sessions[0].ID,
		"--json",
	)
	var detail struct {
		Session        domain.InvestigationSession         `json:"session"`
		Messages       []domain.InvestigationMessage       `json:"messages"`
		ToolExecutions []domain.InvestigationToolExecution `json:"toolExecutions"`
	}
	if err := json.Unmarshal([]byte(detailJSON), &detail); err != nil {
		t.Fatalf("decode interactive investigation: %v\n%s", err, detailJSON)
	}
	if len(detail.Messages) < 8 || len(detail.ToolExecutions) != 2 {
		t.Fatalf("interactive trajectory was not persisted: %+v", detail)
	}
	if detail.Session.Status != domain.InvestigationSessionCompleted {
		t.Fatalf("numbered session-only outcome was not persisted: %+v", detail.Session)
	}
	if detail.ToolExecutions[0].RunID == detail.ToolExecutions[1].RunID {
		t.Fatalf("interactive turns share a run ID: %+v", detail.ToolExecutions)
	}
}

func TestOpsLensBinaryTraceWorkflow(t *testing.T) {
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	tempoRequests := 0
	fakeTempo := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		tempoRequests++
		if request.Method != http.MethodGet ||
			request.URL.Path != "/api/search" ||
			request.URL.Query().Get("q") != `{ status = error }` {
			t.Errorf("unexpected Tempo request: %s %s %v",
				request.Method,
				request.URL.Path,
				request.URL.Query(),
			)
		}
		fmt.Fprint(writer, `{"traces":[{
		  "traceID":"0123456789abcdef0123456789abcdef",
		  "rootServiceName":"payment",
		  "rootTraceName":"POST /charge",
		  "durationMs":80
		}]}`)
	}))
	defer fakeTempo.Close()
	jaegerRequests := 0
	fakeJaeger := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		jaegerRequests++
		if request.Method != http.MethodPost ||
			request.URL.Path != "/api/v3/trace-summaries" {
			t.Errorf("unexpected Jaeger request: %s %s", request.Method, request.URL.Path)
		}
		fmt.Fprint(writer, `{"result":{"summaries":[{
		  "traceId":"fedcba9876543210fedcba9876543210",
		  "rootServiceName":"payment",
		  "rootOperationName":"POST /charge",
		  "spanCount":6,
		  "errorSpanCount":1
		}]}}`)
	}))
	defer fakeJaeger.Close()
	environment := environmentWith("OPENAI_API_KEY", testutil.TestAPIKey)
	project := t.TempDir()
	runBinary(t, binary, repoRoot, environment, "init", project)

	cfg, root, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Providers["openai"] = config.Provider{
		URL:                       fakeOpenAI.URL(),
		APIKeyEnvironmentVariable: "OPENAI_API_KEY",
	}
	cfg.Models.Agent = config.ModelSelection{
		Provider: "openai",
		Model:    testutil.TestResponseModel,
	}
	cfg.Observability.Tempo.URL = fakeTempo.URL
	cfg.Observability.Jaeger.URL = fakeJaeger.URL
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(config.ConfigPath(root), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "version": 1,
  "services": [{
    "namespace": "shop",
    "name": "payment",
    "signals": [{"kind":"span","name":"POST /charge"}],
    "queries": [
      {
        "name":"failed payment traces",
        "language":"traceql",
        "provider":"tempo",
        "purpose":"incident",
        "query":"{ status = error }"
      },
      {
        "name":"failed payment summaries",
        "language":"jaeger",
        "provider":"jaeger",
        "purpose":"incident",
        "query":"{\"serviceName\":\"payment\",\"attributes\":{\"error\":\"true\"}}"
      }
    ]
  }]
}`
	if err := os.WriteFile(
		filepath.Join(project, "opslens.catalog.json"),
		[]byte(manifest+"\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	runBinary(t, binary, project, environment, "catalog", "build")

	for _, capture := range []struct {
		command  string
		query    string
		id       string
		provider string
	}{
		{
			command:  "query-tempo",
			query:    "failed payment traces",
			id:       "tempo-e2e",
			provider: "tempo",
		},
		{
			command:  "query-jaeger",
			query:    "failed payment summaries",
			id:       "jaeger-e2e",
			provider: "jaeger",
		},
	} {
		output := runBinary(
			t,
			binary,
			project,
			environment,
			"telemetry", capture.command,
			"--query", capture.query,
			"--service", "shop/payment",
			"--start", "2026-07-26T09:00:00Z",
			"--end", "2026-07-26T09:01:00Z",
			"--id", capture.id,
			"--json",
		)
		var observation domain.ObservationWindow
		if err := json.Unmarshal([]byte(output), &observation); err != nil {
			t.Fatalf("decode %s E2E observation: %v\n%s", capture.provider, err, output)
		}
		if observation.Provider != capture.provider ||
			len(observation.TraceReferences) != 1 ||
			len(observation.UnmatchedSignals) != 0 {
			t.Fatalf("unexpected %s E2E observation: %+v", capture.provider, observation)
		}
	}
	agentJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "--json",
		"Query live Tempo for failed payment traces now.",
	)
	var agentResult struct {
		Run investigation.RunResult `json:"run"`
	}
	if err := json.Unmarshal([]byte(agentJSON), &agentResult); err != nil {
		t.Fatalf("decode trace agent E2E: %v\n%s", err, agentJSON)
	}
	if agentResult.Run.Text != testutil.TestLiveTracesAnswer ||
		agentResult.Run.ToolCalls != 1 ||
		tempoRequests != 2 ||
		jaegerRequests != 1 {
		t.Fatalf(
			"unexpected trace E2E: tempo=%d jaeger=%d run=%+v",
			tempoRequests,
			jaegerRequests,
			agentResult.Run,
		)
	}
}

func TestOpsLensBinaryOpenAIWorkflow(t *testing.T) {
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	evaluationJSON := runBinary(
		t,
		binary,
		repoRoot,
		os.Environ(),
		"eval", "investigation", "eval/investigations.json",
	)
	var evaluationReport evaluation.InvestigationReport
	if err := json.Unmarshal(
		[]byte(evaluationJSON),
		&evaluationReport,
	); err != nil {
		t.Fatalf(
			"decode investigation evaluation: %v\n%s",
			err,
			evaluationJSON,
		)
	}
	if !evaluationReport.Passed ||
		evaluationReport.Summary.Scenarios != 3 ||
		evaluationReport.Summary.PassedChecks != evaluationReport.Summary.Checks ||
		evaluationReport.Summary.Score != 1 {
		t.Fatalf("unexpected investigation evaluation: %+v", evaluationReport)
	}

	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	prometheusRequests := 0
	fakePrometheus := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		prometheusRequests++
		if request.Method != http.MethodPost ||
			request.URL.Path != "/api/v1/query_range" ||
			request.Header.Get("Authorization") != "Bearer e2e-prometheus-token" {
			t.Errorf("unexpected Prometheus request: %s %s auth=%q",
				request.Method,
				request.URL.Path,
				request.Header.Get("Authorization"),
			)
		}
		if err := request.ParseForm(); err != nil {
			t.Error(err)
		}
		if request.Form.Get("query") != "sum(rate(payment_request_failures_total[5m]))" {
			t.Errorf("unexpected Prometheus query: %v", request.Form)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{
  "status": "success",
  "data": {
    "resultType": "matrix",
    "result": [{
      "metric": {"__name__": "payment_request_failures_total", "status": "unavailable"},
      "values": [[1785056400, "3"], [1785056430, "9"], [1785056460, "6"]]
    }]
  }
}`)
	}))
	defer fakePrometheus.Close()
	lokiRequests := 0
	fakeLoki := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		lokiRequests++
		if request.Method != http.MethodGet ||
			request.URL.Path != "/loki/api/v1/query_range" ||
			request.Header.Get("Authorization") != "Bearer e2e-loki-token" ||
			request.Header.Get("X-Scope-OrgID") != "e2e-tenant" {
			t.Errorf("unexpected Loki request: %s %s auth=%q tenant=%q",
				request.Method,
				request.URL.Path,
				request.Header.Get("Authorization"),
				request.Header.Get("X-Scope-OrgID"),
			)
		}
		query := request.URL.Query()
		if query.Get("query") != `{service_name="payment"} |= "connection refused"` ||
			query.Get("direction") != "forward" ||
			query.Get("limit") != "100" {
			t.Errorf("unexpected Loki query: %v", query)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{
  "status": "success",
  "data": {
    "resultType": "streams",
    "result": [{
      "stream": {
        "service_name": "payment",
        "signal": "payment_connection_refused",
        "level": "error"
      },
      "values": [
        ["1785056400000000000", "payment connection refused", {"cluster": "eu"}],
        ["1785056430000000000", "payment connection refused", {"cluster": "eu"}]
      ]
    }]
  }
}`)
	}))
	defer fakeLoki.Close()
	environment := environmentWith("OPENAI_API_KEY", testutil.TestAPIKey)
	environment = setEnvironment(
		environment,
		"PROMETHEUS_BEARER_TOKEN",
		"e2e-prometheus-token",
	)
	environment = setEnvironment(environment, "LOKI_BEARER_TOKEN", "e2e-loki-token")
	environment = setEnvironment(environment, "LOKI_TENANT_ID", "e2e-tenant")
	environment = setEnvironment(environment, "LOKI_USERNAME", "")
	environment = setEnvironment(environment, "LOKI_PASSWORD", "")

	project := createE2EProject(t)
	initOutput := runBinary(t, binary, repoRoot, environment, "init", project)
	for _, expected := range []string{
		"Initialized OpsLens",
		`export OPENAI_API_KEY="your-api-key"`,
		"opslens ingest runbooks --dry-run",
		"  opslens\n",
	} {
		if !strings.Contains(initOutput, expected) {
			t.Fatalf("init output missing %q:\n%s", expected, initOutput)
		}
	}
	investigationJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv",
		"--json",
		"--record-only",
		"payment connection refused token=e2e-secret",
	)
	var investigationStart investigation.SessionStartResult
	if err := json.Unmarshal([]byte(investigationJSON), &investigationStart); err != nil {
		t.Fatalf("decode investigation intake: %v\n%s", err, investigationJSON)
	}
	if investigationStart.Session.Status != domain.InvestigationSessionActive ||
		investigationStart.Intake.Redactions != 1 ||
		strings.Contains(investigationStart.Intake.Text, "e2e-secret") {
		t.Fatalf("unexpected investigation intake: %+v", investigationStart)
	}
	configureE2EProviders(
		t,
		project,
		fakeOpenAI.URL(),
		fakePrometheus.URL,
		fakeLoki.URL,
	)
	if err := os.WriteFile(
		filepath.Join(project, ".opslensignore"),
		[]byte("generated/\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(project, ".env"),
		[]byte("TOKEN=e2e_ingest_secret_marker\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, "generated"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(project, "generated", "ignored.md"),
		[]byte("e2e_generated_ignore_marker\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	dryRunJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"ingest", "--dry-run", "--json",
	)
	if strings.Contains(dryRunJSON, "e2e_ingest_secret_marker") {
		t.Fatalf("dry-run exposed sensitive contents:\n%s", dryRunJSON)
	}
	var selection ingest.Selection
	if err := json.Unmarshal([]byte(dryRunJSON), &selection); err != nil {
		t.Fatalf("decode ingest dry-run: %v\n%s", err, dryRunJSON)
	}
	selectionStatuses := make(map[string]ingest.FileStatus, len(selection.Files))
	for _, decision := range selection.Files {
		selectionStatuses[decision.Path] = decision.Status
	}
	if selectionStatuses[".env"] != ingest.FileSensitive ||
		selectionStatuses["generated/"] != ingest.FileIgnored {
		t.Fatalf("unexpected ingest selection: %+v", selection.Files)
	}
	if counts := fakeOpenAI.Counts(); counts.Embeddings != 0 ||
		counts.Responses != 0 ||
		counts.Models != 0 {
		t.Fatalf("ingest dry-run called OpenAI: %+v", counts)
	}

	doctor := runBinary(t, binary, project, environment, "doctor")
	if !strings.Contains(doctor, "ok  openai") ||
		!strings.Contains(doctor, testutil.TestEmbeddingModel) ||
		!strings.Contains(doctor, testutil.TestResponseModel) {
		t.Fatalf("unexpected doctor output:\n%s", doctor)
	}

	firstIngest := runBinary(t, binary, project, environment, "ingest", "--batch-size", "1")
	if !strings.Contains(firstIngest, "2 indexed, 0 unchanged, 2 chunks") {
		t.Fatalf("unexpected first ingest output:\n%s", firstIngest)
	}
	embeddingRequestsAfterFirstIngest := fakeOpenAI.Counts().Embeddings

	secondIngest := runBinary(t, binary, project, environment, "ingest", "--batch-size", "1")
	if !strings.Contains(secondIngest, "0 indexed, 2 unchanged, 0 chunks") {
		t.Fatalf("unexpected second ingest output:\n%s", secondIngest)
	}
	if got := fakeOpenAI.Counts().Embeddings; got != embeddingRequestsAfterFirstIngest {
		t.Fatalf("second ingest re-embedded unchanged files: before=%d after=%d", embeddingRequestsAfterFirstIngest, got)
	}

	stats := runBinary(t, binary, project, environment, "stats")
	if !strings.Contains(stats, "Documents: 2\nChunks: 2\nEmbedded chunks: 2") {
		t.Fatalf("unexpected stats:\n%s", stats)
	}

	searchOutput := runBinary(t, binary, project, environment,
		"search", "--mode", "hybrid", "--json", "checkout cannot reach payment")
	var results []domain.SearchResult
	if err := json.Unmarshal([]byte(searchOutput), &results); err != nil {
		t.Fatalf("decode search JSON: %v\n%s", err, searchOutput)
	}
	if len(results) == 0 || results[0].Path != "runbooks/payment-unreachable.md" {
		t.Fatalf("unexpected search results: %+v", results)
	}

	answer := runBinary(t, binary, project, environment,
		"ask", "--mode", "hybrid", "What should the operator inspect first?")
	if !strings.Contains(answer, testutil.TestAnswer) ||
		!strings.Contains(answer, "[1] runbooks/payment-unreachable.md:") {
		t.Fatalf("unexpected answer:\n%s", answer)
	}
	if input := fakeOpenAI.LastResponseInput(); !strings.Contains(input, "PAYMENT_SERVICE_ADDR") {
		t.Fatalf("retrieved evidence was not sent to Responses API:\n%s", input)
	}

	agentJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv",
		"--json",
		"payment connection refused",
	)
	var agentResult struct {
		Session domain.InvestigationSession `json:"session"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(agentJSON), &agentResult); err != nil {
		t.Fatalf("decode investigation agent result: %v\n%s", err, agentJSON)
	}
	if agentResult.Run.Text != testutil.TestAgentAnswer ||
		agentResult.Run.Turns != 2 ||
		agentResult.Run.ToolCalls != 1 {
		t.Fatalf("unexpected investigation agent result: %+v", agentResult)
	}
	activeSessionsJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "list",
		"--status", "active",
		"--json",
	)
	var activeSessions []domain.InvestigationSession
	if err := json.Unmarshal([]byte(activeSessionsJSON), &activeSessions); err != nil {
		t.Fatalf("decode active investigation list: %v\n%s", err, activeSessionsJSON)
	}
	if len(activeSessions) != 2 ||
		activeSessions[0].ID != agentResult.Session.ID {
		t.Fatalf("unexpected active investigation ordering: %+v", activeSessions)
	}
	latestJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "show", "latest",
		"--json",
	)
	var latestDetail struct {
		Session        domain.InvestigationSession         `json:"session"`
		Messages       []domain.InvestigationMessage       `json:"messages"`
		ToolExecutions []domain.InvestigationToolExecution `json:"toolExecutions"`
	}
	if err := json.Unmarshal([]byte(latestJSON), &latestDetail); err != nil {
		t.Fatalf("decode latest investigation: %v\n%s", err, latestJSON)
	}
	if latestDetail.Session.ID != agentResult.Session.ID ||
		len(latestDetail.Messages) != 4 ||
		len(latestDetail.ToolExecutions) != 1 {
		t.Fatalf("unexpected latest investigation: %+v", latestDetail)
	}
	followUpJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv",
		"--json",
		"-s",
		"latest",
		"Could DNS be involved?",
	)
	var followUpResult struct {
		Message domain.InvestigationMessage `json:"message"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(followUpJSON), &followUpResult); err != nil {
		t.Fatalf("decode investigation follow-up result: %v\n%s", err, followUpJSON)
	}
	if followUpResult.Message.Sequence != 4 ||
		followUpResult.Run.Text != testutil.TestFollowUpAnswer ||
		followUpResult.Run.Turns != 2 ||
		followUpResult.Run.ToolCalls != 1 {
		t.Fatalf("unexpected investigation follow-up result: %+v", followUpResult)
	}
	resolutionJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "resolve", "latest",
		"--as", "incident,bug",
		"--incident-id", "incident-agent-e2e",
		"--issue-id", "issue-agent-e2e",
		"--json",
	)
	var resolution investigation.ResolutionResult
	if err := json.Unmarshal([]byte(resolutionJSON), &resolution); err != nil {
		t.Fatalf("decode investigation resolution: %v\n%s", err, resolutionJSON)
	}
	if resolution.Session.Status != domain.InvestigationSessionCompleted ||
		resolution.Incident == nil ||
		resolution.Incident.ID != "incident-agent-e2e" ||
		resolution.Issue == nil ||
		resolution.Issue.ID != "issue-agent-e2e" ||
		resolution.Issue.Kind != domain.RemediationIssueBug ||
		len(resolution.Outcomes) != 2 {
		t.Fatalf("unexpected investigation resolution: %+v", resolution)
	}
	completedSessionsJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "list",
		"--status", "completed",
		"--json",
	)
	var completedSessions []domain.InvestigationSession
	if err := json.Unmarshal([]byte(completedSessionsJSON), &completedSessions); err != nil {
		t.Fatalf("decode completed investigation list: %v\n%s", err, completedSessionsJSON)
	}
	if len(completedSessions) != 1 ||
		completedSessions[0].ID != agentResult.Session.ID {
		t.Fatalf("unexpected completed investigation list: %+v", completedSessions)
	}
	resolvedJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "show", agentResult.Session.ID,
		"--json",
	)
	var resolvedDetail struct {
		Outcomes  []domain.InvestigationOutcome `json:"outcomes"`
		Incidents []domain.Incident             `json:"incidents"`
		Issues    []domain.RemediationIssue     `json:"issues"`
	}
	if err := json.Unmarshal([]byte(resolvedJSON), &resolvedDetail); err != nil {
		t.Fatalf("decode resolved investigation detail: %v\n%s", err, resolvedJSON)
	}
	if len(resolvedDetail.Outcomes) != 2 ||
		len(resolvedDetail.Incidents) != 1 ||
		len(resolvedDetail.Issues) != 1 {
		t.Fatalf("unexpected resolved investigation detail: %+v", resolvedDetail)
	}
	remediationSearchJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "remediation_issue",
		"--json",
		"DNS hypothesis",
	)
	var remediationResults []domain.SearchResult
	if err := json.Unmarshal([]byte(remediationSearchJSON), &remediationResults); err != nil {
		t.Fatalf("decode remediation evidence: %v\n%s", err, remediationSearchJSON)
	}
	if len(remediationResults) != 1 ||
		remediationResults[0].DocumentID != "issue-agent-e2e" {
		t.Fatalf("unexpected remediation evidence: %+v", remediationResults)
	}
	issueJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"issue", "show", "issue-agent-e2e",
		"--json",
	)
	var shownIssue domain.RemediationIssue
	if err := json.Unmarshal([]byte(issueJSON), &shownIssue); err != nil {
		t.Fatalf("decode remediation issue: %v\n%s", err, issueJSON)
	}
	if shownIssue.Kind != domain.RemediationIssueBug ||
		shownIssue.Description != testutil.TestFollowUpAnswer {
		t.Fatalf("unexpected remediation issue: %+v", shownIssue)
	}
	updatedIssueJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"issue", "update", "issue-agent-e2e",
		"--kind", "task",
		"--description", "Validate and deploy the corrected payment address.",
		"--json",
	)
	var updatedIssueResult struct {
		Issue domain.RemediationIssue `json:"issue"`
	}
	if err := json.Unmarshal([]byte(updatedIssueJSON), &updatedIssueResult); err != nil {
		t.Fatalf("decode updated issue: %v\n%s", err, updatedIssueJSON)
	}
	if updatedIssueResult.Issue.Kind != domain.RemediationIssueTask {
		t.Fatalf("unexpected updated issue: %+v", updatedIssueResult)
	}
	closedIssueJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"issue", "close", "issue-agent-e2e",
		"--description", "Corrected payment address was deployed.",
		"--json",
	)
	var closedIssueResult struct {
		Issue domain.RemediationIssue `json:"issue"`
	}
	if err := json.Unmarshal([]byte(closedIssueJSON), &closedIssueResult); err != nil {
		t.Fatalf("decode closed issue: %v\n%s", err, closedIssueJSON)
	}
	if closedIssueResult.Issue.Status != domain.RemediationIssueStatusClosed ||
		closedIssueResult.Issue.ClosedAt == nil {
		t.Fatalf("unexpected closed issue: %+v", closedIssueResult)
	}
	closedIssuesJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"issue", "list",
		"--kind", "task",
		"--status", "closed",
		"--json",
	)
	var closedIssues []domain.RemediationIssue
	if err := json.Unmarshal([]byte(closedIssuesJSON), &closedIssues); err != nil {
		t.Fatalf("decode closed issues: %v\n%s", err, closedIssuesJSON)
	}
	if len(closedIssues) != 1 || closedIssues[0].ID != "issue-agent-e2e" {
		t.Fatalf("unexpected closed issues: %+v", closedIssues)
	}
	closedEvidenceJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "remediation_issue",
		"--json",
		"corrected payment address deployed",
	)
	if err := json.Unmarshal([]byte(closedEvidenceJSON), &remediationResults); err != nil {
		t.Fatalf("decode closed remediation evidence: %v\n%s", err, closedEvidenceJSON)
	}
	if len(remediationResults) != 1 ||
		!strings.Contains(remediationResults[0].Content, "Status: closed") ||
		!strings.Contains(remediationResults[0].Content, "Kind: task") {
		t.Fatalf("stale closed remediation evidence: %+v", remediationResults)
	}
	updatedResolutionJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "show", agentResult.Session.ID,
		"--json",
	)
	if err := json.Unmarshal([]byte(updatedResolutionJSON), &resolvedDetail); err != nil {
		t.Fatalf("decode updated resolution detail: %v\n%s", err, updatedResolutionJSON)
	}
	if resolvedDetail.Outcomes[1].IssueKind != string(domain.RemediationIssueTask) ||
		resolvedDetail.Issues[0].Status != domain.RemediationIssueStatusClosed {
		t.Fatalf("stale updated resolution detail: %+v", resolvedDetail)
	}
	cfg, root, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	db, err := storesqlite.Open(config.DatabasePath(root, cfg))
	if err != nil {
		t.Fatal(err)
	}
	messages, err := db.InvestigationMessages(
		t.Context(),
		cfg.Catalog.WorkspaceID,
		cfg.Catalog.ProjectID,
		agentResult.Session.ID,
	)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	executions, err := db.InvestigationToolExecutions(
		t.Context(),
		cfg.Catalog.WorkspaceID,
		cfg.Catalog.ProjectID,
		agentResult.Session.ID,
	)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	outcomes, err := db.InvestigationOutcomes(
		t.Context(),
		cfg.Catalog.WorkspaceID,
		cfg.Catalog.ProjectID,
		agentResult.Session.ID,
	)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 8 ||
		len(executions) != 2 ||
		executions[0].ToolName != "search_runbooks" ||
		executions[0].Status != domain.ToolExecutionSucceeded ||
		executions[1].ToolName != "search_history" ||
		executions[1].Status != domain.ToolExecutionSucceeded ||
		len(outcomes) != 2 {
		t.Fatalf(
			"unexpected durable agent trajectory: messages=%+v executions=%+v outcomes=%+v",
			messages,
			executions,
			outcomes,
		)
	}

	counts := fakeOpenAI.Counts()
	if counts.Models != 1 || counts.Embeddings != 5 || counts.Responses != 5 {
		t.Fatalf("unexpected OpenAI request counts: %+v", counts)
	}

	writeE2ECatalogManifest(t, project)
	catalogBuild := runBinary(t, binary, project, environment, "catalog", "build")
	if !strings.Contains(catalogBuild, "1 service, 2 signals, and 2 queries") {
		t.Fatalf("unexpected catalog build output:\n%s", catalogBuild)
	}
	catalogJSON := runBinary(t, binary, project, environment,
		"catalog", "list", "--service", "shop/payment", "--json")
	var catalog struct {
		WorkspaceID string                    `json:"workspaceId"`
		ProjectID   string                    `json:"projectId"`
		Services    []domain.Service          `json:"services"`
		Signals     []domain.SignalDefinition `json:"signals"`
		Queries     []domain.QueryDefinition  `json:"queries"`
	}
	if err := json.Unmarshal([]byte(catalogJSON), &catalog); err != nil {
		t.Fatalf("decode catalog JSON: %v\n%s", err, catalogJSON)
	}
	if catalog.WorkspaceID != "local" ||
		catalog.ProjectID == "" ||
		len(catalog.Services) != 1 ||
		len(catalog.Signals) != 2 ||
		len(catalog.Queries) != 2 ||
		catalog.Queries[0].Language != domain.QueryLanguageLogQL ||
		catalog.Signals[0].Source.Path != "opslens.catalog.json" {
		t.Fatalf("unexpected catalog output: %+v", catalog)
	}
	querySearchJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "query",
		"--service", "shop/payment",
		"--json",
		"connection refused",
	)
	var queryResults []domain.SearchResult
	if err := json.Unmarshal([]byte(querySearchJSON), &queryResults); err != nil {
		t.Fatalf("decode manifest query search: %v\n%s", err, querySearchJSON)
	}
	if len(queryResults) != 1 ||
		queryResults[0].EvidenceKind != domain.EvidenceKindQuery ||
		queryResults[0].Path != "opslens.catalog.json" {
		t.Fatalf("unexpected manifest query search: %+v", queryResults)
	}

	writeE2EPrometheusRules(t, project)
	importJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"catalog", "import-prometheus", "observability/payment.rules.yml",
		"--service", "shop/payment",
		"--json",
	)
	var importReport struct {
		Signals int `json:"signals"`
		Queries int `json:"queries"`
	}
	if err := json.Unmarshal([]byte(importJSON), &importReport); err != nil {
		t.Fatalf("decode Prometheus import JSON: %v\n%s", err, importJSON)
	}
	if importReport.Signals != 2 || importReport.Queries != 2 {
		t.Fatalf("unexpected Prometheus import: %+v", importReport)
	}
	ruleSearchJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "query",
		"--service", "shop/payment",
		"--json",
		"CheckoutPaymentFailuresHigh",
	)
	if err := json.Unmarshal([]byte(ruleSearchJSON), &queryResults); err != nil {
		t.Fatalf("decode Prometheus query search: %v\n%s", err, ruleSearchJSON)
	}
	if len(queryResults) != 1 ||
		queryResults[0].Path != "observability/payment.rules.yml" ||
		queryResults[0].StartLine <= 1 {
		t.Fatalf("unexpected Prometheus query search: %+v", queryResults)
	}
	for _, incident := range []struct {
		id    string
		title string
	}{
		{id: "incident-prometheus-e2e", title: "Prometheus payment failures"},
		{id: "incident-loki-e2e", title: "Loki payment failures"},
		{id: "incident-e2e", title: "Replay payment failures"},
	} {
		runBinary(
			t,
			binary,
			project,
			environment,
			"incident", "create", incident.title,
			"--id", incident.id,
			"--start", "2026-07-26T09:00:00Z",
		)
	}
	prometheusJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"telemetry", "query-prometheus",
		"--query", "payment failure rate",
		"--service", "shop/payment",
		"--start", "2026-07-26T09:00:00Z",
		"--end", "2026-07-26T09:01:00Z",
		"--step", "30s",
		"--incident", "incident-prometheus-e2e",
		"--id", "prometheus-e2e",
		"--json",
	)
	var prometheusObservation domain.ObservationWindow
	if err := json.Unmarshal([]byte(prometheusJSON), &prometheusObservation); err != nil {
		t.Fatalf("decode Prometheus observation: %v\n%s", err, prometheusJSON)
	}
	if prometheusRequests != 1 ||
		prometheusObservation.ID != "prometheus-e2e" ||
		prometheusObservation.Provider != "prometheus" ||
		prometheusObservation.IncidentID != "incident-prometheus-e2e" ||
		len(prometheusObservation.MetricSummaries) != 1 ||
		prometheusObservation.MetricSummaries[0].Average != 6 ||
		prometheusObservation.MetricSummaries[0].SampleCount != 3 ||
		len(prometheusObservation.UnmatchedSignals) != 0 {
		t.Fatalf("unexpected Prometheus observation: %+v", prometheusObservation)
	}
	lokiJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"telemetry", "query-loki",
		"--query", "payment connection errors",
		"--service", "shop/payment",
		"--start", "2026-07-26T09:00:00Z",
		"--end", "2026-07-26T09:01:00Z",
		"--limit", "100",
		"--incident", "incident-loki-e2e",
		"--id", "loki-e2e",
		"--json",
	)
	var lokiObservation domain.ObservationWindow
	if err := json.Unmarshal([]byte(lokiJSON), &lokiObservation); err != nil {
		t.Fatalf("decode Loki observation: %v\n%s", err, lokiJSON)
	}
	if lokiRequests != 1 ||
		lokiObservation.ID != "loki-e2e" ||
		lokiObservation.Provider != "loki" ||
		lokiObservation.IncidentID != "incident-loki-e2e" ||
		len(lokiObservation.RepresentativeLogs) != 1 ||
		lokiObservation.RepresentativeLogs[0].Name != "payment_connection_refused" ||
		lokiObservation.RepresentativeLogs[0].Count != 2 ||
		len(lokiObservation.UnmatchedSignals) != 0 {
		t.Fatalf("unexpected Loki observation: %+v", lokiObservation)
	}
	if afterCatalog := fakeOpenAI.Counts(); afterCatalog != counts {
		t.Fatalf("catalog/telemetry commands unexpectedly called OpenAI: before=%+v after=%+v", counts, afterCatalog)
	}

	writeE2ETelemetryJSONL(t, project)
	replayJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"telemetry", "replay", "incident.jsonl",
		"--service", "shop/payment",
		"--start", "2026-07-26T09:00:00Z",
		"--end", "2026-07-26T09:01:00Z",
		"--incident", "incident-e2e",
		"--id", "e2e-capture",
		"--json",
	)
	var observation domain.ObservationWindow
	if err := json.Unmarshal([]byte(replayJSON), &observation); err != nil {
		t.Fatalf("decode telemetry replay JSON: %v\n%s", err, replayJSON)
	}
	if observation.ID != "e2e-capture" ||
		observation.Provider != "jsonl" ||
		len(observation.RepresentativeLogs) != 1 ||
		observation.RepresentativeLogs[0].Count != 2 ||
		len(observation.MetricSummaries) != 1 ||
		len(observation.TraceReferences) != 1 ||
		len(observation.UnmatchedSignals) != 1 ||
		observation.UnmatchedSignals[0] != "span:payment.process" {
		t.Fatalf("unexpected telemetry observation: %+v", observation)
	}
	showJSON := runBinary(t, binary, project, environment,
		"telemetry", "show", "e2e-capture", "--json")
	var stored domain.ObservationWindow
	if err := json.Unmarshal([]byte(showJSON), &stored); err != nil {
		t.Fatalf("decode stored telemetry JSON: %v\n%s", err, showJSON)
	}
	if stored.ID != observation.ID || stored.SourceQuery != observation.SourceQuery {
		t.Fatalf("stored telemetry differs from replay: captured=%+v stored=%+v", observation, stored)
	}
	if afterTelemetry := fakeOpenAI.Counts(); afterTelemetry != counts {
		t.Fatalf("telemetry commands unexpectedly called OpenAI: before=%+v after=%+v", counts, afterTelemetry)
	}

	observationSearchJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "observation",
		"--incident", "incident-e2e",
		"--json",
		"payment_request_failures_total",
	)
	var observationResults []domain.SearchResult
	if err := json.Unmarshal([]byte(observationSearchJSON), &observationResults); err != nil {
		t.Fatalf("decode observation search JSON: %v\n%s", err, observationSearchJSON)
	}
	if len(observationResults) != 1 ||
		observationResults[0].EvidenceKind != domain.EvidenceKindObservation ||
		observationResults[0].IncidentID != "incident-e2e" {
		t.Fatalf("unexpected observation search: %+v", observationResults)
	}

	observationAnswer := runBinary(
		t,
		binary,
		project,
		environment,
		"ask",
		"--mode", "lexical",
		"--incident", "incident-e2e",
		"What payment failure evidence was captured?",
	)
	if !strings.Contains(observationAnswer, testutil.TestAnswer) ||
		!strings.Contains(observationAnswer, "[1] incident:incident-e2e") ||
		!strings.Contains(observationAnswer, "[2] observation:e2e-capture") ||
		!strings.Contains(observationAnswer, "runbooks/payment-unreachable.md:") {
		t.Fatalf("unexpected observation-grounded answer:\n%s", observationAnswer)
	}
	input := fakeOpenAI.LastResponseInput()
	for _, expected := range []string{
		"Incident: incident-e2e",
		"Observation: e2e-capture",
		"payment_request_failures_total",
		"PAYMENT_SERVICE_ADDR",
		"Query: payment failure rate",
	} {
		if !strings.Contains(input, expected) {
			t.Fatalf("incident investigation input missing %q:\n%s", expected, input)
		}
	}
	afterObservationAnswer := fakeOpenAI.Counts()
	if afterObservationAnswer.Models != counts.Models ||
		afterObservationAnswer.Embeddings != counts.Embeddings ||
		afterObservationAnswer.Responses != counts.Responses+1 {
		t.Fatalf("unexpected OpenAI calls for observation answer: before=%+v after=%+v", counts, afterObservationAnswer)
	}
	detailJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"incident", "show", "incident-e2e", "--json",
	)
	var detail struct {
		Incident     domain.Incident            `json:"incident"`
		Observations []domain.ObservationWindow `json:"observations"`
		Answers      []domain.IncidentAnswer    `json:"answers"`
	}
	if err := json.Unmarshal([]byte(detailJSON), &detail); err != nil {
		t.Fatalf("decode incident detail: %v\n%s", err, detailJSON)
	}
	if detail.Incident.Status != domain.IncidentStatusInvestigating ||
		len(detail.Observations) != 1 ||
		detail.Observations[0].ID != "e2e-capture" ||
		len(detail.Answers) != 1 ||
		len(detail.Answers[0].ObservationIDs) != 1 ||
		detail.Answers[0].ObservationIDs[0] != "e2e-capture" {
		t.Fatalf("unexpected incident detail: %+v", detail)
	}
	evidenceKinds := make(map[domain.EvidenceKind]bool)
	for _, reference := range detail.Answers[0].Evidence {
		evidenceKinds[reference.Kind] = true
	}
	for _, kind := range []domain.EvidenceKind{
		domain.EvidenceKindIncident,
		domain.EvidenceKindObservation,
		domain.EvidenceKindDocument,
		domain.EvidenceKindSignal,
	} {
		if !evidenceKinds[kind] {
			t.Fatalf("incident answer provenance is missing %s evidence: %+v", kind, detail.Answers[0])
		}
	}
	closeJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"incident", "close", "incident-e2e",
		"--summary", "Payment connectivity recovered.",
		"--end", "2026-07-26T09:30:00Z",
		"--json",
	)
	var closed domain.Incident
	if err := json.Unmarshal([]byte(closeJSON), &closed); err != nil {
		t.Fatalf("decode closed incident: %v\n%s", err, closeJSON)
	}
	if closed.Status != domain.IncidentStatusClosed ||
		closed.Summary != "Payment connectivity recovered." {
		t.Fatalf("unexpected closed incident: %+v", closed)
	}
	incidentSearchJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "incident",
		"--incident", "incident-e2e",
		"--json",
		"connectivity recovered",
	)
	var incidentResults []domain.SearchResult
	if err := json.Unmarshal([]byte(incidentSearchJSON), &incidentResults); err != nil {
		t.Fatalf("decode incident search: %v\n%s", err, incidentSearchJSON)
	}
	if len(incidentResults) != 1 ||
		incidentResults[0].EvidenceKind != domain.EvidenceKindIncident {
		t.Fatalf("unexpected incident search: %+v", incidentResults)
	}
}

func TestOpsLensBinaryInvestigationReleaseWorkflow(t *testing.T) {
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	environment := environmentWith("OPENAI_API_KEY", "")
	help := runBinary(t, binary, repoRoot, environment, "--help")
	for _, expected := range []string{
		`Run "opslens"`,
		"uses read-only",
		"asks for an explicit",
	} {
		if !strings.Contains(help, expected) {
			t.Fatalf("release help missing %q:\n%s", expected, help)
		}
	}

	project := t.TempDir()
	runBinary(t, binary, repoRoot, environment, "init", project)
	_, missingKeyError := runBinaryFailure(
		t,
		binary,
		project,
		environment,
		"inv",
		"payment unavailable",
	)
	for _, expected := range []string{
		"OPENAI_API_KEY",
		"opslens doctor",
		"--record-only",
	} {
		if !strings.Contains(missingKeyError, expected) {
			t.Fatalf("missing-key error lacks %q:\n%s", expected, missingKeyError)
		}
	}
	activeJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "list",
		"--status", "active",
		"--json",
	)
	var active []domain.InvestigationSession
	if err := json.Unmarshal([]byte(activeJSON), &active); err != nil {
		t.Fatalf("decode active sessions: %v\n%s", err, activeJSON)
	}
	if len(active) != 0 {
		t.Fatalf("missing-key preflight created sessions: %+v", active)
	}

	stdinJSON := runBinaryWithInput(
		t,
		binary,
		project,
		environment,
		"checkout log: payment unavailable\ntoken=release-secret\n",
		"inv",
		"--record-only",
		"--json",
	)
	var stdinStart investigation.SessionStartResult
	if err := json.Unmarshal([]byte(stdinJSON), &stdinStart); err != nil {
		t.Fatalf("decode stdin investigation: %v\n%s", err, stdinJSON)
	}
	if stdinStart.Intake.Redactions != 1 ||
		strings.Contains(stdinStart.Intake.Text, "release-secret") {
		t.Fatalf("stdin intake was not safely redacted: %+v", stdinStart)
	}
	stdinDetailJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "show", stdinStart.Session.ID,
		"--json",
	)
	var stdinDetail struct {
		Messages       []domain.InvestigationMessage       `json:"messages"`
		ToolExecutions []domain.InvestigationToolExecution `json:"toolExecutions"`
	}
	if err := json.Unmarshal([]byte(stdinDetailJSON), &stdinDetail); err != nil {
		t.Fatalf("decode stdin investigation detail: %v\n%s", err, stdinDetailJSON)
	}
	if len(stdinDetail.Messages) != 1 || len(stdinDetail.ToolExecutions) != 0 {
		t.Fatalf("unexpected record-only audit: %+v", stdinDetail)
	}

	type outcomeCase struct {
		choice    string
		wantIssue domain.RemediationIssueKind
		incident  bool
		sessionID string
	}
	cases := []outcomeCase{
		{choice: "session", sessionID: stdinStart.Session.ID},
		{choice: "incident", incident: true},
		{choice: "bug", wantIssue: domain.RemediationIssueBug},
		{choice: "task", wantIssue: domain.RemediationIssueTask},
		{choice: "follow-up", wantIssue: domain.RemediationIssueFollowUp},
		{choice: "problem", wantIssue: domain.RemediationIssueProblem},
	}
	for index := range cases {
		testCase := &cases[index]
		if testCase.sessionID == "" {
			startJSON := runBinary(
				t,
				binary,
				project,
				environment,
				"inv",
				"--record-only",
				"--json",
				"release outcome "+testCase.choice,
			)
			var started investigation.SessionStartResult
			if err := json.Unmarshal([]byte(startJSON), &started); err != nil {
				t.Fatalf("decode %s intake: %v\n%s", testCase.choice, err, startJSON)
			}
			testCase.sessionID = started.Session.ID
		}
		resolvedJSON := runBinary(
			t,
			binary,
			project,
			environment,
			"inv", "resolve", testCase.sessionID,
			"--as", testCase.choice,
			"--json",
		)
		var resolved investigation.ResolutionResult
		if err := json.Unmarshal([]byte(resolvedJSON), &resolved); err != nil {
			t.Fatalf("decode %s resolution: %v\n%s", testCase.choice, err, resolvedJSON)
		}
		if resolved.Session.Status != domain.InvestigationSessionCompleted {
			t.Fatalf("%s did not complete the session: %+v", testCase.choice, resolved)
		}
		switch {
		case testCase.choice == "session":
			if resolved.Incident != nil ||
				resolved.Issue != nil ||
				len(resolved.Outcomes) != 0 {
				t.Fatalf("unexpected session-only outcome: %+v", resolved)
			}
		case testCase.incident:
			if resolved.Incident == nil ||
				resolved.Issue != nil ||
				len(resolved.Outcomes) != 1 {
				t.Fatalf("unexpected incident outcome: %+v", resolved)
			}
		default:
			if resolved.Incident != nil ||
				resolved.Issue == nil ||
				resolved.Issue.Kind != testCase.wantIssue ||
				len(resolved.Outcomes) != 1 {
				t.Fatalf("unexpected %s outcome: %+v", testCase.choice, resolved)
			}
		}
	}

	inaccessibleModel := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		_ *http.Request,
	) {
		http.Error(
			writer,
			`{"error":{"message":"configured model is not accessible"}}`,
			http.StatusNotFound,
		)
	}))
	defer inaccessibleModel.Close()
	configureE2EProviders(t, project, inaccessibleModel.URL, "", "")
	providerEnvironment := setEnvironment(
		environment,
		"OPENAI_API_KEY",
		testutil.TestAPIKey,
	)
	_, providerError := runBinaryFailure(
		t,
		binary,
		project,
		providerEnvironment,
		"inv",
		"provider failure should be resumable",
	)
	for _, expected := range []string{
		"agent failed",
		"configured model is not accessible",
		"opslens doctor",
		"opslens inv -s",
	} {
		if !strings.Contains(providerError, expected) {
			t.Fatalf("provider error lacks %q:\n%s", expected, providerError)
		}
	}
	activeJSON = runBinary(
		t,
		binary,
		project,
		providerEnvironment,
		"inv", "list",
		"--status", "active",
		"--json",
	)
	if err := json.Unmarshal([]byte(activeJSON), &active); err != nil {
		t.Fatalf("decode provider-failure session: %v\n%s", err, activeJSON)
	}
	if len(active) != 1 {
		t.Fatalf("provider failure was not retained for resume: %+v", active)
	}
}

func TestOpsLensBinaryInvestigationQueriesLiveLoki(t *testing.T) {
	repoRoot := repositoryRoot(t)
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/opslens")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}

	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	lokiRequests := 0
	fakeLoki := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		lokiRequests++
		query := request.URL.Query()
		if request.Method != http.MethodGet ||
			request.URL.Path != "/loki/api/v1/query_range" ||
			request.Header.Get("Authorization") != "Bearer e2e-loki-token" ||
			query.Get("query") != `{service_name="payment"} |= "connection refused"` ||
			query.Get("limit") != "1000" {
			t.Errorf(
				"unexpected agent Loki request: %s %s auth=%q query=%v",
				request.Method,
				request.URL.Path,
				request.Header.Get("Authorization"),
				query,
			)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{
  "status": "success",
  "data": {
    "resultType": "streams",
    "result": [{
      "stream": {
        "service_name": "payment",
        "signal": "payment_connection_refused",
        "level": "error"
      },
      "values": [
        ["1785056400000000000", "payment connection refused"],
        ["1785056430000000000", "payment connection refused"]
      ]
    }]
  }
}`)
	}))
	defer fakeLoki.Close()

	environment := environmentWith("OPENAI_API_KEY", testutil.TestAPIKey)
	environment = setEnvironment(environment, "LOKI_BEARER_TOKEN", "e2e-loki-token")
	environment = setEnvironment(environment, "LOKI_TENANT_ID", "")
	environment = setEnvironment(environment, "LOKI_USERNAME", "")
	environment = setEnvironment(environment, "LOKI_PASSWORD", "")
	project := createE2EProject(t)
	runBinary(t, binary, repoRoot, environment, "init", project)
	configureE2EProviders(t, project, fakeOpenAI.URL(), "", fakeLoki.URL)
	writeE2ECatalogManifest(t, project)
	runBinary(t, binary, project, environment, "catalog", "build")

	output := runBinary(
		t,
		binary,
		project,
		environment,
		"inv",
		"--json",
		"Query live Loki for the payment errors now.",
	)
	var result struct {
		Session domain.InvestigationSession `json:"session"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("decode live investigation: %v\n%s", err, output)
	}
	if lokiRequests != 1 ||
		result.Run.Text != testutil.TestLiveTelemetryAnswer ||
		result.Run.Turns != 2 ||
		result.Run.ToolCalls != 1 {
		t.Fatalf(
			"unexpected live investigation: requests=%d result=%+v",
			lokiRequests,
			result,
		)
	}

	detailJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "show", result.Session.ID,
		"--json",
	)
	var detail struct {
		ToolExecutions []domain.InvestigationToolExecution `json:"toolExecutions"`
	}
	if err := json.Unmarshal([]byte(detailJSON), &detail); err != nil {
		t.Fatalf("decode live investigation detail: %v\n%s", err, detailJSON)
	}
	if len(detail.ToolExecutions) != 1 ||
		detail.ToolExecutions[0].ToolName != "query_loki" ||
		detail.ToolExecutions[0].Status != domain.ToolExecutionSucceeded ||
		!strings.Contains(
			string(detail.ToolExecutions[0].Result),
			"payment_connection_refused",
		) {
		t.Fatalf("unexpected live tool audit: %+v", detail.ToolExecutions)
	}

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
		t.Fatalf("live query unexpectedly persisted observations: %+v", observations)
	}
	configureE2EProviders(
		t,
		project,
		fakeOpenAI.URL(),
		"",
		"http://127.0.0.1:1",
	)
	unavailableJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv",
		"--json",
		"Query live Loki for the payment errors now.",
	)
	if err := json.Unmarshal([]byte(unavailableJSON), &result); err != nil {
		t.Fatalf(
			"decode unavailable-telemetry investigation: %v\n%s",
			err,
			unavailableJSON,
		)
	}
	unavailableDetailJSON := runBinary(
		t,
		binary,
		project,
		environment,
		"inv", "show", result.Session.ID,
		"--json",
	)
	if err := json.Unmarshal([]byte(unavailableDetailJSON), &detail); err != nil {
		t.Fatalf(
			"decode unavailable-telemetry audit: %v\n%s",
			err,
			unavailableDetailJSON,
		)
	}
	if lokiRequests != 1 ||
		len(detail.ToolExecutions) != 1 ||
		detail.ToolExecutions[0].Status != domain.ToolExecutionFailed ||
		!strings.Contains(
			detail.ToolExecutions[0].Error,
			"loki telemetry is unavailable",
		) ||
		!strings.Contains(
			detail.ToolExecutions[0].Error,
			"continue with indexed evidence",
		) {
		t.Fatalf(
			"unavailable optional telemetry was not actionable: requests=%d audit=%+v",
			lokiRequests,
			detail.ToolExecutions,
		)
	}
	if counts := fakeOpenAI.Counts(); counts.Responses != 4 || counts.Embeddings != 0 {
		t.Fatalf("unexpected OpenAI calls: %+v", counts)
	}
}

func TestOpsLensBinaryExportWorkflow(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command(
		"go", "build", "-trimpath", "-o", binary, "./cmd/opslens",
	)
	build.Dir = repositoryRoot(t)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	environment := environmentWith("OPENAI_API_KEY", testutil.TestAPIKey)
	project := createE2EProject(t)
	runBinary(t, binary, project, environment, "init", project)
	configureE2EProviders(t, project, fakeOpenAI.URL(), "", "")

	stdout, _ := runBinaryStreams(t, binary, project, environment,
		"inv", "--once", "payment connection refused")
	sessionID := extractSessionID(t, stdout)
	if sessionID == "" {
		t.Fatalf("could not extract session ID from investigation output:\n%s", stdout)
	}
	t.Logf("investigation session: %s", sessionID)

	markdown := runBinary(t, binary, project, environment,
		"export", sessionID, "--format", "markdown")
	if !strings.Contains(markdown, "# Investigation:") {
		t.Errorf("markdown export missing title:\n%s", markdown)
	}
	if !strings.Contains(markdown, sessionID) {
		t.Errorf("markdown export missing session ID:\n%s", markdown)
	}
	if !strings.Contains(markdown, "Timeline") {
		t.Errorf("markdown export missing Timeline section:\n%s", markdown)
	}
	if !strings.Contains(markdown, "Tool Executions") {
		t.Errorf("markdown export missing Tool Executions table:\n%s", markdown)
	}
	if !strings.Contains(markdown, "Exported by OpsLens") {
		t.Errorf("markdown export missing Exported by footer:\n%s", markdown)
	}

	outputFile := filepath.Join(project, "investigation.md")
	runBinary(t, binary, project, environment,
		"export", sessionID, "--format", "markdown", "--output", "investigation.md")
	if _, err := os.Stat(outputFile); err != nil {
		t.Errorf("export file was not created: %v", err)
	} else {
		content, err := os.ReadFile(outputFile)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), "# Investigation:") {
			t.Error("export file content missing title")
		}
	}

	jsonOutput := runBinary(t, binary, project, environment,
		"export", sessionID, "--json")
	var detail struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
		Messages       []map[string]any `json:"messages"`
		ToolExecutions []map[string]any `json:"toolExecutions"`
	}
	if err := json.Unmarshal([]byte(jsonOutput), &detail); err != nil {
		t.Fatalf("export JSON is not valid: %v\n%s", err, jsonOutput)
	}
	if detail.Session.ID != sessionID {
		t.Errorf("JSON export session ID mismatch: got %q, want %q",
			detail.Session.ID, sessionID)
	}
	if len(detail.Messages) == 0 {
		t.Error("JSON export has no messages")
	}
	if len(detail.ToolExecutions) == 0 {
		t.Error("JSON export has no tool executions")
	}

	latestMD := runBinary(t, binary, project, environment,
		"export", "latest", "--format", "markdown")
	if !strings.Contains(latestMD, "# Investigation:") {
		t.Errorf("latest export missing title:\n%s", latestMD)
	}
}

func TestOpsLensBinaryAnthropicAgentWorkflow(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command(
		"go", "build", "-trimpath", "-o", binary, "./cmd/opslens",
	)
	build.Dir = repositoryRoot(t)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	fakeAnthropic := testutil.NewAnthropicServer()
	defer fakeAnthropic.Close()
	environment := environmentWith("ANTHROPIC_API_KEY", testutil.TestAnthropicAPIKey)
	project := createE2EProject(t)
	runBinary(t, binary, project, environment, "init", project)

	path := filepath.Join(project, ".opslens", "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	providers := cfg["providers"].(map[string]any)
	anthropicProvider := providers["anthropic"].(map[string]any)
	anthropicProvider["url"] = fakeAnthropic.URL()
	models := cfg["models"].(map[string]any)
	agent := models["agent"].(map[string]any)
	agent["provider"] = "anthropic"
	agent["model"] = "claude-sonnet-4-20250514"
	embedding := models["embedding"].(map[string]any)
	embedding["provider"] = "openai"
	embedding["model"] = testutil.TestEmbeddingModel
	answer := models["answer"].(map[string]any)
	answer["provider"] = "openai"
	answer["model"] = testutil.TestResponseModel
	if _, hasOpenAIKey := providers["openai"]; !hasOpenAIKey {
		providers["openai"] = map[string]any{
			"url":                       "https://api.openai.com/v1",
			"apiKeyEnvironmentVariable": "OPENAI_API_KEY",
		}
	}
	updated, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	updated = append(updated, '\n')
	if err := os.WriteFile(path, updated, 0o600); err != nil {
		t.Fatal(err)
	}

	stdout, _ := runBinaryStreams(t, binary, project, environment,
		"inv", "--once", "payment connection refused")
	if !strings.Contains(stdout, "Investigation session:") {
		t.Fatalf("investigation did not start:\n%s", stdout)
	}
	counts := fakeAnthropic.Counts()
	if counts.Messages == 0 {
		t.Error("Anthropic agent made no message requests")
	}
	t.Logf("Anthropic message requests: %d", counts.Messages)

	system := fakeAnthropic.LastSystemPrompt()
	if !strings.Contains(system, "OpsLens, an operational investigation agent") {
		t.Errorf("Anthropic system prompt missing agent instructions:\n%s", system)
	}
}

func extractSessionID(t *testing.T, output string) string {
	t.Helper()
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Investigation session:") {
			parts := strings.Fields(line)
			if len(parts) >= 3 {
				return parts[2]
			}
		}
	}
	return ""
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	return filepath.Dir(filepath.Dir(filename))
}

func createE2EProject(t *testing.T) string {
	t.Helper()
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, "runbooks"), 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"README.md": "# Checkout\nCheckout calls the payment service.",
		"runbooks/payment-unreachable.md": `# Payment unreachable

If checkout cannot reach payment, inspect PAYMENT_SERVICE_ADDR and verify
payment-service reachability before changing retry settings.`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(project, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return project
}

func configureE2EProviders(
	t *testing.T,
	project string,
	openAIURL string,
	prometheusURL string,
	lokiURL string,
) {
	t.Helper()
	path := filepath.Join(project, ".opslens", "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	providers, ok := cfg["providers"].(map[string]any)
	if !ok {
		t.Fatalf("generated config has no providers object: %s", data)
	}
	openAI, ok := providers["openai"].(map[string]any)
	if !ok {
		t.Fatalf("generated config has no OpenAI provider: %s", data)
	}
	if _, storesKey := openAI["apiKey"]; storesKey {
		t.Fatalf("generated config stores an API key: %s", data)
	}
	if openAI["apiKeyEnvironmentVariable"] != "OPENAI_API_KEY" {
		t.Fatalf("unexpected API key configuration: %+v", openAI)
	}
	openAI["url"] = openAIURL
	models, ok := cfg["models"].(map[string]any)
	if !ok {
		t.Fatalf("generated config has no models object: %s", data)
	}
	for role, modelName := range map[string]string{
		"embedding": testutil.TestEmbeddingModel,
		"answer":    testutil.TestResponseModel,
		"agent":     testutil.TestResponseModel,
	} {
		selection, ok := models[role].(map[string]any)
		if !ok {
			t.Fatalf("generated config has no %s model: %s", role, data)
		}
		selection["provider"] = "openai"
		selection["model"] = modelName
	}
	observability, ok := cfg["observability"].(map[string]any)
	if !ok {
		t.Fatalf("generated config has no observability object: %s", data)
	}
	prometheus, ok := observability["prometheus"].(map[string]any)
	if !ok {
		t.Fatalf("generated config has no Prometheus object: %s", data)
	}
	prometheus["url"] = prometheusURL
	loki, ok := observability["loki"].(map[string]any)
	if !ok {
		t.Fatalf("generated config has no Loki object: %s", data)
	}
	loki["url"] = lokiURL
	updated, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	updated = append(updated, '\n')
	if err := os.WriteFile(path, updated, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeE2ECatalogManifest(t *testing.T, project string) {
	t.Helper()
	content := `{
  "version": 1,
  "services": [{
    "namespace": "shop",
    "name": "payment",
    "displayName": "Payment",
    "signals": [
      {
        "kind": "metric",
        "name": "payment_request_failures_total",
        "instrument": "counter",
        "unit": "requests"
      },
      {
        "kind": "log",
        "name": "payment_connection_refused",
        "template": "payment connection refused: {error}",
        "severity": "ERROR"
      }
    ],
    "queries": [
      {
        "name": "payment failure rate",
        "language": "promql",
        "provider": "prometheus",
        "purpose": "incident",
        "query": "sum(rate(payment_request_failures_total[5m]))"
      },
      {
        "name": "payment connection errors",
        "language": "logql",
        "provider": "loki",
        "purpose": "incident",
        "query": "{service_name=\"payment\"} |= \"connection refused\""
      }
    ]
  }]
}
`
	if err := os.WriteFile(filepath.Join(project, "opslens.catalog.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeE2EPrometheusRules(t *testing.T, project string) {
	t.Helper()
	directory := filepath.Join(project, "observability")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	content := `groups:
  - name: payment
    rules:
      - alert: CheckoutPaymentFailuresHigh
        expr: sum(rate(payment_request_failures_total[5m])) > 1
        for: 5m
        labels:
          severity: critical
      - record: service:payment_failure_rate5m
        expr: sum(rate(payment_request_failures_total[5m]))
`
	if err := os.WriteFile(
		filepath.Join(directory, "payment.rules.yml"),
		[]byte(content),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
}

func writeE2ETelemetryJSONL(t *testing.T, project string) {
	t.Helper()
	content := strings.Join([]string{
		`{"timestamp":"2026-07-26T09:00:01Z","serviceKey":"shop/payment","kind":"log","name":"payment_connection_refused","severity":"ERROR","body":"payment connection refused"}`,
		`{"timestamp":"2026-07-26T09:00:02Z","serviceKey":"shop/payment","kind":"log","name":"payment_connection_refused","severity":"ERROR","body":"payment connection refused"}`,
		`{"timestamp":"2026-07-26T09:00:03Z","serviceKey":"shop/payment","kind":"metric","name":"payment_request_failures_total","value":12,"unit":"requests"}`,
		`{"timestamp":"2026-07-26T09:00:04Z","serviceKey":"shop/payment","kind":"span","name":"payment.process","traceId":"trace-e2e"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(project, "incident.jsonl"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func runBinary(t *testing.T, binary, directory string, environment []string, args ...string) string {
	t.Helper()
	stdout, stderr := runBinaryStreams(t, binary, directory, environment, args...)
	if stderr != "" {
		t.Fatalf("opslens %s wrote unexpected stderr:\n%s", strings.Join(args, " "), stderr)
	}
	return stdout
}

func runBinaryPTY(
	t *testing.T,
	binary string,
	directory string,
	environment []string,
	args ...string,
) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = directory
	cmd.Env = environment
	terminal, err := pty.Start(cmd)
	if err != nil {
		return "", err
	}
	if err := pty.Setsize(terminal, &pty.Winsize{Rows: 32, Cols: 100}); err != nil {
		terminal.Close()
		return "", err
	}
	var output bytes.Buffer
	buffer := make([]byte, 4096)
	for {
		count, readErr := terminal.Read(buffer)
		if count > 0 {
			output.Write(buffer[:count])
		}
		if readErr != nil {
			break
		}
	}
	terminal.Close()
	return output.String(), cmd.Wait()
}

func waitForInteractiveText(
	t *testing.T,
	chunks <-chan string,
	output string,
	want string,
) string {
	t.Helper()
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for !strings.Contains(output, want) {
		select {
		case chunk, ok := <-chunks:
			if !ok {
				t.Fatalf("interactive output ended before %q:\n%s", want, output)
			}
			output += chunk
		case <-timer.C:
			t.Fatalf("timed out waiting for %q:\n%s", want, output)
		}
	}
	return output
}

func runBinaryStreams(
	t *testing.T,
	binary string,
	directory string,
	environment []string,
	args ...string,
) (string, string) {
	t.Helper()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := exec.Command(binary, args...)
	cmd.Dir = directory
	cmd.Env = environment
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf(
			"opslens %s: %v\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "),
			err,
			stdout.String(),
			stderr.String(),
		)
	}
	return stdout.String(), stderr.String()
}

func runBinaryWithInput(
	t *testing.T,
	binary string,
	directory string,
	environment []string,
	input string,
	args ...string,
) string {
	t.Helper()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := exec.Command(binary, args...)
	cmd.Dir = directory
	cmd.Env = environment
	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf(
			"opslens %s: %v\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "),
			err,
			stdout.String(),
			stderr.String(),
		)
	}
	if stderr.Len() > 0 {
		t.Fatalf(
			"opslens %s wrote unexpected stderr:\n%s",
			strings.Join(args, " "),
			stderr.String(),
		)
	}
	return stdout.String()
}

func runBinaryFailure(
	t *testing.T,
	binary string,
	directory string,
	environment []string,
	args ...string,
) (string, string) {
	t.Helper()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := exec.Command(binary, args...)
	cmd.Dir = directory
	cmd.Env = environment
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err == nil {
		t.Fatalf(
			"opslens %s unexpectedly succeeded\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "),
			stdout.String(),
			stderr.String(),
		)
	}
	return stdout.String(), stderr.String()
}

func environmentWith(name, value string) []string {
	prefix := name + "="
	environment := make([]string, 0, len(os.Environ())+1)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, prefix) {
			environment = append(environment, entry)
		}
	}
	return append(environment, prefix+value)
}

func TestOpsLensBinaryMCPProtocol(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "opslens")
	build := exec.Command(
		"go", "build", "-trimpath", "-o", binary, "./cmd/opslens",
	)
	build.Dir = repositoryRoot(t)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opslens: %v\n%s", err, output)
	}
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	project := createE2EProject(t)
	environment := environmentWith("OPENAI_API_KEY", testutil.TestAPIKey)
	runBinary(t, binary, project, environment, "init", project)
	configureE2EProviders(t, project, fakeOpenAI.URL(), "", "")

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "mcp")
	cmd.Dir = project
	cmd.Env = environment
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderrBuf := &bytes.Buffer{}
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		t.Fatalf("start mcp server: %v", err)
	}

	reader := bufio.NewScanner(stdout)
	reader.Buffer(make([]byte, 0, 1<<20), 1<<20)

	send := func(line string) {
		if _, err := fmt.Fprintln(stdin, line); err != nil {
			t.Fatalf("write to mcp stdin: %v", err)
		}
	}
	recv := func() map[string]any {
		if !reader.Scan() {
			t.Fatalf("no response from mcp server: %v", reader.Err())
		}
		var resp map[string]any
		if err := json.Unmarshal(reader.Bytes(), &resp); err != nil {
			t.Fatalf("invalid mcp response: %v\n%s", err, reader.Text())
		}
		if errJSON, ok := resp["error"]; ok {
			t.Fatalf("mcp protocol error: %v", errJSON)
		}
		return resp
	}

	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"e2e-test","version":"1.0"}}}`)
	initResp := recv()
	result := initResp["result"].(map[string]any)
	info := result["serverInfo"].(map[string]any)
	if info["name"] != "opslens" {
		t.Errorf("expected server name opslens, got %v", info["name"])
	}

	send(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	toolsResp := recv()
	toolsList := toolsResp["result"].(map[string]any)["tools"].([]any)
	toolNames := make(map[string]bool)
	for _, raw := range toolsList {
		tool := raw.(map[string]any)
		toolNames[tool["name"].(string)] = true
	}
	for _, want := range []string{"search_runbooks", "search_catalog", "search_history", "query_kubernetes", "query_prometheus"} {
		if !toolNames[want] {
			t.Errorf("expected tool %q in MCP tools list", want)
		}
	}

	send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_runbooks","arguments":{"query":"test"}}}`)
	callResp := recv()
	callResult := callResp["result"].(map[string]any)
	if callResult["isError"].(bool) {
		t.Errorf("tools/call search_runbooks returned error")
	}
	content := callResult["content"].([]any)
	if len(content) == 0 {
		t.Error("tools/call returned empty content")
	}

	send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nonexistent","arguments":{}}}`)
	if !reader.Scan() {
		t.Fatal("expected error response for nonexistent tool")
	}
	var badResp map[string]any
	if err := json.Unmarshal(reader.Bytes(), &badResp); err != nil {
		t.Fatalf("invalid bad tool response: %v", err)
	}
	if errJSON, ok := badResp["error"]; !ok {
		t.Error("expected JSON-RPC error for nonexistent tool call")
	} else {
		errObj := errJSON.(map[string]any)
		if errObj["code"].(float64) != -32602 {
			t.Errorf("expected error code -32602, got %v", errObj["code"])
		}
	}

	stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("mcp server exit error: %v\nstderr: %s", err, stderrBuf.String())
	}
}

func setEnvironment(environment []string, name, value string) []string {
	prefix := name + "="
	updated := make([]string, 0, len(environment)+1)
	for _, entry := range environment {
		if !strings.HasPrefix(entry, prefix) {
			updated = append(updated, entry)
		}
	}
	return append(updated, prefix+value)
}

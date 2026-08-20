package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/niuguy/opslens/internal/config"
	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/evaluation"
	incidentpkg "github.com/niuguy/opslens/internal/incident"
	"github.com/niuguy/opslens/internal/ingest"
	"github.com/niuguy/opslens/internal/investigation"
	playbookpkg "github.com/niuguy/opslens/internal/playbook"
	storesqlite "github.com/niuguy/opslens/internal/store/sqlite"
	"github.com/niuguy/opslens/internal/testutil"
	investigationtui "github.com/niuguy/opslens/internal/tui/investigation"
)

func TestCLIIntegrationInvestigationEvaluation(t *testing.T) {
	path, err := filepath.Abs(
		filepath.Join("..", "..", "eval", "investigations.json"),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "")
	output := runCLICommand(t, "eval", "investigation", path)
	var report evaluation.InvestigationReport
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("decode investigation evaluation: %v\n%s", err, output)
	}
	if !report.Passed ||
		report.Fixture != path ||
		report.Summary.Scenarios != 3 ||
		report.Summary.Passed != 3 ||
		report.Summary.PassedChecks != report.Summary.Checks ||
		report.Summary.Score != 1 {
		t.Fatalf("unexpected investigation evaluation: %+v", report)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(
		string(data),
		`"end": "2026-07-26T09:05:00Z"`,
		`"end": "2026-07-26T09:06:00Z"`,
		1,
	))
	failingPath := filepath.Join(t.TempDir(), "failing-investigations.json")
	if err := os.WriteFile(failingPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	failedJSON, err := executeCLICommand(
		"eval", "investigation", failingPath,
	)
	if err == nil || !strings.Contains(err.Error(), "evaluation failed") {
		t.Fatalf("expected failed evaluation exit, got %v", err)
	}
	if err := json.Unmarshal([]byte(failedJSON), &report); err != nil {
		t.Fatalf("decode failed evaluation: %v\n%s", err, failedJSON)
	}
	if report.Passed || report.Summary.PassedChecks >= report.Summary.Checks {
		t.Fatalf("expected report with failed checks: %+v", report)
	}
	allowedJSON := runCLICommand(
		t,
		"eval", "investigation",
		"--allow-failures",
		failingPath,
	)
	if err := json.Unmarshal([]byte(allowedJSON), &report); err != nil {
		t.Fatalf("decode allowed evaluation: %v\n%s", err, allowedJSON)
	}
	if report.Passed {
		t.Fatalf("allow-failures changed report result: %+v", report)
	}
}

func TestCLIIntegrationInvestigationIntakeWorkflow(t *testing.T) {
	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	chdirForTest(t, project)

	output := runCLICommand(
		t,
		"inv",
		"--json",
		"--record-only",
		"payment",
		"connection",
		"refused",
		"password=supersecret",
	)
	var started investigation.SessionStartResult
	if err := json.Unmarshal([]byte(output), &started); err != nil {
		t.Fatalf("decode investigation start: %v\n%s", err, output)
	}
	if started.Session.Status != domain.InvestigationSessionActive ||
		started.Message.SessionID != started.Session.ID ||
		started.Intake.Redactions != 1 ||
		strings.Contains(started.Message.Content[0].Text, "supersecret") {
		t.Fatalf("unexpected investigation start: %+v", started)
	}

	cfg, root, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	db, err := storesqlite.Open(config.DatabasePath(root, cfg))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	messages, err := db.InvestigationMessages(
		t.Context(),
		cfg.Catalog.WorkspaceID,
		cfg.Catalog.ProjectID,
		started.Session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Role != domain.SessionMessageUser {
		t.Fatalf("unexpected stored messages: %+v", messages)
	}

	stdinOutput, err := executeCLICommandWithInput(
		"checkout returned unavailable\ntoken=stdin-secret\n",
		"inv",
		"--json",
		"--record-only",
	)
	if err != nil {
		t.Fatal(err)
	}
	var stdinStarted investigation.SessionStartResult
	if err := json.Unmarshal([]byte(stdinOutput), &stdinStarted); err != nil {
		t.Fatalf("decode stdin investigation start: %v\n%s", err, stdinOutput)
	}
	if stdinStarted.Session.ID == started.Session.ID ||
		stdinStarted.Intake.Redactions != 1 ||
		strings.Contains(stdinStarted.Intake.Text, "stdin-secret") {
		t.Fatalf("unexpected stdin investigation: %+v", stdinStarted)
	}
}

func TestCLIIntegrationBareCommandUsesPipedEvidence(t *testing.T) {
	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	configureTestOpenAI(t, project, fakeOpenAI.URL())
	chdirForTest(t, project)
	t.Setenv("OPENAI_API_KEY", testutil.TestAPIKey)

	output, err := executeCLICommandWithInput(
		"payment connection refused while checkout called payment",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "Investigation session:") ||
		!strings.Contains(output, "payment-service reachability") {
		t.Fatalf("bare command did not investigate piped evidence:\n%s", output)
	}
}

func TestCLIIntegrationBareCommandWithEmptyRedirectedInputShowsHelp(t *testing.T) {
	output := runCLICommand(t)
	if !strings.Contains(output, "Usage:") ||
		!strings.Contains(output, "Available Commands:") {
		t.Fatalf("bare command with empty redirected input did not show help:\n%s", output)
	}
}

func TestCLIIntegrationRootHelpPrioritizesPrimaryWorkflows(t *testing.T) {
	command := newRootCommand("test")
	for _, name := range []string{"init", "doctor", "ingest", "playbook", "inv", "ui"} {
		child, _, err := command.Find([]string{name})
		if err != nil || child == nil || child.Hidden {
			t.Fatalf("primary command %q is unavailable or hidden: %v", name, err)
		}
	}
	for _, name := range []string{
		"ask",
		"search",
		"stats",
		"catalog",
		"incident",
		"issue",
		"telemetry",
		"eval",
	} {
		child, _, err := command.Find([]string{name})
		if err != nil || child == nil || !child.Hidden {
			t.Fatalf("advanced command %q is unavailable or visible: %v", name, err)
		}
	}
	for _, name := range []string{"list", "show"} {
		child, _, err := command.Find([]string{"inv", name})
		if err != nil || child == nil || !child.Hidden {
			t.Fatalf("UI-first investigation command %q is unavailable or visible: %v", name, err)
		}
	}
	resolve, _, err := command.Find([]string{"inv", "resolve"})
	if err != nil || resolve == nil || resolve.Hidden {
		t.Fatalf("scriptable investigation resolution is unavailable or hidden: %v", err)
	}

	output := runCLICommand(t, "--help")
	for _, visible := range []string{"\n  doctor", "\n  ingest", "\n  init", "\n  inv", "\n  playbook", "\n  ui"} {
		if !strings.Contains(output, visible) {
			t.Fatalf("primary help missing %q:\n%s", visible, output)
		}
	}
	for _, hidden := range []string{"\n  ask", "\n  catalog", "\n  eval", "\n  incident", "\n  issue", "\n  search", "\n  stats", "\n  telemetry"} {
		if strings.Contains(output, hidden) {
			t.Fatalf("primary help still lists %q:\n%s", hidden, output)
		}
	}
}

func TestCLIIntegrationChatLocalCommandsAndConfirmedIngestion(t *testing.T) {
	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	if err := os.MkdirAll(filepath.Join(project, "runbooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(project, "runbooks", "payment.md"),
		[]byte("Check PAYMENT_SERVICE_ADDR when checkout cannot reach payment.\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	chdirForTest(t, project)
	runCLICommand(
		t,
		"incident", "create", "Checkout payment failure",
		"--id", "incident-chat",
	)
	runCLICommand(
		t,
		"inv", "--record-only",
		"--incident", "incident-chat",
		"payment connection refused",
	)
	r, err := openRuntime(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	backend, err := newInvestigationChatBackend(t.Context(), r, "")
	if err != nil {
		t.Fatal(err)
	}

	for _, request := range []investigationtui.LocalCommandRequest{
		{Name: "stats"},
		{Name: "catalog"},
		{Name: "playbooks"},
		{Name: "incidents"},
		{Name: "issues"},
		{Name: "ingest-preview", Args: []string{"runbooks"}},
	} {
		output, err := backend.ExecuteLocal(t.Context(), request)
		if err != nil {
			t.Fatalf("execute local command %+v: %v", request, err)
		}
		if strings.TrimSpace(output) == "" {
			t.Fatalf("local command returned empty output: %+v", request)
		}
	}
	output, err := backend.ExecuteLocal(t.Context(), investigationtui.LocalCommandRequest{
		Name: "ingest-lexical",
		Args: []string{"runbooks"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "Indexed: 2") ||
		!strings.Contains(output, "lexical-only") {
		t.Fatalf("unexpected confirmed ingestion output:\n%s", output)
	}
	sessions, err := backend.RecentSessions(t.Context(), 1)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("load linked chat session: %v %+v", err, sessions)
	}
	preview, err := backend.ExecuteLocal(t.Context(), investigationtui.LocalCommandRequest{
		Name: "note-preview",
		Args: []string{sessions[0].ID, "observation", "Payment connection refusal confirmed."},
	})
	if err != nil || !strings.Contains(preview, "incident-chat") {
		t.Fatalf("preview incident note: %v\n%s", err, preview)
	}
	noteOutput, err := backend.ExecuteLocal(t.Context(), investigationtui.LocalCommandRequest{
		Name: "incident-note",
		Args: []string{sessions[0].ID, "observation", "Payment connection refusal confirmed."},
	})
	if err != nil || !strings.Contains(noteOutput, "Incident note recorded") {
		t.Fatalf("record incident note: %v\n%s", err, noteOutput)
	}
	closePreview, err := backend.ExecuteLocal(t.Context(), investigationtui.LocalCommandRequest{
		Name: "close-preview",
		Args: []string{"incident", "incident-chat"},
	})
	if err != nil || !strings.Contains(closePreview, "Close incident") {
		t.Fatalf("preview incident close: %v\n%s", err, closePreview)
	}
	closeOutput, err := backend.ExecuteLocal(t.Context(), investigationtui.LocalCommandRequest{
		Name: "close-incident",
		Args: []string{"incident-chat"},
	})
	if err != nil || !strings.Contains(closeOutput, "incident-chat closed") {
		t.Fatalf("close incident: %v\n%s", err, closeOutput)
	}
}

func TestCLIIntegrationInvestigationExistingIncidentWorkflow(t *testing.T) {
	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	chdirForTest(t, project)

	runCLICommand(
		t,
		"incident", "create", "Checkout unavailable",
		"--id", "incident-existing",
		"--summary", "Payment requests are timing out.",
		"--json",
	)
	startJSON := runCLICommand(
		t,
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
	if started.Session.IncidentID != "incident-existing" ||
		started.Session.Status != domain.InvestigationSessionActive {
		t.Fatalf("unexpected linked investigation: %+v", started)
	}

	showJSON := runCLICommand(t, "inv", "show", started.Session.ID, "--json")
	var investigationView investigationDetail
	if err := json.Unmarshal([]byte(showJSON), &investigationView); err != nil {
		t.Fatalf("decode linked investigation detail: %v\n%s", err, showJSON)
	}
	if len(investigationView.Incidents) != 1 ||
		investigationView.Incidents[0].ID != "incident-existing" ||
		len(investigationView.Outcomes) != 0 {
		t.Fatalf("unexpected active investigation detail: %+v", investigationView)
	}
	humanInvestigation := runCLICommand(t, "inv", "show", started.Session.ID)
	if !strings.Contains(humanInvestigation, "Incident: incident-existing") {
		t.Fatalf("human investigation omitted incident link:\n%s", humanInvestigation)
	}

	incidentJSON := runCLICommand(
		t,
		"incident", "show", "incident-existing",
		"--json",
	)
	var incidentView incidentDetail
	if err := json.Unmarshal([]byte(incidentJSON), &incidentView); err != nil {
		t.Fatalf("decode incident detail: %v\n%s", err, incidentJSON)
	}
	if len(incidentView.Investigations) != 1 ||
		incidentView.Investigations[0].ID != started.Session.ID {
		t.Fatalf("incident did not expose linked investigation: %+v", incidentView)
	}
	humanIncident := runCLICommand(t, "incident", "show", "incident-existing")
	if !strings.Contains(humanIncident, "Investigations (1):") ||
		!strings.Contains(humanIncident, started.Session.ID) {
		t.Fatalf("human incident omitted investigation link:\n%s", humanIncident)
	}

	resolutionJSON := runCLICommand(
		t,
		"inv", "resolve", started.Session.ID,
		"--as", "incident",
		"--json",
	)
	var resolution investigation.ResolutionResult
	if err := json.Unmarshal([]byte(resolutionJSON), &resolution); err != nil {
		t.Fatalf("decode existing incident resolution: %v\n%s", err, resolutionJSON)
	}
	if resolution.Incident == nil ||
		resolution.Incident.ID != "incident-existing" ||
		resolution.Session.IncidentID != "incident-existing" ||
		len(resolution.Outcomes) != 1 {
		t.Fatalf("unexpected existing incident resolution: %+v", resolution)
	}
	showJSON = runCLICommand(t, "inv", "show", started.Session.ID, "--json")
	if err := json.Unmarshal([]byte(showJSON), &investigationView); err != nil {
		t.Fatalf("decode resolved linked investigation: %v\n%s", err, showJSON)
	}
	if len(investigationView.Incidents) != 1 ||
		len(investigationView.Outcomes) != 1 {
		t.Fatalf("linked incident was duplicated in detail: %+v", investigationView)
	}
	incidentListJSON := runCLICommand(t, "incident", "list", "--json")
	var incidents []domain.Incident
	if err := json.Unmarshal([]byte(incidentListJSON), &incidents); err != nil {
		t.Fatalf("decode incidents: %v\n%s", err, incidentListJSON)
	}
	if len(incidents) != 1 || incidents[0].ID != "incident-existing" {
		t.Fatalf("existing incident was duplicated: %+v", incidents)
	}

	runCLICommand(t, "incident", "close", "incident-existing", "--json")
	if _, err := executeCLICommand(
		"inv",
		"--incident", "incident-existing",
		"--record-only",
		"new symptom",
	); err == nil || !strings.Contains(err.Error(), "only attach to active incidents") {
		t.Fatalf("expected closed incident rejection, got %v", err)
	}
	if _, err := executeCLICommand(
		"inv",
		"--incident", "missing-incident",
		"--record-only",
		"new symptom",
	); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("expected missing incident rejection, got %v", err)
	}
	if _, err := executeCLICommand(
		"inv",
		"--session", started.Session.ID,
		"--incident", "incident-existing",
		"--record-only",
		"new symptom",
	); err == nil || !strings.Contains(err.Error(), "--incident cannot be used") {
		t.Fatalf("expected incident/session conflict, got %v", err)
	}
}

func TestCLIIntegrationIncidentUpdateAndNotes(t *testing.T) {
	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	chdirForTest(t, project)

	createdJSON := runCLICommand(
		t,
		"incident", "create", "Checkout failures",
		"--id", "incident-managed",
		"--summary", "Customers report checkout errors.",
		"--severity", "high",
		"--service", "shop/checkout",
		"--service", "shop/payment",
		"--json",
	)
	var created domain.Incident
	if err := json.Unmarshal([]byte(createdJSON), &created); err != nil {
		t.Fatalf("decode created incident: %v\n%s", err, createdJSON)
	}
	if created.Severity != domain.IncidentSeverityHigh ||
		len(created.AffectedServices) != 2 {
		t.Fatalf("unexpected created incident: %+v", created)
	}

	updatedJSON := runCLICommand(
		t,
		"incident", "update", "incident-managed",
		"--title", "Checkout payment unavailable",
		"--summary", "Checkout cannot reach the payment endpoint.",
		"--severity", "critical",
		"--service", "shop/checkout",
		"--service", "shop/payment",
		"--service", "infra/dns",
		"--json",
	)
	var updated incidentpkg.Result
	if err := json.Unmarshal([]byte(updatedJSON), &updated); err != nil {
		t.Fatalf("decode updated incident: %v\n%s", err, updatedJSON)
	}
	if updated.Incident.Title != "Checkout payment unavailable" ||
		updated.Incident.Severity != domain.IncidentSeverityCritical ||
		len(updated.Incident.AffectedServices) != 3 {
		t.Fatalf("unexpected incident update: %+v", updated)
	}

	mitigationJSON := runCLICommand(
		t,
		"incident", "note", "incident-managed",
		"--kind", "mitigation",
		"--json",
		"Rolled back the payment endpoint configuration.",
	)
	var mitigation incidentpkg.NoteResult
	if err := json.Unmarshal([]byte(mitigationJSON), &mitigation); err != nil {
		t.Fatalf("decode mitigation note: %v\n%s", err, mitigationJSON)
	}
	if mitigation.Note.Kind != domain.IncidentNoteMitigation ||
		mitigation.Note.Body != "Rolled back the payment endpoint configuration." {
		t.Fatalf("unexpected mitigation note: %+v", mitigation)
	}

	decisionJSON, err := executeCLICommandWithInput(
		"Keep the rollback while validating payment recovery.\n",
		"incident", "note", "incident-managed",
		"--kind", "decision",
		"--json",
	)
	if err != nil {
		t.Fatal(err)
	}
	var decision incidentpkg.NoteResult
	if err := json.Unmarshal([]byte(decisionJSON), &decision); err != nil {
		t.Fatalf("decode stdin decision note: %v\n%s", err, decisionJSON)
	}
	if decision.Note.Kind != domain.IncidentNoteDecision ||
		decision.Note.Body != "Keep the rollback while validating payment recovery." {
		t.Fatalf("unexpected decision note: %+v", decision)
	}

	showJSON := runCLICommand(
		t,
		"incident", "show", "incident-managed",
		"--json",
	)
	var detail incidentDetail
	if err := json.Unmarshal([]byte(showJSON), &detail); err != nil {
		t.Fatalf("decode managed incident detail: %v\n%s", err, showJSON)
	}
	if len(detail.Notes) != 2 ||
		detail.Notes[0].Kind != domain.IncidentNoteMitigation ||
		detail.Notes[1].Kind != domain.IncidentNoteDecision {
		t.Fatalf("unexpected incident notes: %+v", detail.Notes)
	}
	human := runCLICommand(t, "incident", "show", "incident-managed")
	for _, expected := range []string{
		"Severity: critical",
		"Affected services: shop/checkout, shop/payment, infra/dns",
		"Notes (2):",
		"Rolled back the payment endpoint configuration.",
	} {
		if !strings.Contains(human, expected) {
			t.Fatalf("human incident detail missing %q:\n%s", expected, human)
		}
	}

	searchJSON := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "incident",
		"--json",
		"rolled back payment endpoint",
	)
	var results []domain.SearchResult
	if err := json.Unmarshal([]byte(searchJSON), &results); err != nil {
		t.Fatalf("decode incident note search: %v\n%s", err, searchJSON)
	}
	if len(results) != 1 ||
		results[0].DocumentID != "incident-managed" ||
		!strings.Contains(results[0].Content, "Rolled back") {
		t.Fatalf("incident note was not searchable: %+v", results)
	}

	runCLICommand(t, "incident", "close", "incident-managed", "--json")
	closedSearchJSON := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "incident",
		"--json",
		"rolled back payment endpoint",
	)
	if err := json.Unmarshal([]byte(closedSearchJSON), &results); err != nil {
		t.Fatalf("decode closed incident history: %v\n%s", err, closedSearchJSON)
	}
	if len(results) != 1 ||
		!strings.Contains(results[0].Content, "Status: closed") ||
		!strings.Contains(results[0].Content, "Rolled back") {
		t.Fatalf("closing incident lost note history: %+v", results)
	}
	if _, err := executeCLICommand(
		"incident", "update", "incident-managed",
		"--title", "Must fail",
	); err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Fatalf("expected closed incident update rejection, got %v", err)
	}
	if _, err := executeCLICommand(
		"incident", "note", "incident-managed",
		"Must fail",
	); err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Fatalf("expected closed incident note rejection, got %v", err)
	}
}

func TestCLIIntegrationStructuredHypotheses(t *testing.T) {
	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	chdirForTest(t, project)
	runCLICommand(
		t,
		"incident", "create", "Checkout unavailable",
		"--id", "incident-hypotheses",
		"--json",
	)
	createdJSON := runCLICommand(
		t,
		"incident", "hypothesis", "add",
		"incident-hypotheses",
		"The payment deployment introduced a routing regression.",
		"--confidence", "0.55",
		"--author-type", "agent",
		"--author", "test-agent",
		"--json",
	)
	var created incidentpkg.HypothesisResult
	if err := json.Unmarshal([]byte(createdJSON), &created); err != nil {
		t.Fatalf("decode created hypothesis: %v\n%s", err, createdJSON)
	}
	if created.Hypothesis.Status != domain.HypothesisStatusCandidate ||
		created.Hypothesis.Version != 1 ||
		created.Hypothesis.AuthorType != domain.HypothesisAuthorAgent {
		t.Fatalf("unexpected created hypothesis: %+v", created)
	}
	updatedJSON := runCLICommand(
		t,
		"incident", "hypothesis", "update",
		"incident-hypotheses",
		created.Hypothesis.ID,
		"--status", "validated",
		"--rationale", "The deploy and first error timestamps align.",
		"--confidence", "0.94",
		"--support", "observation=evidence:observation:capture-1",
		"--json",
	)
	var updated incidentpkg.HypothesisResult
	if err := json.Unmarshal([]byte(updatedJSON), &updated); err != nil {
		t.Fatalf("decode updated hypothesis: %v\n%s", err, updatedJSON)
	}
	if updated.Hypothesis.Status != domain.HypothesisStatusValidated ||
		updated.Hypothesis.Version != 2 ||
		len(updated.Hypothesis.SupportingEvidence) != 1 {
		t.Fatalf("unexpected updated hypothesis: %+v", updated)
	}
	listJSON := runCLICommand(
		t,
		"incident", "hypothesis", "list",
		"incident-hypotheses",
		"--status", "validated",
		"--json",
	)
	var hypotheses []domain.IncidentHypothesis
	if err := json.Unmarshal([]byte(listJSON), &hypotheses); err != nil {
		t.Fatalf("decode hypotheses: %v\n%s", err, listJSON)
	}
	if len(hypotheses) != 1 || hypotheses[0].ID != created.Hypothesis.ID {
		t.Fatalf("unexpected hypothesis list: %+v", hypotheses)
	}
	showJSON := runCLICommand(t, "incident", "show", "incident-hypotheses", "--json")
	var detail incidentDetail
	if err := json.Unmarshal([]byte(showJSON), &detail); err != nil {
		t.Fatalf("decode incident hypothesis detail: %v\n%s", err, showJSON)
	}
	if len(detail.Hypotheses) != 1 || len(detail.Events) != 3 ||
		detail.Events[1].Type != domain.IncidentEventHypothesisCreated ||
		detail.Events[2].Type != domain.IncidentEventHypothesisUpdated {
		t.Fatalf("unexpected hypothesis detail: %+v", detail)
	}
}

func TestCLIIntegrationAgentReceivesExistingIncidentContext(t *testing.T) {
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	t.Setenv("OPENAI_API_KEY", testutil.TestAPIKey)

	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	configureTestOpenAI(t, project, fakeOpenAI.URL())
	chdirForTest(t, project)
	runCLICommand(
		t,
		"incident", "create", "Checkout unavailable",
		"--id", "incident-context",
		"--summary", "Payment requests are timing out.",
	)
	runCLICommand(
		t,
		"inv",
		"--incident", "incident-context",
		"--json",
		"payment connection refused",
	)
	input := fakeOpenAI.LastResponseInstructions()
	for _, expected := range []string{
		`existing incident "incident-context"`,
		"Checkout unavailable",
		"Payment requests are timing out.",
		"operator-supplied context, not proof",
		"Do not propose creating a duplicate incident",
	} {
		if !strings.Contains(input, expected) {
			t.Fatalf("OpenAI input missing incident context %q:\n%s", expected, input)
		}
	}
}

func TestCLIIntegrationInvestigationInteractiveFlagConflicts(t *testing.T) {
	for _, conflicting := range []string{"--once", "--json", "--record-only"} {
		_, err := executeCLICommand(
			"inv",
			"--interactive",
			conflicting,
			"payment unavailable",
		)
		if err == nil || !strings.Contains(err.Error(), "--interactive cannot be combined") {
			t.Fatalf("expected %s conflict, got %v", conflicting, err)
		}
	}
}

func TestCLIIntegrationInvestigationFailureGuidance(t *testing.T) {
	t.Run("missing API key does not create a session", func(t *testing.T) {
		t.Setenv("OPENAI_API_KEY", "")
		project := newIntegrationProject(t)
		runCLICommand(t, "init", project)
		chdirForTest(t, project)

		_, err := executeCLICommand("inv", "payment unavailable")
		if err == nil ||
			!strings.Contains(err.Error(), "OPENAI_API_KEY") ||
			!strings.Contains(err.Error(), "opslens doctor") ||
			!strings.Contains(err.Error(), "--record-only") {
			t.Fatalf("unexpected missing-key error: %v", err)
		}
		output := runCLICommand(t, "inv", "list", "--json")
		var sessions []domain.InvestigationSession
		if err := json.Unmarshal([]byte(output), &sessions); err != nil {
			t.Fatalf("decode sessions: %v\n%s", err, output)
		}
		if len(sessions) != 0 {
			t.Fatalf("missing-key preflight created sessions: %+v", sessions)
		}
	})

	t.Run("provider failure retains a resumable session", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(
			writer http.ResponseWriter,
			_ *http.Request,
		) {
			http.Error(writer, `{"error":{"message":"model is not accessible"}}`, http.StatusNotFound)
		}))
		defer server.Close()
		t.Setenv("OPENAI_API_KEY", testutil.TestAPIKey)
		project := newIntegrationProject(t)
		runCLICommand(t, "init", project)
		configureTestOpenAI(t, project, server.URL)
		chdirForTest(t, project)

		_, err := executeCLICommand("inv", "payment unavailable")
		if err == nil ||
			!strings.Contains(err.Error(), "agent failed") ||
			!strings.Contains(err.Error(), "model is not accessible") ||
			!strings.Contains(err.Error(), "opslens doctor") ||
			!strings.Contains(err.Error(), "opslens inv -s") {
			t.Fatalf("unexpected provider failure: %v", err)
		}
		output := runCLICommand(
			t,
			"inv", "list",
			"--status", "active",
			"--json",
		)
		var sessions []domain.InvestigationSession
		if err := json.Unmarshal([]byte(output), &sessions); err != nil {
			t.Fatalf("decode sessions: %v\n%s", err, output)
		}
		if len(sessions) != 1 {
			t.Fatalf("provider failure did not retain one session: %+v", sessions)
		}
	})
}

func TestRootHelpLeadsWithInvestigationWorkflow(t *testing.T) {
	output := runCLICommand(t, "--help")
	for _, expected := range []string{
		`Run "opslens"`,
		"symptom, exact error, alert, or piped log dump",
		"uses read-only",
		"asks for an explicit",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("root help missing %q:\n%s", expected, output)
		}
	}
}

func TestCLIOnboardingPrintsSafeNextCommands(t *testing.T) {
	project := t.TempDir()
	initOutput := runCLICommand(t, "init", project)
	for _, expected := range []string{
		"Next:",
		`export OPENAI_API_KEY="your-api-key"`,
		"opslens ingest runbooks --dry-run",
		"opslens ingest runbooks",
		"  opslens\n",
	} {
		if !strings.Contains(initOutput, expected) {
			t.Fatalf("init output missing %q:\n%s", expected, initOutput)
		}
	}

	chdirForTest(t, project)
	investigationOutput := runCLICommand(
		t,
		"inv",
		"--record-only",
		"payment unavailable",
	)
	for _, expected := range []string{
		"Next:",
		"opslens inv -s session-",
		"opslens inv show session-",
		"opslens inv resolve session-",
		"--as incident",
	} {
		if !strings.Contains(investigationOutput, expected) {
			t.Fatalf(
				"investigation output missing %q:\n%s",
				expected,
				investigationOutput,
			)
		}
	}
}

func TestShellQuoteForInitNextCommand(t *testing.T) {
	if got, want := shellQuote("/tmp/operator's project"), `'/tmp/operator'"'"'s project'`; got != want {
		t.Fatalf("shellQuote() = %q, want %q", got, want)
	}
}

func TestCLIIntegrationOpenAIWorkflow(t *testing.T) {
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	t.Setenv("OPENAI_API_KEY", testutil.TestAPIKey)

	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	configureTestOpenAI(t, project, fakeOpenAI.URL())
	chdirForTest(t, project)

	doctor := runCLICommand(t, "doctor")
	for _, expected := range []string{
		"ok  openai",
		"ok  embedding " + testutil.TestEmbeddingModel,
		"ok  answer    " + testutil.TestResponseModel,
	} {
		if !strings.Contains(doctor, expected) {
			t.Fatalf("doctor output missing %q:\n%s", expected, doctor)
		}
	}

	ingestOutput := runCLICommand(t, "ingest", "--batch-size", "1")
	if !strings.Contains(ingestOutput, "2 indexed, 0 unchanged, 2 chunks") {
		t.Fatalf("unexpected ingest output:\n%s", ingestOutput)
	}
	embeddingRequestsAfterFirstIngest := fakeOpenAI.Counts().Embeddings

	secondIngest := runCLICommand(t, "ingest", "--batch-size", "1")
	if !strings.Contains(secondIngest, "0 indexed, 2 unchanged, 0 chunks") {
		t.Fatalf("unexpected second ingest output:\n%s", secondIngest)
	}
	if got := fakeOpenAI.Counts().Embeddings; got != embeddingRequestsAfterFirstIngest {
		t.Fatalf("unchanged ingest made embedding requests: before=%d after=%d", embeddingRequestsAfterFirstIngest, got)
	}

	stats := runCLICommand(t, "stats")
	if !strings.Contains(stats, "Documents: 2\nChunks: 2\nEmbedded chunks: 2") {
		t.Fatalf("unexpected stats:\n%s", stats)
	}

	searchOutput := runCLICommand(t, "search", "--mode", "hybrid", "--json", "checkout cannot reach payment")
	var results []domain.SearchResult
	if err := json.Unmarshal([]byte(searchOutput), &results); err != nil {
		t.Fatalf("decode search output: %v\n%s", err, searchOutput)
	}
	if len(results) == 0 || results[0].Path != "runbooks/payment-unreachable.md" {
		t.Fatalf("unexpected search results: %+v", results)
	}

	answer := runCLICommand(t, "ask", "--mode", "hybrid", "What should the operator inspect first?")
	if !strings.Contains(answer, testutil.TestAnswer) || !strings.Contains(answer, "Sources:") {
		t.Fatalf("unexpected answer:\n%s", answer)
	}
	if input := fakeOpenAI.LastResponseInput(); !strings.Contains(input, "PAYMENT_SERVICE_ADDR") || !strings.Contains(input, "Evidence:") {
		t.Fatalf("Responses API input did not contain retrieved evidence:\n%s", input)
	}

	investigationOutput := runCLICommand(
		t,
		"inv",
		"--json",
		"payment",
		"connection",
		"refused",
	)
	var investigationResult struct {
		Session domain.InvestigationSession `json:"session"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(investigationOutput), &investigationResult); err != nil {
		t.Fatalf("decode investigation output: %v\n%s", err, investigationOutput)
	}
	if investigationResult.Session.Status != domain.InvestigationSessionActive ||
		investigationResult.Run.Text != testutil.TestAgentAnswer ||
		investigationResult.Run.Turns != 2 ||
		investigationResult.Run.ToolCalls != 1 {
		t.Fatalf("unexpected investigation output: %+v", investigationResult)
	}
	activeListOutput := runCLICommand(
		t,
		"inv", "list",
		"--status", "active",
		"--json",
	)
	var activeSessions []domain.InvestigationSession
	if err := json.Unmarshal([]byte(activeListOutput), &activeSessions); err != nil {
		t.Fatalf("decode active investigations: %v\n%s", err, activeListOutput)
	}
	if len(activeSessions) != 1 ||
		activeSessions[0].ID != investigationResult.Session.ID {
		t.Fatalf("unexpected active investigations: %+v", activeSessions)
	}
	showLatestOutput := runCLICommand(t, "inv", "show", "latest", "--json")
	var latestDetail investigationDetail
	if err := json.Unmarshal([]byte(showLatestOutput), &latestDetail); err != nil {
		t.Fatalf("decode latest investigation: %v\n%s", err, showLatestOutput)
	}
	if latestDetail.Session.ID != investigationResult.Session.ID ||
		len(latestDetail.Messages) != 4 ||
		len(latestDetail.ToolExecutions) != 1 {
		t.Fatalf("unexpected latest investigation: %+v", latestDetail)
	}
	followUpOutput := runCLICommand(
		t,
		"inv",
		"--json",
		"--session",
		"latest",
		"Could DNS be involved?",
	)
	var followUpResult struct {
		Message domain.InvestigationMessage `json:"message"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(followUpOutput), &followUpResult); err != nil {
		t.Fatalf("decode investigation follow-up: %v\n%s", err, followUpOutput)
	}
	if followUpResult.Message.Sequence != 4 ||
		followUpResult.Run.Text != testutil.TestFollowUpAnswer ||
		followUpResult.Run.Turns != 2 ||
		followUpResult.Run.ToolCalls != 1 {
		t.Fatalf("unexpected investigation follow-up: %+v", followUpResult)
	}
	resolutionOutput := runCLICommand(
		t,
		"inv", "resolve", "latest",
		"--as", "incident",
		"--as", "bug",
		"--incident-id", "incident-agent",
		"--issue-id", "issue-agent",
		"--json",
	)
	var resolution investigation.ResolutionResult
	if err := json.Unmarshal([]byte(resolutionOutput), &resolution); err != nil {
		t.Fatalf("decode investigation resolution: %v\n%s", err, resolutionOutput)
	}
	if resolution.Session.Status != domain.InvestigationSessionCompleted ||
		resolution.Incident == nil ||
		resolution.Incident.ID != "incident-agent" ||
		resolution.Incident.Summary != testutil.TestFollowUpAnswer ||
		resolution.Issue == nil ||
		resolution.Issue.ID != "issue-agent" ||
		resolution.Issue.Kind != domain.RemediationIssueBug ||
		len(resolution.Outcomes) != 2 {
		t.Fatalf("unexpected investigation resolution: %+v", resolution)
	}
	completedListOutput := runCLICommand(
		t,
		"inv", "list",
		"--status", "completed",
		"--json",
	)
	var completedSessions []domain.InvestigationSession
	if err := json.Unmarshal([]byte(completedListOutput), &completedSessions); err != nil {
		t.Fatalf("decode completed investigations: %v\n%s", err, completedListOutput)
	}
	if len(completedSessions) != 1 ||
		completedSessions[0].ID != investigationResult.Session.ID {
		t.Fatalf("unexpected completed investigations: %+v", completedSessions)
	}
	if _, err := executeCLICommand("inv", "show", "latest"); err == nil ||
		!strings.Contains(err.Error(), "no active investigation session") {
		t.Fatalf("expected no-latest-active error, got %v", err)
	}
	showResolvedOutput := runCLICommand(
		t,
		"inv", "show", investigationResult.Session.ID,
		"--json",
	)
	var resolvedDetail investigationDetail
	if err := json.Unmarshal([]byte(showResolvedOutput), &resolvedDetail); err != nil {
		t.Fatalf("decode resolved investigation: %v\n%s", err, showResolvedOutput)
	}
	if len(resolvedDetail.Messages) != 8 ||
		len(resolvedDetail.ToolExecutions) != 2 ||
		len(resolvedDetail.Outcomes) != 2 ||
		len(resolvedDetail.Incidents) != 1 ||
		len(resolvedDetail.Issues) != 1 {
		t.Fatalf("unexpected resolved investigation detail: %+v", resolvedDetail)
	}
	remediationSearch := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "remediation_issue",
		"--json",
		"DNS hypothesis",
	)
	var remediationResults []domain.SearchResult
	if err := json.Unmarshal([]byte(remediationSearch), &remediationResults); err != nil {
		t.Fatalf("decode remediation search: %v\n%s", err, remediationSearch)
	}
	if len(remediationResults) != 1 ||
		remediationResults[0].EvidenceKind != domain.EvidenceKindRemediation ||
		remediationResults[0].DocumentID != "issue-agent" {
		t.Fatalf("unexpected remediation search: %+v", remediationResults)
	}
	issueListOutput := runCLICommand(
		t,
		"issue", "list",
		"--kind", "bug",
		"--status", "open",
		"--json",
	)
	var issues []domain.RemediationIssue
	if err := json.Unmarshal([]byte(issueListOutput), &issues); err != nil {
		t.Fatalf("decode remediation issue list: %v\n%s", err, issueListOutput)
	}
	if len(issues) != 1 || issues[0].ID != "issue-agent" {
		t.Fatalf("unexpected remediation issue list: %+v", issues)
	}
	issueShowOutput := runCLICommand(t, "issue", "show", "issue-agent", "--json")
	var shownIssue issueDetail
	if err := json.Unmarshal([]byte(issueShowOutput), &shownIssue); err != nil {
		t.Fatalf("decode remediation issue: %v\n%s", err, issueShowOutput)
	}
	if shownIssue.Description != testutil.TestFollowUpAnswer ||
		len(shownIssue.Investigations) != 1 ||
		shownIssue.Investigations[0].ID != investigationResult.Session.ID {
		t.Fatalf("unexpected remediation issue: %+v", shownIssue)
	}
	updateIssueOutput := runCLICommand(
		t,
		"issue", "update", "issue-agent",
		"--kind", "task",
		"--title", "Track payment configuration correction",
		"--description", "Validate and deploy the corrected payment address.",
		"--json",
	)
	var updatedIssueResult struct {
		Issue domain.RemediationIssue `json:"issue"`
	}
	if err := json.Unmarshal([]byte(updateIssueOutput), &updatedIssueResult); err != nil {
		t.Fatalf("decode updated remediation issue: %v\n%s", err, updateIssueOutput)
	}
	if updatedIssueResult.Issue.Kind != domain.RemediationIssueTask ||
		updatedIssueResult.Issue.Title != "Track payment configuration correction" {
		t.Fatalf("unexpected updated remediation issue: %+v", updatedIssueResult)
	}
	closeIssueOutput := runCLICommand(
		t,
		"issue", "close", "issue-agent",
		"--description", "Corrected payment address was deployed.",
		"--json",
	)
	var closedIssueResult struct {
		Issue domain.RemediationIssue `json:"issue"`
	}
	if err := json.Unmarshal([]byte(closeIssueOutput), &closedIssueResult); err != nil {
		t.Fatalf("decode closed remediation issue: %v\n%s", err, closeIssueOutput)
	}
	if closedIssueResult.Issue.Status != domain.RemediationIssueStatusClosed ||
		closedIssueResult.Issue.ClosedAt == nil ||
		closedIssueResult.Issue.Description != "Corrected payment address was deployed." {
		t.Fatalf("unexpected closed remediation issue: %+v", closedIssueResult)
	}
	closedIssueList := runCLICommand(
		t,
		"issue", "list",
		"--kind", "task",
		"--status", "closed",
		"--json",
	)
	if err := json.Unmarshal([]byte(closedIssueList), &issues); err != nil {
		t.Fatalf("decode closed issue list: %v\n%s", err, closedIssueList)
	}
	if len(issues) != 1 || issues[0].ID != "issue-agent" {
		t.Fatalf("unexpected closed issue list: %+v", issues)
	}
	closedEvidenceOutput := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "remediation_issue",
		"--json",
		"corrected payment address deployed",
	)
	if err := json.Unmarshal([]byte(closedEvidenceOutput), &remediationResults); err != nil {
		t.Fatalf("decode closed remediation evidence: %v\n%s", err, closedEvidenceOutput)
	}
	if len(remediationResults) != 1 ||
		!strings.Contains(remediationResults[0].Content, "Status: closed") ||
		!strings.Contains(remediationResults[0].Content, "Kind: task") {
		t.Fatalf("stale closed remediation evidence: %+v", remediationResults)
	}
	showUpdatedResolution := runCLICommand(
		t,
		"inv", "show", investigationResult.Session.ID,
		"--json",
	)
	if err := json.Unmarshal([]byte(showUpdatedResolution), &resolvedDetail); err != nil {
		t.Fatalf("decode updated resolution detail: %v\n%s", err, showUpdatedResolution)
	}
	if resolvedDetail.Outcomes[1].IssueKind != string(domain.RemediationIssueTask) ||
		resolvedDetail.Issues[0].Status != domain.RemediationIssueStatusClosed {
		t.Fatalf("stale remediation outcome detail: %+v", resolvedDetail)
	}
	if _, err := executeCLICommand(
		"issue", "update", "issue-agent",
		"--title", "must fail",
	); err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Fatalf("expected closed issue update rejection, got %v", err)
	}
	if _, err := executeCLICommand(
		"inv",
		"--session", investigationResult.Session.ID,
		"one more question",
	); err == nil || !strings.Contains(err.Error(), "is not active") {
		t.Fatalf("expected completed-session follow-up rejection, got %v", err)
	}

	counts := fakeOpenAI.Counts()
	if counts.Models != 1 || counts.Embeddings != 5 || counts.Responses != 5 {
		t.Fatalf("unexpected OpenAI request counts: %+v", counts)
	}
}

func TestCLIIntegrationStructuredPlaybookValidationAndIngestion(t *testing.T) {
	project := t.TempDir()
	runCLICommand(t, "init", project)
	chdirForTest(t, project)
	path := filepath.Join(
		project,
		"playbooks",
		"database-pool.opslens-playbook.yaml",
	)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`apiVersion: opslens.playbook/v1alpha1
kind: InvestigationPlaybook
metadata:
  id: database-pool-exhausted
  title: Database connection pool exhausted
  version: 1.0.0
  owners:
    - api-team
  lastReviewed: "2026-07-30"
spec:
  services:
    - prod/api
  triggers:
    errors:
      - connection pool exhausted
  evidence:
    - id: database-pool-usage
      kind: metric
      service: prod/api
      purpose: Measure active database connections.
      query:
        language: promql
        expression: sum(api_database_connections_active)
  investigation:
    - id: measure-pool
      instruction: Compare active connections with the configured pool limit.
      evidenceRefs:
        - database-pool-usage
  mitigations:
    - id: reduce-load
      action: Reduce non-critical database traffic.
      risk: Throttling can delay background work.
      requiresApproval: true
      validation:
        - Confirm connection usage falls below the limit.
      rollback:
        - Restore background traffic gradually after recovery.
`), 0o600); err != nil {
		t.Fatal(err)
	}

	validateJSON := runCLICommand(
		t,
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
		validations[0].ID != "database-pool-exhausted" ||
		validations[0].Queries != 1 {
		t.Fatalf("unexpected playbook validation: %+v", validations)
	}

	output := runCLICommand(
		t,
		"ingest",
		"playbooks",
		"--no-embeddings",
	)
	if !strings.Contains(output, "1 indexed") {
		t.Fatalf("unexpected playbook ingestion output:\n%s", output)
	}
	queryOutput := runCLICommand(
		t,
		"search",
		"--mode",
		"lexical",
		"--evidence-kind",
		"query",
		"--service",
		"prod/api",
		"--json",
		"database-pool-usage",
	)
	var queryResults []domain.SearchResult
	if err := json.Unmarshal([]byte(queryOutput), &queryResults); err != nil {
		t.Fatalf("decode playbook query search: %v\n%s", err, queryOutput)
	}
	if len(queryResults) == 0 ||
		queryResults[0].EvidenceKind != domain.EvidenceKindQuery ||
		queryResults[0].Path != "playbooks/database-pool.opslens-playbook.yaml" ||
		!strings.Contains(queryResults[0].Content, "Query: database-pool-usage") {
		t.Fatalf("unexpected playbook query results: %+v", queryResults)
	}
	runbookOutput := runCLICommand(
		t,
		"search",
		"--mode",
		"lexical",
		"--json",
		"connection pool exhausted",
	)
	var runbookResults []domain.SearchResult
	if err := json.Unmarshal([]byte(runbookOutput), &runbookResults); err != nil {
		t.Fatalf("decode structured playbook search: %v\n%s", err, runbookOutput)
	}
	if len(runbookResults) == 0 ||
		runbookResults[0].Path != "playbooks/database-pool.opslens-playbook.yaml" {
		t.Fatalf("structured playbook was not searchable: %+v", runbookResults)
	}
}

func TestCLIIntegrationPlaybookValidationDoesNotRequireInitialization(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, "standalone.opslens-playbook.yaml")
	if err := os.WriteFile(path, []byte(`apiVersion: opslens.playbook/v1alpha1
kind: InvestigationPlaybook
metadata:
  id: standalone
  title: Standalone validation
  version: 1.0.0
  owners:
    - platform-team
  lastReviewed: "2026-07-30"
spec:
  triggers:
    symptoms:
      - A service is unavailable.
  investigation:
    - id: collect-evidence
      instruction: Collect current logs and metrics before forming a conclusion.
`), 0o600); err != nil {
		t.Fatal(err)
	}
	chdirForTest(t, project)
	output := runCLICommand(t, "playbook", "validate", ".", "--json")
	var validations []playbookpkg.ValidationResult
	if err := json.Unmarshal([]byte(output), &validations); err != nil {
		t.Fatalf("decode standalone validation: %v\n%s", err, output)
	}
	if len(validations) != 1 || validations[0].ID != "standalone" {
		t.Fatalf("unexpected standalone validation: %+v", validations)
	}
	if _, err := os.Stat(config.ConfigPath(project)); !os.IsNotExist(err) {
		t.Fatalf("validation unexpectedly initialized project: %v", err)
	}
}

func TestCLIIntegrationInvestigationLoopHardening(t *testing.T) {
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	t.Setenv("OPENAI_API_KEY", testutil.TestAPIKey)

	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	configureTestOpenAI(t, project, fakeOpenAI.URL())
	chdirForTest(t, project)
	runCLICommand(t, "ingest", "--no-embeddings")

	stdout, stderr, err := executeCLICommandStreams(
		"",
		"inv",
		"--once",
		"exercise loop hardening for payment connection refused",
	)
	if err != nil {
		t.Fatalf(
			"run loop-hardening investigation: %v\nstdout:\n%s\nstderr:\n%s",
			err,
			stdout,
			stderr,
		)
	}
	if !strings.Contains(stdout, testutil.TestLoopFinalAnswer) ||
		!strings.Contains(stdout, "Agent: 6 turn(s), 5 tool call(s)") {
		t.Fatalf("unexpected loop-hardening output:\n%s", stdout)
	}
	for _, expected := range []string{
		"Investigating (turn 1/6)...",
		"Running search_runbooks...",
		"Finished search_runbooks (succeeded).",
		"Finished search_runbooks (failed).",
		"Synthesizing findings (turn 6/6)...",
		"Investigation complete.",
	} {
		if !strings.Contains(stderr, expected) {
			t.Fatalf("progress output missing %q:\n%s", expected, stderr)
		}
	}
	if strings.Count(stderr, "Running search_runbooks...") != 5 {
		t.Fatalf("unexpected tool progress count:\n%s", stderr)
	}

	detailJSON := runCLICommand(t, "inv", "show", "latest", "--json")
	var detail investigationDetail
	if err := json.Unmarshal([]byte(detailJSON), &detail); err != nil {
		t.Fatalf("decode loop-hardening detail: %v\n%s", err, detailJSON)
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
	if counts := fakeOpenAI.Counts(); counts.Responses != 6 {
		t.Fatalf("forced synthesis used %d model turns, want 6", counts.Responses)
	}

	jsonOutput, jsonProgress, err := executeCLICommandStreams(
		"",
		"inv",
		"--json",
		"payment connection refused",
	)
	if err != nil {
		t.Fatalf("run JSON investigation: %v", err)
	}
	if jsonProgress != "" {
		t.Fatalf("JSON investigation wrote progress to stderr:\n%s", jsonProgress)
	}
	var result struct {
		Run investigation.RunResult `json:"run"`
	}
	if err := json.Unmarshal([]byte(jsonOutput), &result); err != nil {
		t.Fatalf("decode JSON investigation: %v\n%s", err, jsonOutput)
	}
	if result.Run.Text != testutil.TestAgentAnswer {
		t.Fatalf("unexpected JSON investigation: %+v", result)
	}
}

func TestCLIIntegrationSafeIngestDryRun(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	project := newIntegrationProject(t)
	runCLICommand(t, "init", project)
	if err := os.WriteFile(
		filepath.Join(project, ".opslensignore"),
		[]byte("generated/\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(project, ".env"),
		[]byte("TOKEN=environment_secret_marker\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, "generated"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(project, "generated", "ignored.md"),
		[]byte("generated_ignore_marker\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(project, "safe.md"),
		[]byte("# Safe\nsafe_ingest_marker\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	chdirForTest(t, project)

	dryRunJSON := runCLICommand(t, "ingest", "--dry-run", "--json")
	if strings.Contains(dryRunJSON, "environment_secret_marker") {
		t.Fatalf("dry-run exposed file contents:\n%s", dryRunJSON)
	}
	var selection ingest.Selection
	if err := json.Unmarshal([]byte(dryRunJSON), &selection); err != nil {
		t.Fatalf("decode dry-run selection: %v\n%s", err, dryRunJSON)
	}
	statuses := make(map[string]ingest.FileStatus, len(selection.Files))
	for _, decision := range selection.Files {
		statuses[decision.Path] = decision.Status
	}
	if statuses[".env"] != ingest.FileSensitive ||
		statuses["generated/"] != ingest.FileIgnored ||
		statuses["safe.md"] != ingest.FileIncluded {
		t.Fatalf("unexpected selection decisions: %+v", selection.Files)
	}
	statsBefore := runCLICommand(t, "stats")
	if !strings.Contains(statsBefore, "Documents: 0\nChunks: 0") {
		t.Fatalf("dry-run modified the index:\n%s", statsBefore)
	}

	reportJSON := runCLICommand(
		t,
		"ingest",
		"--no-embeddings",
		"--json",
	)
	var report ingest.Report
	if err := json.Unmarshal([]byte(reportJSON), &report); err != nil {
		t.Fatalf("decode ingestion report: %v\n%s", err, reportJSON)
	}
	if report.Indexed != 3 ||
		report.Sensitive < 2 ||
		report.Ignored != 1 {
		t.Fatalf("unexpected ingestion report: %+v", report)
	}
	safeResultsJSON := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--json",
		"safe_ingest_marker",
	)
	var safeResults []domain.SearchResult
	if err := json.Unmarshal([]byte(safeResultsJSON), &safeResults); err != nil {
		t.Fatalf("decode safe search: %v\n%s", err, safeResultsJSON)
	}
	if len(safeResults) != 1 || safeResults[0].Path != "safe.md" {
		t.Fatalf("safe document not indexed: %+v", safeResults)
	}
	for _, query := range []string{
		"environment_secret_marker",
		"generated_ignore_marker",
	} {
		output := runCLICommand(
			t,
			"search",
			"--mode", "lexical",
			"--json",
			query,
		)
		var results []domain.SearchResult
		if err := json.Unmarshal([]byte(output), &results); err != nil {
			t.Fatalf("decode excluded search for %q: %v\n%s", query, err, output)
		}
		if len(results) != 0 {
			t.Fatalf("excluded content %q was indexed: %+v", query, results)
		}
	}
}

func TestCLIIntegrationDoctorWithoutAPIKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	project := t.TempDir()
	runCLICommand(t, "init", project)
	chdirForTest(t, project)

	output := runCLICommand(t, "doctor")
	if !strings.Contains(output, "warn openai    OPENAI_API_KEY is not set") ||
		!strings.Contains(output, "lexical search is ready") {
		t.Fatalf("unexpected doctor output:\n%s", output)
	}
}

func TestCLIIntegrationCatalogWorkflow(t *testing.T) {
	project := t.TempDir()
	runCLICommand(t, "init", project)
	writeCatalogManifest(t, project, `{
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
        "attributes": ["status", "method"]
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
        "name": "payment connection errors",
        "language": "logql",
        "provider": "loki",
        "purpose": "incident",
        "query": "{service_name=\"payment\"} |= \"connection refused\""
      }
    ]
  }]
}`)
	chdirForTest(t, project)

	buildOutput := runCLICommand(t, "catalog", "build", "--json")
	var report catalogBuildReport
	if err := json.Unmarshal([]byte(buildOutput), &report); err != nil {
		t.Fatalf("decode catalog build output: %v\n%s", err, buildOutput)
	}
	if report.Services != 1 || report.Signals != 2 || report.Queries != 1 ||
		report.SourcePath != "opslens.catalog.json" ||
		report.WorkspaceID != "local" {
		t.Fatalf("unexpected catalog build report: %+v", report)
	}

	listOutput := runCLICommand(t, "catalog", "list", "--kind", "metric", "--json")
	var catalog catalogListOutput
	if err := json.Unmarshal([]byte(listOutput), &catalog); err != nil {
		t.Fatalf("decode catalog list output: %v\n%s", err, listOutput)
	}
	if len(catalog.Services) != 1 ||
		len(catalog.Signals) != 1 ||
		len(catalog.Queries) != 1 ||
		catalog.Services[0].Key != "shop/payment" ||
		catalog.Signals[0].Name != "payment_request_failures_total" ||
		catalog.Queries[0].Language != domain.QueryLanguageLogQL ||
		catalog.Signals[0].Source.StartLine != 1 {
		t.Fatalf("unexpected catalog list: %+v", catalog)
	}
	searchOutput := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "signal",
		"--service", "shop/payment",
		"--json",
		"payment_request_failures_total",
	)
	var projected []domain.SearchResult
	if err := json.Unmarshal([]byte(searchOutput), &projected); err != nil {
		t.Fatalf("decode projected signal search: %v\n%s", err, searchOutput)
	}
	if len(projected) != 1 ||
		projected[0].EvidenceKind != domain.EvidenceKindSignal ||
		projected[0].ServiceKey != "shop/payment" ||
		projected[0].Path != "opslens.catalog.json" {
		t.Fatalf("unexpected projected signal search: %+v", projected)
	}
	queryOutput := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "query",
		"--service", "shop/payment",
		"--json",
		"connection refused",
	)
	var queryResults []domain.SearchResult
	if err := json.Unmarshal([]byte(queryOutput), &queryResults); err != nil {
		t.Fatalf("decode projected query search: %v\n%s", err, queryOutput)
	}
	if len(queryResults) != 1 ||
		queryResults[0].EvidenceKind != domain.EvidenceKindQuery ||
		queryResults[0].Path != "opslens.catalog.json" {
		t.Fatalf("unexpected projected query search: %+v", queryResults)
	}

	writeCatalogManifest(t, project, `{
  "version": 1,
  "services": [{
    "namespace": "shop",
    "name": "payment",
    "signals": [{
      "kind": "log",
      "name": "payment_connection_refused",
      "template": "payment connection refused: {error}",
      "severity": "ERROR"
    }]
  }]
}`)
	rebuildOutput := runCLICommand(t, "catalog", "build")
	if !strings.Contains(rebuildOutput, "1 service, 1 signal, and 0 queries") {
		t.Fatalf("unexpected catalog rebuild output:\n%s", rebuildOutput)
	}
	listOutput = runCLICommand(t, "catalog", "list", "--json")
	if err := json.Unmarshal([]byte(listOutput), &catalog); err != nil {
		t.Fatalf("decode rebuilt catalog: %v\n%s", err, listOutput)
	}
	if len(catalog.Services) != 1 ||
		len(catalog.Signals) != 1 ||
		len(catalog.Queries) != 0 ||
		catalog.Signals[0].Name != "payment_connection_refused" {
		t.Fatalf("catalog reconciliation retained stale records: %+v", catalog)
	}
	searchOutput = runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "signal",
		"--json",
		"payment_request_failures_total",
	)
	if err := json.Unmarshal([]byte(searchOutput), &projected); err != nil {
		t.Fatalf("decode pruned signal search: %v\n%s", err, searchOutput)
	}
	if len(projected) != 0 {
		t.Fatalf("removed signal remained searchable: %+v", projected)
	}
	queryOutput = runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "query",
		"--json",
		"connection refused",
	)
	if err := json.Unmarshal([]byte(queryOutput), &queryResults); err != nil {
		t.Fatalf("decode pruned query search: %v\n%s", err, queryOutput)
	}
	if len(queryResults) != 0 {
		t.Fatalf("removed query remained searchable: %+v", queryResults)
	}
}

func TestCLIIntegrationPrometheusRuleImportWorkflow(t *testing.T) {
	project := t.TempDir()
	runCLICommand(t, "init", project)
	rulesPath := filepath.Join(project, "observability", "payment.rules.yml")
	if err := os.MkdirAll(filepath.Dir(rulesPath), 0o700); err != nil {
		t.Fatal(err)
	}
	writePrometheusRules(t, rulesPath, true)
	chdirForTest(t, project)

	importOutput := runCLICommand(
		t,
		"catalog", "import-prometheus", "observability/payment.rules.yml",
		"--service", "shop/payment",
		"--json",
	)
	var report catalogBuildReport
	if err := json.Unmarshal([]byte(importOutput), &report); err != nil {
		t.Fatalf("decode Prometheus import output: %v\n%s", err, importOutput)
	}
	if report.Services != 0 ||
		report.Signals != 2 ||
		report.Queries != 2 ||
		report.SourcePath != "observability/payment.rules.yml" {
		t.Fatalf("unexpected Prometheus import report: %+v", report)
	}

	listOutput := runCLICommand(
		t,
		"catalog", "list",
		"--service", "shop/payment",
		"--language", "promql",
		"--json",
	)
	var catalog catalogListOutput
	if err := json.Unmarshal([]byte(listOutput), &catalog); err != nil {
		t.Fatalf("decode imported catalog: %v\n%s", err, listOutput)
	}
	if len(catalog.Signals) != 2 ||
		len(catalog.Queries) != 2 ||
		catalog.Queries[0].Source.Path != "observability/payment.rules.yml" ||
		catalog.Queries[0].Source.StartLine <= 1 {
		t.Fatalf("unexpected imported rules: %+v", catalog)
	}

	searchOutput := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "query",
		"--service", "shop/payment",
		"--json",
		"CheckoutPaymentFailuresHigh",
	)
	var results []domain.SearchResult
	if err := json.Unmarshal([]byte(searchOutput), &results); err != nil {
		t.Fatalf("decode Prometheus query search: %v\n%s", err, searchOutput)
	}
	if len(results) != 1 ||
		results[0].EvidenceKind != domain.EvidenceKindQuery ||
		results[0].StartLine <= 1 {
		t.Fatalf("unexpected Prometheus query search: %+v", results)
	}

	writePrometheusRules(t, rulesPath, false)
	runCLICommand(
		t,
		"catalog", "import-prometheus", "observability/payment.rules.yml",
		"--service", "shop/payment",
	)
	listOutput = runCLICommand(t, "catalog", "list", "--language", "promql", "--json")
	if err := json.Unmarshal([]byte(listOutput), &catalog); err != nil {
		t.Fatalf("decode reconciled rules: %v\n%s", err, listOutput)
	}
	if len(catalog.Signals) != 1 ||
		len(catalog.Queries) != 1 ||
		catalog.Queries[0].Name != "CheckoutPaymentFailuresHigh" {
		t.Fatalf("rule reconciliation retained stale records: %+v", catalog)
	}
	searchOutput = runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "query",
		"--json",
		"checkout_payment_failure_rate5m",
	)
	if err := json.Unmarshal([]byte(searchOutput), &results); err != nil {
		t.Fatalf("decode pruned rule search: %v\n%s", err, searchOutput)
	}
	if len(results) != 0 {
		t.Fatalf("removed recording rule remained searchable: %+v", results)
	}
}

func TestCLIIntegrationPrometheusTelemetryWorkflow(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		if request.Method != http.MethodPost ||
			request.URL.Path != "/api/v1/query_range" ||
			request.Header.Get("Authorization") != "Bearer integration-token" {
			t.Errorf("unexpected Prometheus request: %s %s auth=%q",
				request.Method,
				request.URL.Path,
				request.Header.Get("Authorization"),
			)
		}
		if err := request.ParseForm(); err != nil {
			t.Error(err)
		}
		if request.Form.Get("query") != "sum(rate(payment_request_failures_total[5m]))" ||
			request.Form.Get("step") != "30" {
			t.Errorf("unexpected Prometheus query form: %v", request.Form)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{
  "status": "success",
  "data": {
    "resultType": "matrix",
    "result": [{
      "metric": {"__name__": "payment_request_failures_total", "status": "unavailable"},
      "values": [[1785056400, "2"], [1785056430, "8"], [1785056460, "5"]]
    }]
  }
}`)
	}))
	defer server.Close()
	t.Setenv("PROMETHEUS_BEARER_TOKEN", "integration-token")

	project := t.TempDir()
	runCLICommand(t, "init", project)
	writeCatalogManifest(t, project, `{
  "version": 1,
  "services": [{
    "namespace": "shop",
    "name": "payment",
    "signals": [{
      "kind": "metric",
      "name": "payment_request_failures_total"
    }],
    "queries": [{
      "name": "payment failure rate",
      "language": "promql",
      "provider": "prometheus",
      "purpose": "incident",
      "query": "sum(rate(payment_request_failures_total[5m]))"
    }]
  }]
}`)
	configurePrometheus(t, project, server.URL)
	chdirForTest(t, project)
	runCLICommand(t, "catalog", "build")
	runCLICommand(
		t,
		"incident", "create", "Payment failures",
		"--id", "incident-prometheus",
		"--start", "2026-07-26T09:00:00Z",
	)

	captureJSON := runCLICommand(
		t,
		"telemetry", "query-prometheus",
		"--query", "payment failure rate",
		"--service", "shop/payment",
		"--start", "2026-07-26T09:00:00Z",
		"--end", "2026-07-26T09:01:00Z",
		"--step", "30s",
		"--incident", "incident-prometheus",
		"--id", "prometheus-capture",
		"--json",
	)
	var captured domain.ObservationWindow
	if err := json.Unmarshal([]byte(captureJSON), &captured); err != nil {
		t.Fatalf("decode Prometheus capture: %v\n%s", err, captureJSON)
	}
	if requests != 1 ||
		captured.ID != "prometheus-capture" ||
		captured.Provider != "prometheus" ||
		captured.IncidentID != "incident-prometheus" ||
		captured.SourceQuery != "sum(rate(payment_request_failures_total[5m]))" ||
		captured.SourceURL != server.URL+"/api/v1/query_range" ||
		len(captured.MetricSummaries) != 1 ||
		captured.MetricSummaries[0].Name != "payment_request_failures_total" ||
		captured.MetricSummaries[0].Minimum != 2 ||
		captured.MetricSummaries[0].Maximum != 8 ||
		captured.MetricSummaries[0].Average != 5 ||
		captured.MetricSummaries[0].Last != 5 ||
		captured.MetricSummaries[0].SampleCount != 3 ||
		len(captured.UnmatchedSignals) != 0 {
		t.Fatalf("unexpected Prometheus observation: %+v", captured)
	}

	showJSON := runCLICommand(t, "telemetry", "show", "prometheus-capture", "--json")
	var stored domain.ObservationWindow
	if err := json.Unmarshal([]byte(showJSON), &stored); err != nil {
		t.Fatalf("decode stored Prometheus observation: %v\n%s", err, showJSON)
	}
	if stored.SourceQuery != captured.SourceQuery ||
		stored.SourceURL != captured.SourceURL ||
		len(stored.MetricSummaries) != 1 {
		t.Fatalf("stored Prometheus observation differs: captured=%+v stored=%+v", captured, stored)
	}

	searchJSON := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "observation",
		"--incident", "incident-prometheus",
		"--json",
		"payment_request_failures_total",
	)
	var results []domain.SearchResult
	if err := json.Unmarshal([]byte(searchJSON), &results); err != nil {
		t.Fatalf("decode Prometheus observation search: %v\n%s", err, searchJSON)
	}
	if len(results) != 1 ||
		results[0].EvidenceKind != domain.EvidenceKindObservation ||
		results[0].SourceURL != server.URL+"/api/v1/query_range" {
		t.Fatalf("unexpected Prometheus observation search: %+v", results)
	}
}

func TestCLIIntegrationTraceTelemetryAndAgentWorkflow(t *testing.T) {
	tempoRequests := 0
	tempoServer := httptest.NewServer(http.HandlerFunc(func(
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
		  "durationMs":125,
		  "spanSets":[{"matched":1,"spans":[{"spanID":"0123456789abcdef"}]}]
		}]}`)
	}))
	defer tempoServer.Close()
	jaegerRequests := 0
	jaegerServer := httptest.NewServer(http.HandlerFunc(func(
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
		  "spanCount":8,
		  "errorSpanCount":1
		}]}}`)
	}))
	defer jaegerServer.Close()
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	t.Setenv("OPENAI_API_KEY", testutil.TestAPIKey)

	project := t.TempDir()
	runCLICommand(t, "init", project)
	configureTestOpenAI(t, project, fakeOpenAI.URL())
	configureTempo(t, project, tempoServer.URL)
	configureJaeger(t, project, jaegerServer.URL)
	writeCatalogManifest(t, project, `{
  "version": 1,
  "services": [{
    "namespace": "shop",
    "name": "payment",
    "signals": [{"kind":"span","name":"POST /charge"}],
    "queries": [
      {
        "name": "failed payment traces",
        "language": "traceql",
        "provider": "tempo",
        "purpose": "incident",
        "query": "{ status = error }"
      },
      {
        "name": "failed payment summaries",
        "language": "jaeger",
        "provider": "jaeger",
        "purpose": "incident",
        "query": "{\"serviceName\":\"payment\",\"attributes\":{\"error\":\"true\"}}"
      }
    ]
  }]
}`)
	chdirForTest(t, project)
	runCLICommand(t, "catalog", "build")

	for _, capture := range []struct {
		command  string
		query    string
		id       string
		provider string
		traceID  string
	}{
		{
			command:  "query-tempo",
			query:    "failed payment traces",
			id:       "tempo-capture",
			provider: "tempo",
			traceID:  "0123456789abcdef0123456789abcdef",
		},
		{
			command:  "query-jaeger",
			query:    "failed payment summaries",
			id:       "jaeger-capture",
			provider: "jaeger",
			traceID:  "fedcba9876543210fedcba9876543210",
		},
	} {
		output := runCLICommand(
			t,
			"telemetry", capture.command,
			"--query", capture.query,
			"--service", "shop/payment",
			"--start", "2026-07-26T09:00:00Z",
			"--end", "2026-07-26T09:01:00Z",
			"--limit", "25",
			"--id", capture.id,
			"--json",
		)
		var observation domain.ObservationWindow
		if err := json.Unmarshal([]byte(output), &observation); err != nil {
			t.Fatalf("decode %s observation: %v\n%s", capture.provider, err, output)
		}
		if observation.ID != capture.id ||
			observation.Provider != capture.provider ||
			len(observation.TraceReferences) != 1 ||
			observation.TraceReferences[0].TraceID != capture.traceID ||
			len(observation.UnmatchedSignals) != 0 {
			t.Fatalf("unexpected %s observation: %+v", capture.provider, observation)
		}
	}

	agentOutput := runCLICommand(
		t,
		"inv",
		"--json",
		"Query live Tempo for failed payment traces now.",
	)
	var agentResult struct {
		Session domain.InvestigationSession `json:"session"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(agentOutput), &agentResult); err != nil {
		t.Fatalf("decode Tempo investigation: %v\n%s", err, agentOutput)
	}
	if agentResult.Run.Text != testutil.TestLiveTracesAnswer ||
		agentResult.Run.ToolCalls != 1 ||
		tempoRequests != 2 ||
		jaegerRequests != 1 {
		t.Fatalf(
			"unexpected trace workflow: tempo=%d jaeger=%d result=%+v",
			tempoRequests,
			jaegerRequests,
			agentResult,
		)
	}
	detailJSON := runCLICommand(
		t,
		"inv", "show", agentResult.Session.ID,
		"--json",
	)
	var detail investigationDetail
	if err := json.Unmarshal([]byte(detailJSON), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.ToolExecutions) != 1 ||
		detail.ToolExecutions[0].ToolName != "query_tempo" ||
		detail.ToolExecutions[0].Status != domain.ToolExecutionSucceeded ||
		!strings.Contains(
			string(detail.ToolExecutions[0].Result),
			"0123456789abcdef0123456789abcdef",
		) {
		t.Fatalf("unexpected Tempo tool audit: %+v", detail.ToolExecutions)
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
	if len(observations) != 2 {
		t.Fatalf("agent live trace query was unexpectedly persisted: %+v", observations)
	}
}

func TestCLIIntegrationInvestigationAgentQueriesLiveObservability(t *testing.T) {
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	t.Setenv("OPENAI_API_KEY", testutil.TestAPIKey)
	t.Setenv("LOKI_BEARER_TOKEN", "integration-loki-token")
	t.Setenv("LOKI_TENANT_ID", "")
	t.Setenv("LOKI_USERNAME", "")
	t.Setenv("LOKI_PASSWORD", "")

	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		requests++
		query := request.URL.Query()
		if request.Method != http.MethodGet ||
			request.URL.Path != "/loki/api/v1/query_range" ||
			request.Header.Get("Authorization") != "Bearer integration-loki-token" ||
			query.Get("query") != `{service_name="payment"} |= "connection refused"` ||
			query.Get("direction") != "forward" ||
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
	defer server.Close()
	prometheusRequests := 0
	prometheusServer := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		prometheusRequests++
		if err := request.ParseForm(); err != nil {
			t.Error(err)
		}
		if request.Method != http.MethodPost ||
			request.URL.Path != "/api/v1/query_range" ||
			request.Form.Get("query") != "sum(rate(payment_request_failures_total[5m]))" ||
			request.Form.Get("step") != "30" {
			t.Errorf(
				"unexpected agent Prometheus request: %s %s form=%v",
				request.Method,
				request.URL.Path,
				request.Form,
			)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{
  "status": "success",
  "data": {
    "resultType": "matrix",
    "result": [{
      "metric": {"__name__": "payment_request_failures_total"},
      "values": [[1785056400, "3"], [1785056430, "9"], [1785056460, "6"]]
    }]
  }
}`)
	}))
	defer prometheusServer.Close()

	project := t.TempDir()
	runCLICommand(t, "init", project)
	configureTestOpenAI(t, project, fakeOpenAI.URL())
	configureLoki(t, project, server.URL)
	configurePrometheus(t, project, prometheusServer.URL)
	writeCatalogManifest(t, project, `{
  "version": 1,
  "services": [{
    "namespace": "shop",
    "name": "payment",
    "signals": [
      {
        "kind": "log",
        "name": "payment_connection_refused"
      },
      {
        "kind": "metric",
        "name": "payment_request_failures_total"
      }
    ],
    "queries": [
      {
        "name": "payment connection errors",
        "language": "logql",
        "provider": "loki",
        "purpose": "incident",
        "query": "{service_name=\"payment\"} |= \"connection refused\""
      },
      {
        "name": "payment failure rate",
        "language": "promql",
        "provider": "prometheus",
        "purpose": "incident",
        "query": "sum(rate(payment_request_failures_total[5m]))"
      }
    ]
  }]
}`)
	chdirForTest(t, project)
	runCLICommand(t, "catalog", "build")

	output := runCLICommand(
		t,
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
	if requests != 1 ||
		result.Run.Text != testutil.TestLiveTelemetryAnswer ||
		result.Run.Turns != 2 ||
		result.Run.ToolCalls != 1 {
		t.Fatalf("unexpected live investigation: requests=%d result=%+v", requests, result)
	}

	detailJSON := runCLICommand(t, "inv", "show", result.Session.ID, "--json")
	var detail investigationDetail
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

	prometheusOutput := runCLICommand(
		t,
		"inv",
		"--json",
		"Query live Prometheus for payment failures now.",
	)
	var prometheusResult struct {
		Session domain.InvestigationSession `json:"session"`
		Run     investigation.RunResult     `json:"run"`
	}
	if err := json.Unmarshal([]byte(prometheusOutput), &prometheusResult); err != nil {
		t.Fatalf("decode live Prometheus investigation: %v\n%s", err, prometheusOutput)
	}
	if prometheusRequests != 1 ||
		prometheusResult.Run.Text != testutil.TestLiveMetricsAnswer ||
		prometheusResult.Run.Turns != 2 ||
		prometheusResult.Run.ToolCalls != 1 {
		t.Fatalf(
			"unexpected live Prometheus investigation: requests=%d result=%+v",
			prometheusRequests,
			prometheusResult,
		)
	}
	prometheusDetailJSON := runCLICommand(
		t,
		"inv", "show", prometheusResult.Session.ID,
		"--json",
	)
	if err := json.Unmarshal([]byte(prometheusDetailJSON), &detail); err != nil {
		t.Fatalf(
			"decode live Prometheus detail: %v\n%s",
			err,
			prometheusDetailJSON,
		)
	}
	if len(detail.ToolExecutions) != 1 ||
		detail.ToolExecutions[0].ToolName != "query_prometheus" ||
		detail.ToolExecutions[0].Status != domain.ToolExecutionSucceeded ||
		!strings.Contains(
			string(detail.ToolExecutions[0].Result),
			"payment_request_failures_total",
		) {
		t.Fatalf("unexpected Prometheus tool audit: %+v", detail.ToolExecutions)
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
		t.Fatalf("live agent query unexpectedly persisted observations: %+v", observations)
	}
	counts := fakeOpenAI.Counts()
	if counts.Responses != 4 || counts.Embeddings != 0 {
		t.Fatalf("unexpected OpenAI calls: %+v", counts)
	}
}

func TestCLIIntegrationLokiTelemetryWorkflow(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		username, password, basic := request.BasicAuth()
		if request.Method != http.MethodGet ||
			request.URL.Path != "/loki/api/v1/query_range" ||
			!basic ||
			username != "integration-user" ||
			password != "integration-password" ||
			request.Header.Get("X-Scope-OrgID") != "integration-tenant" {
			t.Errorf(
				"unexpected Loki request: %s %s basic=%v user=%q password=%q tenant=%q",
				request.Method,
				request.URL.Path,
				basic,
				username,
				password,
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
        "severity": "error"
      },
      "values": [
        ["1785056400000000000", "payment connection refused", {"cluster": "eu"}],
        ["1785056430000000000", "payment connection refused", {"cluster": "eu"}],
        ["1785056460000000000", "payment timeout", {"cluster": "eu"}]
      ]
    }]
  }
}`)
	}))
	defer server.Close()
	t.Setenv("LOKI_BEARER_TOKEN", "")
	t.Setenv("LOKI_TENANT_ID", "integration-tenant")
	t.Setenv("LOKI_USERNAME", "integration-user")
	t.Setenv("LOKI_PASSWORD", "integration-password")

	project := t.TempDir()
	runCLICommand(t, "init", project)
	writeCatalogManifest(t, project, `{
  "version": 1,
  "services": [{
    "namespace": "shop",
    "name": "payment",
    "signals": [{
      "kind": "log",
      "name": "payment_connection_refused"
    }],
    "queries": [{
      "name": "payment connection errors",
      "language": "logql",
      "provider": "loki",
      "purpose": "incident",
      "query": "{service_name=\"payment\"} |= \"connection refused\""
    }]
  }]
}`)
	configureLoki(t, project, server.URL)
	chdirForTest(t, project)
	runCLICommand(t, "catalog", "build")
	runCLICommand(
		t,
		"incident", "create", "Payment log failures",
		"--id", "incident-loki",
		"--start", "2026-07-26T09:00:00Z",
	)

	captureJSON := runCLICommand(
		t,
		"telemetry", "query-loki",
		"--query", "payment connection errors",
		"--service", "shop/payment",
		"--start", "2026-07-26T09:00:00Z",
		"--end", "2026-07-26T09:01:00Z",
		"--limit", "100",
		"--incident", "incident-loki",
		"--id", "loki-capture",
		"--json",
	)
	var captured domain.ObservationWindow
	if err := json.Unmarshal([]byte(captureJSON), &captured); err != nil {
		t.Fatalf("decode Loki capture: %v\n%s", err, captureJSON)
	}
	if requests != 1 ||
		captured.ID != "loki-capture" ||
		captured.Provider != "loki" ||
		captured.IncidentID != "incident-loki" ||
		captured.SourceQuery != `{service_name="payment"} |= "connection refused"` ||
		captured.SourceURL != server.URL+"/loki/api/v1/query_range" ||
		len(captured.RepresentativeLogs) != 2 ||
		captured.RepresentativeLogs[0].Name != "payment_connection_refused" ||
		captured.RepresentativeLogs[0].Severity != "ERROR" ||
		captured.RepresentativeLogs[0].Count != 2 ||
		len(captured.UnmatchedSignals) != 0 {
		t.Fatalf("unexpected Loki observation: %+v", captured)
	}

	showJSON := runCLICommand(t, "telemetry", "show", "loki-capture", "--json")
	var stored domain.ObservationWindow
	if err := json.Unmarshal([]byte(showJSON), &stored); err != nil {
		t.Fatalf("decode stored Loki observation: %v\n%s", err, showJSON)
	}
	if stored.SourceQuery != captured.SourceQuery ||
		stored.SourceURL != captured.SourceURL ||
		len(stored.RepresentativeLogs) != 2 {
		t.Fatalf("stored Loki observation differs: captured=%+v stored=%+v", captured, stored)
	}

	searchJSON := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "observation",
		"--incident", "incident-loki",
		"--json",
		"connection refused",
	)
	var results []domain.SearchResult
	if err := json.Unmarshal([]byte(searchJSON), &results); err != nil {
		t.Fatalf("decode Loki observation search: %v\n%s", err, searchJSON)
	}
	if len(results) != 1 ||
		results[0].EvidenceKind != domain.EvidenceKindObservation ||
		results[0].SourceURL != server.URL+"/loki/api/v1/query_range" {
		t.Fatalf("unexpected Loki observation search: %+v", results)
	}
}

func TestCLIIntegrationTelemetryReplayWorkflow(t *testing.T) {
	fakeOpenAI := testutil.NewOpenAIServer()
	defer fakeOpenAI.Close()
	t.Setenv("OPENAI_API_KEY", testutil.TestAPIKey)
	project := t.TempDir()
	runCLICommand(t, "init", project)
	configureTestOpenAI(t, project, fakeOpenAI.URL())
	writeCatalogManifest(t, project, `{
  "version": 1,
  "services": [{
    "namespace": "shop",
    "name": "payment",
    "signals": [
      {"kind": "log", "name": "payment_connection_refused"},
      {"kind": "metric", "name": "payment_request_failures_total"},
      {"kind": "span", "name": "payment.process"}
    ]
  }]
}`)
	writeTelemetryJSONL(t, project, strings.Join([]string{
		`{"timestamp":"2026-07-26T09:00:01Z","serviceKey":"shop/payment","kind":"log","name":"payment_connection_refused","severity":"ERROR","body":"payment connection refused"}`,
		`{"timestamp":"2026-07-26T09:00:02Z","serviceKey":"shop/payment","kind":"log","name":"payment_connection_refused","severity":"ERROR","body":"payment connection refused"}`,
		`{"timestamp":"2026-07-26T09:00:03Z","serviceKey":"shop/payment","kind":"metric","name":"payment_request_failures_total","value":2,"unit":"requests"}`,
		`{"timestamp":"2026-07-26T09:00:04Z","serviceKey":"shop/payment","kind":"metric","name":"payment_request_failures_total","value":8,"unit":"requests"}`,
		`{"timestamp":"2026-07-26T09:00:05Z","serviceKey":"shop/payment","kind":"span","name":"payment.process","traceId":"trace-1"}`,
		`{"timestamp":"2026-07-26T09:00:06Z","serviceKey":"shop/payment","kind":"log","name":"legacy_payment_failure","body":"legacy failure"}`,
	}, "\n")+"\n")
	chdirForTest(t, project)
	runCLICommand(t, "catalog", "build")
	runCLICommand(
		t,
		"incident", "create", "Payment replay failure",
		"--id", "incident-1",
		"--summary", "Checkout cannot reach payment.",
		"--start", "2026-07-26T09:00:00Z",
	)

	replayOutput := runCLICommand(
		t,
		"telemetry", "replay", "incident.jsonl",
		"--service", "shop/payment",
		"--start", "2026-07-26T09:00:00Z",
		"--end", "2026-07-26T09:01:00Z",
		"--incident", "incident-1",
		"--id", "capture-1",
		"--json",
	)
	var captured domain.ObservationWindow
	if err := json.Unmarshal([]byte(replayOutput), &captured); err != nil {
		t.Fatalf("decode replay output: %v\n%s", err, replayOutput)
	}
	if captured.ID != "capture-1" ||
		captured.IncidentID != "incident-1" ||
		captured.Provider != "jsonl" ||
		len(captured.RepresentativeLogs) != 2 ||
		captured.RepresentativeLogs[0].Count != 2 ||
		len(captured.MetricSummaries) != 1 ||
		captured.MetricSummaries[0].Average != 5 ||
		len(captured.TraceReferences) != 1 ||
		len(captured.UnmatchedSignals) != 1 ||
		captured.UnmatchedSignals[0] != "log:legacy_payment_failure" {
		t.Fatalf("unexpected captured observation: %+v", captured)
	}

	showOutput := runCLICommand(t, "telemetry", "show", "capture-1", "--json")
	var stored domain.ObservationWindow
	if err := json.Unmarshal([]byte(showOutput), &stored); err != nil {
		t.Fatalf("decode stored observation: %v\n%s", err, showOutput)
	}
	if stored.ID != captured.ID ||
		stored.SourceQuery != captured.SourceQuery ||
		len(stored.RepresentativeLogs) != len(captured.RepresentativeLogs) ||
		len(stored.MetricSummaries) != len(captured.MetricSummaries) ||
		len(stored.TraceReferences) != len(captured.TraceReferences) {
		t.Fatalf("stored observation differs from replay output: captured=%+v stored=%+v", captured, stored)
	}
	searchOutput := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "observation",
		"--service", "shop/payment",
		"--incident", "incident-1",
		"--json",
		"legacy failure",
	)
	var results []domain.SearchResult
	if err := json.Unmarshal([]byte(searchOutput), &results); err != nil {
		t.Fatalf("decode observation search: %v\n%s", err, searchOutput)
	}
	if len(results) != 1 ||
		results[0].EvidenceKind != domain.EvidenceKindObservation ||
		results[0].IncidentID != "incident-1" ||
		results[0].Path != "observation:capture-1" {
		t.Fatalf("unexpected observation search: %+v", results)
	}
	runCLICommand(
		t,
		"telemetry", "replay", "incident.jsonl",
		"--service", "shop/payment",
		"--start", "2026-07-26T09:00:00Z",
		"--end", "2026-07-26T09:01:00Z",
		"--incident", "incident-1",
		"--id", "capture-2",
	)
	detailOutput := runCLICommand(t, "incident", "show", "incident-1", "--json")
	var detail incidentDetail
	if err := json.Unmarshal([]byte(detailOutput), &detail); err != nil {
		t.Fatalf("decode incident detail: %v\n%s", err, detailOutput)
	}
	if detail.Incident.Status != domain.IncidentStatusInvestigating ||
		len(detail.Observations) != 2 ||
		detail.Observations[0].ID != "capture-1" ||
		detail.Observations[1].ID != "capture-2" ||
		len(detail.Answers) != 0 {
		t.Fatalf("unexpected incident detail: %+v", detail)
	}
	answerOutput := runCLICommand(
		t,
		"ask",
		"--mode", "lexical",
		"--incident", "incident-1",
		"What payment failure evidence was captured?",
	)
	if !strings.Contains(answerOutput, testutil.TestAnswer) ||
		!strings.Contains(answerOutput, "[1] incident:incident-1") ||
		!strings.Contains(answerOutput, "[2] observation:capture-1") ||
		!strings.Contains(answerOutput, "[3] observation:capture-2") {
		t.Fatalf("unexpected incident answer:\n%s", answerOutput)
	}
	modelInput := fakeOpenAI.LastResponseInput()
	for _, expected := range []string{
		"Incident: incident-1",
		"Observation: capture-1",
		"Observation: capture-2",
		"payment_request_failures_total",
		"Signal: payment_request_failures_total",
	} {
		if !strings.Contains(modelInput, expected) {
			t.Fatalf("incident model input missing %q:\n%s", expected, modelInput)
		}
	}
	detailOutput = runCLICommand(t, "incident", "show", "incident-1", "--json")
	if err := json.Unmarshal([]byte(detailOutput), &detail); err != nil {
		t.Fatalf("decode incident detail after answer: %v\n%s", err, detailOutput)
	}
	if len(detail.Answers) != 1 ||
		len(detail.Answers[0].ObservationIDs) != 2 ||
		detail.Answers[0].ObservationIDs[0] != "capture-1" ||
		detail.Answers[0].ObservationIDs[1] != "capture-2" ||
		len(detail.Answers[0].Evidence) < 3 {
		t.Fatalf("unexpected incident answer provenance: %+v", detail.Answers)
	}
	closeOutput := runCLICommand(
		t,
		"incident", "close", "incident-1",
		"--summary", "Payment connectivity recovered.",
		"--end", "2026-07-26T09:30:00Z",
		"--json",
	)
	var closed domain.Incident
	if err := json.Unmarshal([]byte(closeOutput), &closed); err != nil {
		t.Fatalf("decode closed incident: %v\n%s", err, closeOutput)
	}
	if closed.Status != domain.IncidentStatusClosed ||
		closed.Summary != "Payment connectivity recovered." {
		t.Fatalf("unexpected closed incident: %+v", closed)
	}
	listOutput := runCLICommand(t, "incident", "list", "--status", "closed", "--json")
	var incidents []domain.Incident
	if err := json.Unmarshal([]byte(listOutput), &incidents); err != nil {
		t.Fatalf("decode incident list: %v\n%s", err, listOutput)
	}
	if len(incidents) != 1 || incidents[0].ID != "incident-1" {
		t.Fatalf("unexpected incident list: %+v", incidents)
	}
	_, replayErr := executeCLICommand(
		"telemetry", "replay", "incident.jsonl",
		"--service", "shop/payment",
		"--start", "2026-07-26T09:00:00Z",
		"--end", "2026-07-26T09:01:00Z",
		"--incident", "incident-1",
		"--id", "capture-after-close",
	)
	if replayErr == nil || !strings.Contains(replayErr.Error(), "telemetry can only be attached to active incidents") {
		t.Fatalf("expected closed incident capture rejection, got %v", replayErr)
	}
	incidentSearchOutput := runCLICommand(
		t,
		"search",
		"--mode", "lexical",
		"--evidence-kind", "incident",
		"--incident", "incident-1",
		"--json",
		"connectivity recovered",
	)
	if err := json.Unmarshal([]byte(incidentSearchOutput), &results); err != nil {
		t.Fatalf("decode incident search: %v\n%s", err, incidentSearchOutput)
	}
	if len(results) != 1 || results[0].EvidenceKind != domain.EvidenceKindIncident {
		t.Fatalf("unexpected incident search: %+v", results)
	}

	stats := runCLICommand(t, "stats")
	if !strings.Contains(stats, "Documents: 0\nChunks: 0\nEmbedded chunks: 0") {
		t.Fatalf("raw replay unexpectedly entered the durable document index:\n%s", stats)
	}
}

func newIntegrationProject(t *testing.T) string {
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

func configureTestOpenAI(t *testing.T, project, url string) {
	t.Helper()
	cfg, _, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	openAI := cfg.Providers["openai"]
	openAI.URL = url
	cfg.Providers["openai"] = openAI
	cfg.Models.Embedding = config.ModelSelection{
		Provider: "openai",
		Model:    testutil.TestEmbeddingModel,
	}
	cfg.Models.Answer = config.ModelSelection{
		Provider: "openai",
		Model:    testutil.TestResponseModel,
	}
	cfg.Models.Agent = cfg.Models.Answer
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(config.ConfigPath(project), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func configurePrometheus(t *testing.T, project, url string) {
	t.Helper()
	cfg, _, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Observability.Prometheus.URL = url
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(config.ConfigPath(project), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func configureLoki(t *testing.T, project, url string) {
	t.Helper()
	cfg, _, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Observability.Loki.URL = url
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(config.ConfigPath(project), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func configureTempo(t *testing.T, project, url string) {
	t.Helper()
	cfg, _, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Observability.Tempo.URL = url
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(config.ConfigPath(project), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func configureJaeger(t *testing.T, project, url string) {
	t.Helper()
	cfg, _, err := config.Load(project)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Observability.Jaeger.URL = url
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(config.ConfigPath(project), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeCatalogManifest(t *testing.T, project, content string) {
	t.Helper()
	if err := os.WriteFile(
		filepath.Join(project, "opslens.catalog.json"),
		[]byte(content+"\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
}

func writeTelemetryJSONL(t *testing.T, project, content string) {
	t.Helper()
	if err := os.WriteFile(
		filepath.Join(project, "incident.jsonl"),
		[]byte(content),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
}

func writePrometheusRules(t *testing.T, path string, includeRecordingRule bool) {
	t.Helper()
	content := `groups:
  - name: payment
    labels:
      team: checkout
    rules:
      - alert: CheckoutPaymentFailuresHigh
        expr: sum(rate(checkout_payment_failures_total[5m])) > 1
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: Checkout payment failures are elevated
`
	if includeRecordingRule {
		content += `      - record: service:checkout_payment_failure_rate5m
        expr: sum(rate(checkout_payment_failures_total[5m]))
        labels:
          service: checkout
`
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func chdirForTest(t *testing.T, directory string) {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
}

func runCLICommand(t *testing.T, args ...string) string {
	t.Helper()
	stdout, err := executeCLICommand(args...)
	if err != nil {
		t.Fatalf("opslens %s: %v", strings.Join(args, " "), err)
	}
	return stdout
}

func executeCLICommand(args ...string) (string, error) {
	return executeCLICommandWithInput("", args...)
}

func executeCLICommandWithInput(input string, args ...string) (string, error) {
	stdout, stderr, err := executeCLICommandStreams(input, args...)
	if err != nil {
		return stdout, fmt.Errorf(
			"opslens %s: %w\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "),
			err,
			stdout,
			stderr,
		)
	}
	return stdout, nil
}

func executeCLICommandStreams(input string, args ...string) (string, string, error) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newRootCommand("test")
	cmd.SetArgs(args)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetIn(strings.NewReader(input))
	if err := cmd.Execute(); err != nil {
		return stdout.String(), stderr.String(), err
	}
	return stdout.String(), stderr.String(), nil
}

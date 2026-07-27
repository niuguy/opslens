package evaluation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvaluateInvestigationsPassesCheckedInCorpus(t *testing.T) {
	path := filepath.Join("..", "..", "eval", "investigations.json")
	fixture, err := LoadInvestigationFixture(path)
	if err != nil {
		t.Fatal(err)
	}
	report := EvaluateInvestigations(t.Context(), path, fixture)
	if !report.Passed ||
		report.Summary.Scenarios != 3 ||
		report.Summary.Passed != 3 ||
		report.Summary.Checks != 27 ||
		report.Summary.PassedChecks != 27 ||
		report.Summary.Score != 1 {
		t.Fatalf("unexpected evaluation report: %+v", report)
	}
	first, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(EvaluateInvestigations(t.Context(), path, fixture))
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(again) {
		t.Fatalf("evaluation JSON is not deterministic:\n%s\n%s", first, again)
	}
}

func TestEvaluateInvestigationsReportsBoundsAndClaimFailures(t *testing.T) {
	path := filepath.Join("..", "..", "eval", "investigations.json")
	fixture, err := LoadInvestigationFixture(path)
	if err != nil {
		t.Fatal(err)
	}
	fixture.Scenarios = fixture.Scenarios[:1]
	fixture.Scenarios[0].Turns[1].ToolCalls[0].Arguments = json.RawMessage(`{
  "service": "shop/payment",
  "query": "payment connection errors",
  "start": "2026-07-26T09:00:00Z",
  "end": "2026-07-26T09:10:00Z"
}`)
	fixture.Scenarios[0].Expectations.ForbiddenAnswerTerms = []string{
		"DNS remains unproven",
	}
	report := EvaluateInvestigations(t.Context(), "modified", fixture)
	if report.Passed || len(report.Scenarios) != 1 || report.Scenarios[0].Passed {
		t.Fatalf("expected failed evaluation: %+v", report)
	}
	assertFailedCheck(t, report.Scenarios[0], "telemetry_bounds", "exceeds 300s")
	assertFailedCheck(t, report.Scenarios[0], "unsupported_claims", "DNS remains unproven")
}

func TestLoadInvestigationFixtureRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.json")
	content := `{
  "version": 1,
  "unexpected": true,
  "scenarios": []
}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadInvestigationFixture(path)
	if err == nil || !strings.Contains(err.Error(), `unknown field "unexpected"`) {
		t.Fatalf("expected strict fixture error, got %v", err)
	}
}

func assertFailedCheck(
	t *testing.T,
	report InvestigationScenarioReport,
	name string,
	details string,
) {
	t.Helper()
	for _, check := range report.Checks {
		if check.Name == name {
			if check.Passed || !strings.Contains(check.Details, details) {
				t.Fatalf("unexpected %s check: %+v", name, check)
			}
			return
		}
	}
	t.Fatalf("check %q was not reported", name)
}

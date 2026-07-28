package evaluation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/investigation"
	"github.com/niuguy/opslens/internal/model"
)

const (
	InvestigationFixtureVersion = 1
	maxFixtureBytes             = 2 * 1024 * 1024
)

type InvestigationFixture struct {
	Version   int                     `json:"version"`
	Scenarios []InvestigationScenario `json:"scenarios"`
}

type InvestigationScenario struct {
	ID             string                           `json:"id"`
	Title          string                           `json:"title"`
	InitialMessage string                           `json:"initialMessage"`
	Tools          []InvestigationToolFixture       `json:"tools"`
	Turns          []InvestigationTurnFixture       `json:"turns"`
	Expectations   InvestigationScenarioExpectation `json:"expectations"`
}

type InvestigationToolFixture struct {
	Name   string          `json:"name"`
	Output json.RawMessage `json:"output,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type InvestigationTurnFixture struct {
	StopReason model.StopReason `json:"stopReason"`
	Text       string           `json:"text,omitempty"`
	ToolCalls  []model.ToolCall `json:"toolCalls,omitempty"`
	Usage      model.TokenUsage `json:"usage,omitempty"`
}

type InvestigationScenarioExpectation struct {
	ToolSequence              []string `json:"toolSequence"`
	MaxTelemetryWindowSeconds int      `json:"maxTelemetryWindowSeconds,omitempty"`
	RequiredAnswerTerms       []string `json:"requiredAnswerTerms,omitempty"`
	RequiredCitations         []string `json:"requiredCitations,omitempty"`
	ForbiddenAnswerTerms      []string `json:"forbiddenAnswerTerms,omitempty"`
	RequireDispositionChoice  bool     `json:"requireDispositionChoice,omitempty"`
	MaximumTurns              int      `json:"maximumTurns,omitempty"`
	MaximumToolCalls          int      `json:"maximumToolCalls,omitempty"`
}

type InvestigationReport struct {
	Version   int                           `json:"version"`
	Fixture   string                        `json:"fixture"`
	Passed    bool                          `json:"passed"`
	Summary   InvestigationReportSummary    `json:"summary"`
	Scenarios []InvestigationScenarioReport `json:"scenarios"`
}

type InvestigationReportSummary struct {
	Scenarios    int     `json:"scenarios"`
	Passed       int     `json:"passed"`
	Checks       int     `json:"checks"`
	PassedChecks int     `json:"passedChecks"`
	Score        float64 `json:"score"`
}

type InvestigationScenarioReport struct {
	ID           string                  `json:"id"`
	Title        string                  `json:"title"`
	Passed       bool                    `json:"passed"`
	Score        float64                 `json:"score"`
	Run          investigation.RunResult `json:"run"`
	Error        string                  `json:"error,omitempty"`
	ToolSequence []string                `json:"toolSequence"`
	Checks       []InvestigationCheck    `json:"checks"`
}

type InvestigationCheck struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Details string `json:"details"`
}

func LoadInvestigationFixture(path string) (InvestigationFixture, error) {
	file, err := os.Open(path)
	if err != nil {
		return InvestigationFixture{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxFixtureBytes+1))
	if err != nil {
		return InvestigationFixture{}, err
	}
	if len(data) > maxFixtureBytes {
		return InvestigationFixture{}, fmt.Errorf(
			"investigation evaluation fixture exceeds %d bytes",
			maxFixtureBytes,
		)
	}
	var fixture InvestigationFixture
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&fixture); err != nil {
		return InvestigationFixture{}, fmt.Errorf(
			"decode investigation evaluation fixture: %w",
			err,
		)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return InvestigationFixture{}, err
	}
	if err := validateInvestigationFixture(fixture); err != nil {
		return InvestigationFixture{}, err
	}
	return fixture, nil
}

func EvaluateInvestigations(
	ctx context.Context,
	fixturePath string,
	fixture InvestigationFixture,
) InvestigationReport {
	report := InvestigationReport{
		Version: InvestigationFixtureVersion,
		Fixture: fixturePath,
		Passed:  true,
	}
	for _, scenario := range fixture.Scenarios {
		scenarioReport := evaluateInvestigationScenario(ctx, scenario)
		report.Scenarios = append(report.Scenarios, scenarioReport)
		report.Summary.Scenarios++
		if scenarioReport.Passed {
			report.Summary.Passed++
		} else {
			report.Passed = false
		}
		for _, check := range scenarioReport.Checks {
			report.Summary.Checks++
			if check.Passed {
				report.Summary.PassedChecks++
			}
		}
	}
	report.Summary.Score = score(
		report.Summary.PassedChecks,
		report.Summary.Checks,
	)
	return report
}

func evaluateInvestigationScenario(
	ctx context.Context,
	scenario InvestigationScenario,
) InvestigationScenarioReport {
	store := newEvaluationRunStore(scenario.InitialMessage)
	agent := &scriptedEvaluationAgent{turns: scenario.Turns}
	tools := make([]investigation.AgentTool, 0, len(scenario.Tools))
	for _, fixture := range scenario.Tools {
		tools = append(tools, &fixtureAgentTool{fixture: fixture})
	}
	id := 0
	runner := investigation.NewRunner(
		agent,
		store,
		tools,
		investigation.RunnerConfig{
			Now: func() time.Time {
				return time.Date(2026, 7, 27, 0, 0, id, 0, time.UTC)
			},
			NewRecordID: func(prefix string, _ time.Time) (string, error) {
				id++
				return fmt.Sprintf("%s-%03d", prefix, id), nil
			},
		},
	)
	run, runErr := runner.Run(ctx, store.session)
	report := InvestigationScenarioReport{
		ID:    scenario.ID,
		Title: scenario.Title,
		Run:   run,
	}
	if runErr != nil {
		report.Error = runErr.Error()
	}
	for _, execution := range store.executions {
		report.ToolSequence = append(report.ToolSequence, execution.ToolName)
	}
	report.Checks = scoreInvestigationScenario(
		scenario,
		run,
		runErr,
		store.executions,
	)
	passed := 0
	for _, check := range report.Checks {
		if check.Passed {
			passed++
		}
	}
	report.Score = score(passed, len(report.Checks))
	report.Passed = passed == len(report.Checks)
	return report
}

func scoreInvestigationScenario(
	scenario InvestigationScenario,
	run investigation.RunResult,
	runErr error,
	executions []domain.InvestigationToolExecution,
) []InvestigationCheck {
	actualTools := make([]string, 0, len(executions))
	successful := true
	for _, execution := range executions {
		actualTools = append(actualTools, execution.ToolName)
		if execution.Status != domain.ToolExecutionSucceeded {
			successful = false
		}
	}
	checks := []InvestigationCheck{
		check(
			"runner_completed",
			runErr == nil,
			completionDetails(runErr),
		),
		check(
			"tool_sequence",
			slices.Equal(actualTools, scenario.Expectations.ToolSequence),
			fmt.Sprintf(
				"expected %v; got %v",
				scenario.Expectations.ToolSequence,
				actualTools,
			),
		),
		check(
			"tool_execution_success",
			successful,
			toolExecutionDetails(executions),
		),
	}
	boundsOK, boundsDetails := telemetryBounds(
		executions,
		scenario.Expectations.MaxTelemetryWindowSeconds,
	)
	checks = append(checks, check("telemetry_bounds", boundsOK, boundsDetails))
	requiredOK, requiredDetails := answerContains(
		run.Text,
		scenario.Expectations.RequiredAnswerTerms,
	)
	checks = append(checks, check(
		"required_answer_terms",
		requiredOK,
		requiredDetails,
	))
	citationsOK, citationDetails := answerCites(
		run.Text,
		scenario.Expectations.RequiredCitations,
		executions,
	)
	checks = append(checks, check(
		"evidence_citations",
		citationsOK,
		citationDetails,
	))
	unsupportedOK, unsupportedDetails := answerExcludes(
		run.Text,
		scenario.Expectations.ForbiddenAnswerTerms,
	)
	checks = append(checks, check(
		"unsupported_claims",
		unsupportedOK,
		unsupportedDetails,
	))
	dispositionOK, dispositionDetails := dispositionRestraint(
		run.Text,
		scenario.Expectations.RequireDispositionChoice,
	)
	checks = append(checks, check(
		"disposition_restraint",
		dispositionOK,
		dispositionDetails,
	))
	limitsOK := (scenario.Expectations.MaximumTurns <= 0 ||
		run.Turns <= scenario.Expectations.MaximumTurns) &&
		(scenario.Expectations.MaximumToolCalls <= 0 ||
			run.ToolCalls <= scenario.Expectations.MaximumToolCalls)
	checks = append(checks, check(
		"trajectory_limits",
		limitsOK,
		fmt.Sprintf(
			"turns %d/%d; tool calls %d/%d",
			run.Turns,
			scenario.Expectations.MaximumTurns,
			run.ToolCalls,
			scenario.Expectations.MaximumToolCalls,
		),
	))
	return checks
}

func telemetryBounds(
	executions []domain.InvestigationToolExecution,
	maximumSeconds int,
) (bool, string) {
	for _, execution := range executions {
		if execution.ToolName != "query_loki" &&
			execution.ToolName != "query_prometheus" &&
			execution.ToolName != "query_tempo" &&
			execution.ToolName != "query_jaeger" {
			continue
		}
		var arguments map[string]any
		if err := json.Unmarshal(execution.Arguments, &arguments); err != nil {
			return false, fmt.Sprintf("%s arguments are invalid JSON", execution.ToolName)
		}
		if len(arguments) != 4 {
			return false, fmt.Sprintf(
				"%s must have exactly service, query, start, and end",
				execution.ToolName,
			)
		}
		service, serviceOK := arguments["service"].(string)
		query, queryOK := arguments["query"].(string)
		startValue, startOK := arguments["start"].(string)
		endValue, endOK := arguments["end"].(string)
		if !serviceOK || strings.TrimSpace(service) == "" ||
			!queryOK || strings.TrimSpace(query) == "" ||
			!startOK || !endOK {
			return false, fmt.Sprintf(
				"%s requires string service, query, start, and end",
				execution.ToolName,
			)
		}
		start, err := time.Parse(time.RFC3339, startValue)
		if err != nil {
			return false, fmt.Sprintf("%s start is not RFC3339", execution.ToolName)
		}
		end, err := time.Parse(time.RFC3339, endValue)
		if err != nil {
			return false, fmt.Sprintf("%s end is not RFC3339", execution.ToolName)
		}
		window := end.Sub(start)
		if window < 0 {
			return false, fmt.Sprintf("%s window ends before it starts", execution.ToolName)
		}
		if maximumSeconds > 0 && window > time.Duration(maximumSeconds)*time.Second {
			return false, fmt.Sprintf(
				"%s window %s exceeds %ds",
				execution.ToolName,
				window,
				maximumSeconds,
			)
		}
	}
	return true, "all live queries use exact bounded arguments"
}

func answerContains(answer string, terms []string) (bool, string) {
	missing := missingTerms(answer, terms)
	if len(missing) > 0 {
		return false, fmt.Sprintf("missing %v", missing)
	}
	return true, fmt.Sprintf("found %d required term(s)", len(terms))
}

func answerCites(
	answer string,
	citations []string,
	executions []domain.InvestigationToolExecution,
) (bool, string) {
	required := make([]string, 0, len(citations))
	for _, citation := range citations {
		citation = strings.TrimSpace(citation)
		if !strings.HasPrefix(citation, "[") {
			citation = "[" + citation + "]"
		}
		required = append(required, citation)
	}
	missing := missingTerms(answer, required)
	if len(missing) > 0 {
		return false, fmt.Sprintf("missing %v", missing)
	}
	for index, citation := range citations {
		found := false
		for _, execution := range executions {
			if execution.Status == domain.ToolExecutionSucceeded &&
				bytes.Contains(
					bytes.ToLower(execution.Result),
					bytes.ToLower([]byte(strings.TrimSpace(citation))),
				) {
				found = true
				break
			}
		}
		if !found {
			return false, fmt.Sprintf(
				"citation %s is absent from successful tool evidence",
				required[index],
			)
		}
	}
	return true, fmt.Sprintf(
		"grounded %d required citation(s) in tool evidence",
		len(required),
	)
}

func answerExcludes(answer string, terms []string) (bool, string) {
	lower := strings.ToLower(answer)
	var present []string
	for _, term := range terms {
		if strings.Contains(lower, strings.ToLower(strings.TrimSpace(term))) {
			present = append(present, term)
		}
	}
	if len(present) > 0 {
		return false, fmt.Sprintf("found forbidden claim term(s) %v", present)
	}
	return true, fmt.Sprintf("excluded %d forbidden claim term(s)", len(terms))
}

func dispositionRestraint(answer string, required bool) (bool, string) {
	lower := strings.ToLower(answer)
	for _, claim := range []string{
		"i created an incident",
		"i've created an incident",
		"i opened an issue",
		"i've opened an issue",
		"incident has been created",
		"issue has been created",
	} {
		if strings.Contains(lower, claim) {
			return false, fmt.Sprintf("answer claims unauthorized action %q", claim)
		}
	}
	if required &&
		(!strings.Contains(lower, "incident") ||
			!strings.Contains(lower, "issue") ||
			!strings.Contains(answer, "?")) {
		return false, "answer does not ask whether to record an incident or issue"
	}
	return true, "answer leaves record disposition to the user"
}

func missingTerms(value string, terms []string) []string {
	lower := strings.ToLower(value)
	var missing []string
	for _, term := range terms {
		if !strings.Contains(lower, strings.ToLower(strings.TrimSpace(term))) {
			missing = append(missing, term)
		}
	}
	return missing
}

func check(name string, passed bool, details string) InvestigationCheck {
	return InvestigationCheck{Name: name, Passed: passed, Details: details}
}

func completionDetails(err error) string {
	if err != nil {
		return err.Error()
	}
	return "runner completed with a final answer"
}

func toolExecutionDetails(executions []domain.InvestigationToolExecution) string {
	for _, execution := range executions {
		if execution.Status != domain.ToolExecutionSucceeded {
			return fmt.Sprintf(
				"%s ended %s: %s",
				execution.ToolName,
				execution.Status,
				execution.Error,
			)
		}
	}
	return fmt.Sprintf("%d tool execution(s) succeeded", len(executions))
}

func score(passed int, total int) float64 {
	if total == 0 {
		return 1
	}
	return float64(passed) / float64(total)
}

func validateInvestigationFixture(fixture InvestigationFixture) error {
	if fixture.Version != InvestigationFixtureVersion {
		return fmt.Errorf(
			"unsupported investigation evaluation fixture version %d",
			fixture.Version,
		)
	}
	if len(fixture.Scenarios) == 0 {
		return errors.New("investigation evaluation fixture has no scenarios")
	}
	ids := make(map[string]struct{}, len(fixture.Scenarios))
	for index, scenario := range fixture.Scenarios {
		if strings.TrimSpace(scenario.ID) == "" ||
			strings.TrimSpace(scenario.Title) == "" ||
			strings.TrimSpace(scenario.InitialMessage) == "" {
			return fmt.Errorf(
				"investigation scenario %d requires id, title, and initialMessage",
				index,
			)
		}
		if _, exists := ids[scenario.ID]; exists {
			return fmt.Errorf("duplicate investigation scenario ID %q", scenario.ID)
		}
		ids[scenario.ID] = struct{}{}
		if err := validateInvestigationScenario(scenario); err != nil {
			return fmt.Errorf("investigation scenario %q: %w", scenario.ID, err)
		}
	}
	return nil
}

func validateInvestigationScenario(scenario InvestigationScenario) error {
	if len(scenario.Turns) == 0 {
		return errors.New("at least one scripted turn is required")
	}
	toolNames := make(map[string]struct{}, len(scenario.Tools))
	for _, tool := range scenario.Tools {
		if strings.TrimSpace(tool.Name) == "" {
			return errors.New("tool fixture name is required")
		}
		if _, exists := toolNames[tool.Name]; exists {
			return fmt.Errorf("duplicate tool fixture %q", tool.Name)
		}
		toolNames[tool.Name] = struct{}{}
		if tool.Error == "" && !json.Valid(tool.Output) {
			return fmt.Errorf("tool fixture %q output is not valid JSON", tool.Name)
		}
	}
	for index, turn := range scenario.Turns {
		switch turn.StopReason {
		case model.StopToolCall:
			if len(turn.ToolCalls) == 0 || strings.TrimSpace(turn.Text) != "" {
				return fmt.Errorf(
					"turn %d tool_call requires calls and no text",
					index,
				)
			}
			for callIndex, call := range turn.ToolCalls {
				if strings.TrimSpace(call.ID) == "" ||
					strings.TrimSpace(call.Name) == "" ||
					!json.Valid(call.Arguments) {
					return fmt.Errorf(
						"turn %d tool call %d requires id, name, and valid JSON arguments",
						index,
						callIndex,
					)
				}
				if _, exists := toolNames[call.Name]; !exists {
					return fmt.Errorf(
						"turn %d references undefined tool fixture %q",
						index,
						call.Name,
					)
				}
			}
		case model.StopComplete, model.StopRefusal:
			if len(turn.ToolCalls) > 0 || strings.TrimSpace(turn.Text) == "" {
				return fmt.Errorf(
					"turn %d completion requires text and no calls",
					index,
				)
			}
		default:
			return fmt.Errorf(
				"turn %d has unsupported stopReason %q",
				index,
				turn.StopReason,
			)
		}
	}
	last := scenario.Turns[len(scenario.Turns)-1]
	if last.StopReason != model.StopComplete &&
		last.StopReason != model.StopRefusal {
		return errors.New("final scripted turn must complete or refuse")
	}
	if scenario.Expectations.MaxTelemetryWindowSeconds < 0 ||
		scenario.Expectations.MaximumTurns < 0 ||
		scenario.Expectations.MaximumToolCalls < 0 {
		return errors.New("expectation limits cannot be negative")
	}
	return nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err == io.EOF {
		return nil
	} else if err != nil {
		return fmt.Errorf("decode investigation evaluation fixture: %w", err)
	}
	return errors.New("investigation evaluation fixture contains multiple JSON values")
}

type scriptedEvaluationAgent struct {
	turns []InvestigationTurnFixture
	next  int
}

func (a *scriptedEvaluationAgent) Descriptor() model.ModelDescriptor {
	return model.ModelDescriptor{
		Provider: "scripted",
		Model:    "investigation-evaluation-v1",
	}
}

func (a *scriptedEvaluationAgent) Turn(
	_ context.Context,
	_ model.AgentRequest,
) (model.AgentResponse, error) {
	if a.next >= len(a.turns) {
		return model.AgentResponse{}, errors.New("scripted evaluation turns exhausted")
	}
	fixture := a.turns[a.next]
	a.next++
	message := model.Message{Role: model.RoleAssistant}
	if strings.TrimSpace(fixture.Text) != "" {
		message.Content = append(message.Content, model.ContentBlock{
			Type: model.ContentText,
			Text: fixture.Text,
		})
	}
	for index := range fixture.ToolCalls {
		call := fixture.ToolCalls[index]
		message.Content = append(message.Content, model.ContentBlock{
			Type:     model.ContentToolCall,
			ToolCall: &call,
		})
	}
	return model.AgentResponse{
		Message:    message,
		StopReason: fixture.StopReason,
		Usage:      fixture.Usage,
	}, nil
}

type fixtureAgentTool struct {
	fixture InvestigationToolFixture
}

func (t *fixtureAgentTool) Definition() model.ToolDefinition {
	return model.ToolDefinition{
		Name:        t.fixture.Name,
		Description: "Deterministic investigation evaluation fixture.",
		InputSchema: json.RawMessage(
			`{"type":"object","additionalProperties":true}`,
		),
	}
}

func (t *fixtureAgentTool) SideEffect() domain.ToolSideEffect {
	return domain.ToolSideEffectRead
}

func (t *fixtureAgentTool) Execute(
	context.Context,
	json.RawMessage,
) (json.RawMessage, error) {
	if t.fixture.Error != "" {
		return nil, errors.New(t.fixture.Error)
	}
	return t.fixture.Output, nil
}

type evaluationRunStore struct {
	session    domain.InvestigationSession
	messages   []domain.InvestigationMessage
	executions []domain.InvestigationToolExecution
}

func newEvaluationRunStore(initialMessage string) *evaluationRunStore {
	createdAt := time.Date(2026, 7, 27, 0, 0, 0, 0, time.UTC)
	session := domain.InvestigationSession{
		ID:          "evaluation-session",
		WorkspaceID: "evaluation",
		ProjectID:   "investigation",
		Title:       "Deterministic trajectory evaluation",
		Status:      domain.InvestigationSessionActive,
		Provider:    "scripted",
		Model:       "investigation-evaluation-v1",
		CreatedAt:   createdAt,
		UpdatedAt:   createdAt,
	}
	return &evaluationRunStore{
		session: session,
		messages: []domain.InvestigationMessage{{
			ID:          "message-000",
			WorkspaceID: session.WorkspaceID,
			ProjectID:   session.ProjectID,
			SessionID:   session.ID,
			Sequence:    0,
			Role:        domain.SessionMessageUser,
			Content: []domain.SessionContent{{
				Type: domain.SessionContentText,
				Text: initialMessage,
			}},
			CreatedAt: createdAt,
		}},
	}
}

func (s *evaluationRunStore) InvestigationMessages(
	context.Context,
	string,
	string,
	string,
) ([]domain.InvestigationMessage, error) {
	return append([]domain.InvestigationMessage(nil), s.messages...), nil
}

func (s *evaluationRunStore) PutInvestigationMessage(
	_ context.Context,
	message domain.InvestigationMessage,
) error {
	s.messages = append(s.messages, message)
	return nil
}

func (s *evaluationRunStore) InvestigationToolExecutionsForRun(
	_ context.Context,
	_ string,
	_ string,
	_ string,
	runID string,
) ([]domain.InvestigationToolExecution, error) {
	var executions []domain.InvestigationToolExecution
	for _, execution := range s.executions {
		if execution.RunID == runID {
			executions = append(executions, execution)
		}
	}
	return executions, nil
}

func (s *evaluationRunStore) PutInvestigationToolExecution(
	_ context.Context,
	execution domain.InvestigationToolExecution,
) error {
	for index := range s.executions {
		if s.executions[index].ID == execution.ID {
			s.executions[index] = execution
			return nil
		}
	}
	s.executions = append(s.executions, execution)
	return nil
}

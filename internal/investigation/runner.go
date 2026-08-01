package investigation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/model"
)

const AgentInstructions = `You are OpsLens, an operational investigation agent.
Use the available read-only tools to gather evidence before drawing conclusions.
Prefer exact error strings, service names, identifiers, and configuration keys in searches.
When an OpsLens InvestigationPlaybook is returned, use its triggers, prerequisites,
evidence requests, and investigation steps as a diagnostic plan. A playbook describes
what to check; it does not prove that an expected cause is present. Corroborate every
playbook-guided finding with current or historical evidence.
Use catalog search before live telemetry so every PromQL, LogQL, TraceQL, or Jaeger
call references a checked-in query definition. Query only the smallest relevant
explicit time window.
Ground every material claim in returned evidence and cite its evidence ID in brackets.
Distinguish observed facts from hypotheses and state when evidence is insufficient.
Do not claim to execute remediation or create an incident or issue.
Never execute a playbook mitigation. Explain its stated risk, validation, and rollback
requirements, and leave the explicitly marked approval decision to the user.
At the end, summarize findings and immediate verification steps. Do not claim to record
an outcome or ask an outcome-selection question; the client presents explicit numbered
choices after your answer.`

const maxToolResultBytes = 64 * 1024
const defaultMaxHistoryBytes = 512 * 1024

type AgentRunStore interface {
	InvestigationMessages(context.Context, string, string, string) ([]domain.InvestigationMessage, error)
	InvestigationToolExecutionsForRun(context.Context, string, string, string, string) ([]domain.InvestigationToolExecution, error)
	PutInvestigationMessage(context.Context, domain.InvestigationMessage) error
	PutInvestigationToolExecution(context.Context, domain.InvestigationToolExecution) error
}

type AgentEventType string

const (
	AgentEventTurnStarted     AgentEventType = "turn_started"
	AgentEventFinalSynthesis  AgentEventType = "final_synthesis_started"
	AgentEventToolStarted     AgentEventType = "tool_started"
	AgentEventToolFinished    AgentEventType = "tool_finished"
	AgentEventAnswerCompleted AgentEventType = "answer_completed"
)

type AgentEvent struct {
	Type       AgentEventType             `json:"type"`
	RunID      string                     `json:"runId,omitempty"`
	Turn       int                        `json:"turn,omitempty"`
	MaxTurns   int                        `json:"maxTurns,omitempty"`
	ToolCallID string                     `json:"toolCallId,omitempty"`
	ToolName   string                     `json:"toolName,omitempty"`
	Status     domain.ToolExecutionStatus `json:"status,omitempty"`
}

type AgentEventSink func(AgentEvent)

type RunnerConfig struct {
	MaxTurns        int
	MaxToolCalls    int
	MaxTokens       int
	MaxHistoryBytes int
	Incident        *domain.Incident
	Now             func() time.Time
	NewRecordID     RecordIDGenerator
	EventSink       AgentEventSink
}

type Runner struct {
	agent  model.AgentModel
	store  AgentRunStore
	tools  []AgentTool
	config RunnerConfig
}

type RunResult struct {
	RunID      string           `json:"runId"`
	Text       string           `json:"text"`
	StopReason model.StopReason `json:"stopReason"`
	Turns      int              `json:"turns"`
	ToolCalls  int              `json:"toolCalls"`
	Usage      model.TokenUsage `json:"usage"`
}

func NewRunner(
	agent model.AgentModel,
	store AgentRunStore,
	tools []AgentTool,
	config RunnerConfig,
) *Runner {
	if config.MaxTurns <= 0 {
		config.MaxTurns = 6
	}
	if config.MaxToolCalls <= 0 {
		config.MaxToolCalls = 12
	}
	if config.MaxTokens <= 0 {
		config.MaxTokens = 2000
	}
	if config.MaxHistoryBytes <= 0 {
		config.MaxHistoryBytes = defaultMaxHistoryBytes
	}
	return &Runner{agent: agent, store: store, tools: tools, config: config}
}

func (r *Runner) Run(
	ctx context.Context,
	session domain.InvestigationSession,
) (RunResult, error) {
	if r.agent == nil || r.store == nil || r.config.Now == nil || r.config.NewRecordID == nil {
		return RunResult{}, errors.New("agent runner model, store, clock, and ID generator are required")
	}
	if session.Status != domain.InvestigationSessionActive {
		return RunResult{}, fmt.Errorf("investigation session %q is not active", session.ID)
	}
	messages, err := r.store.InvestigationMessages(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		return RunResult{}, err
	}
	if len(messages) == 0 {
		return RunResult{}, errors.New("investigation session has no messages")
	}
	runID := latestUserMessageID(messages)
	if runID == "" {
		return RunResult{}, errors.New("investigation session has no user message")
	}
	executions, err := r.store.InvestigationToolExecutionsForRun(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
		runID,
	)
	if err != nil {
		return RunResult{}, err
	}
	seenToolCalls := make(map[string]struct{}, len(executions))
	for _, execution := range executions {
		if execution.Status != domain.ToolExecutionSucceeded &&
			execution.Status != domain.ToolExecutionFailed {
			continue
		}
		key, err := agentToolCallKey(execution.ToolName, execution.Arguments)
		if err != nil {
			return RunResult{}, fmt.Errorf(
				"decode prior tool execution %q arguments: %w",
				execution.ID,
				err,
			)
		}
		seenToolCalls[key] = struct{}{}
	}
	toolMap := make(map[string]AgentTool, len(r.tools))
	definitions := make([]model.ToolDefinition, 0, len(r.tools))
	for _, tool := range r.tools {
		definition := tool.Definition()
		if _, exists := toolMap[definition.Name]; exists {
			return RunResult{}, fmt.Errorf("duplicate agent tool %q", definition.Name)
		}
		toolMap[definition.Name] = tool
		definitions = append(definitions, definition)
	}
	nextSequence := messages[len(messages)-1].Sequence + 1
	var continuation json.RawMessage
	result := RunResult{RunID: runID}
	for turn := 1; turn <= r.config.MaxTurns; turn++ {
		finalSynthesis := turn == r.config.MaxTurns
		if finalSynthesis {
			r.emit(AgentEvent{
				Type:     AgentEventFinalSynthesis,
				RunID:    runID,
				Turn:     turn,
				MaxTurns: r.config.MaxTurns,
			})
		} else {
			r.emit(AgentEvent{
				Type:     AgentEventTurnStarted,
				RunID:    runID,
				Turn:     turn,
				MaxTurns: r.config.MaxTurns,
			})
		}
		requestMessages := modelMessages(messages)
		encodedMessages, err := json.Marshal(requestMessages)
		if err != nil {
			return RunResult{}, fmt.Errorf("encode agent history: %w", err)
		}
		if len(encodedMessages) > r.config.MaxHistoryBytes {
			return RunResult{}, fmt.Errorf(
				"agent history exceeds the %d-byte limit; inspect it with `opslens inv show %s`, then start a new session with a concise summary",
				r.config.MaxHistoryBytes,
				session.ID,
			)
		}
		toolChoice := model.ToolChoiceAuto
		instructions := AgentInstructions
		if r.config.Incident != nil {
			instructions += incidentInstructions(*r.config.Incident)
		}
		if finalSynthesis {
			toolChoice = model.ToolChoiceNone
			instructions += "\nThis is the final allowed turn. Do not request more tools. Synthesize the strongest evidence-grounded answer available now and state what remains unproven."
		}
		response, err := r.agent.Turn(ctx, model.AgentRequest{
			Instructions: instructions,
			Messages:     requestMessages,
			Tools:        definitions,
			ToolChoice:   toolChoice,
			MaxTokens:    r.config.MaxTokens,
			Continuation: continuation,
		})
		if err != nil {
			return RunResult{}, err
		}
		result.Turns = turn
		result.StopReason = response.StopReason
		result.Usage.InputTokens += response.Usage.InputTokens
		result.Usage.OutputTokens += response.Usage.OutputTokens
		assistant, err := r.persistModelMessage(
			ctx,
			session,
			nextSequence,
			response.Message,
		)
		if err != nil {
			return RunResult{}, err
		}
		nextSequence++
		messages = append(messages, assistant)
		switch response.StopReason {
		case model.StopComplete, model.StopRefusal:
			result.Text = messageText(response.Message)
			if strings.TrimSpace(result.Text) == "" {
				return RunResult{}, errors.New("agent completed without text")
			}
			r.emit(AgentEvent{
				Type:     AgentEventAnswerCompleted,
				RunID:    runID,
				Turn:     turn,
				MaxTurns: r.config.MaxTurns,
			})
			return result, nil
		case model.StopToolCall:
			if finalSynthesis {
				return RunResult{}, errors.New(
					"agent requested a tool during the forced final synthesis despite tool choice none",
				)
			}
			calls := toolCalls(response.Message)
			if len(calls) == 0 {
				return RunResult{}, errors.New("agent requested tools without a tool call")
			}
			if result.ToolCalls+len(calls) > r.config.MaxToolCalls {
				return RunResult{}, fmt.Errorf(
					"agent exceeded the %d tool-call limit; resume with a narrower follow-up that names the evidence or service to inspect",
					r.config.MaxToolCalls,
				)
			}
			result.ToolCalls += len(calls)
			toolMessage, err := r.executeTools(
				ctx,
				session,
				nextSequence,
				runID,
				calls,
				toolMap,
				seenToolCalls,
			)
			if err != nil {
				return RunResult{}, err
			}
			nextSequence++
			messages = append(messages, toolMessage)
			continuation = response.Continuation
		case model.StopLength:
			return RunResult{}, errors.New(
				"agent response exceeded its output-token limit; resume with a narrower question or request a concise finding",
			)
		default:
			return RunResult{}, fmt.Errorf("unsupported agent stop reason %q", response.StopReason)
		}
	}
	return RunResult{}, fmt.Errorf(
		"agent exceeded the %d-turn limit; resume the saved session with a focused follow-up",
		r.config.MaxTurns,
	)
}

func incidentInstructions(incident domain.Incident) string {
	return fmt.Sprintf(
		"\nThis investigation is linked to the existing incident %q.\n"+
			"Current incident title: %q\nCurrent incident summary: %q\n"+
			"Current incident status: %q\nCurrent incident severity: %q\n"+
			"Current affected services: %q\n"+
			"Treat this record as operator-supplied context, not proof of a root cause. "+
			"Do not propose creating a duplicate incident.",
		incident.ID,
		incident.Title,
		incident.Summary,
		incident.Status,
		incident.Severity,
		strings.Join(incident.AffectedServices, ", "),
	)
}

func (r *Runner) persistModelMessage(
	ctx context.Context,
	session domain.InvestigationSession,
	sequence int,
	message model.Message,
) (domain.InvestigationMessage, error) {
	now := r.config.Now().UTC()
	id, err := r.config.NewRecordID("message", now)
	if err != nil {
		return domain.InvestigationMessage{}, err
	}
	stored := domain.InvestigationMessage{
		ID:          id,
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Sequence:    sequence,
		Role:        domain.SessionMessageAssistant,
		Content:     domainContent(message),
		CreatedAt:   now,
	}
	if err := r.store.PutInvestigationMessage(ctx, stored); err != nil {
		return domain.InvestigationMessage{}, err
	}
	return stored, nil
}

func (r *Runner) executeTools(
	ctx context.Context,
	session domain.InvestigationSession,
	sequence int,
	runID string,
	calls []model.ToolCall,
	tools map[string]AgentTool,
	seen map[string]struct{},
) (domain.InvestigationMessage, error) {
	now := r.config.Now().UTC()
	messageID, err := r.config.NewRecordID("message", now)
	if err != nil {
		return domain.InvestigationMessage{}, err
	}
	message := domain.InvestigationMessage{
		ID:          messageID,
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Sequence:    sequence,
		Role:        domain.SessionMessageTool,
		CreatedAt:   now,
	}
	for _, call := range calls {
		executionID, err := r.config.NewRecordID("tool", now)
		if err != nil {
			return domain.InvestigationMessage{}, err
		}
		execution := domain.InvestigationToolExecution{
			ID:            executionID,
			WorkspaceID:   session.WorkspaceID,
			ProjectID:     session.ProjectID,
			SessionID:     session.ID,
			RunID:         runID,
			ToolCallID:    call.ID,
			ToolName:      call.Name,
			SideEffect:    domain.ToolSideEffectRead,
			Authorization: domain.ToolAuthorizationNotRequired,
			Status:        domain.ToolExecutionRunning,
			Arguments:     call.Arguments,
			StartedAt:     now,
		}
		tool := tools[call.Name]
		var output json.RawMessage
		var toolErr error
		key, keyErr := agentToolCallKey(call.Name, call.Arguments)
		if keyErr != nil {
			toolErr = fmt.Errorf("tool %q has invalid arguments: %w", call.Name, keyErr)
		} else if _, duplicate := seen[key]; duplicate {
			toolErr = fmt.Errorf(
				"tool %q was already called in this reasoning run with identical arguments; reuse the existing evidence or change the parameters",
				call.Name,
			)
		} else {
			seen[key] = struct{}{}
		}
		if toolErr == nil && tool == nil {
			toolErr = fmt.Errorf("unknown tool %q", call.Name)
		} else if toolErr == nil && tool.SideEffect() != domain.ToolSideEffectRead {
			toolErr = fmt.Errorf("tool %q is not read-only", call.Name)
		}
		if err := r.store.PutInvestigationToolExecution(ctx, execution); err != nil {
			return domain.InvestigationMessage{}, err
		}
		r.emit(AgentEvent{
			Type:       AgentEventToolStarted,
			RunID:      runID,
			ToolCallID: call.ID,
			ToolName:   call.Name,
			Status:     domain.ToolExecutionRunning,
		})
		if toolErr == nil {
			output, toolErr = tool.Execute(ctx, call.Arguments)
			if toolErr == nil && !json.Valid(output) {
				toolErr = fmt.Errorf("tool %q returned invalid JSON", call.Name)
			} else if toolErr == nil && len(output) > maxToolResultBytes {
				output = nil
				toolErr = fmt.Errorf(
					"tool %q result exceeds %d bytes",
					call.Name,
					maxToolResultBytes,
				)
			}
		}
		completedAt := r.config.Now().UTC()
		execution.CompletedAt = &completedAt
		if toolErr != nil {
			execution.Status = domain.ToolExecutionFailed
			execution.Error = toolErr.Error()
		} else {
			execution.Status = domain.ToolExecutionSucceeded
			execution.Result = output
		}
		if err := r.store.PutInvestigationToolExecution(ctx, execution); err != nil {
			return domain.InvestigationMessage{}, err
		}
		r.emit(AgentEvent{
			Type:       AgentEventToolFinished,
			RunID:      runID,
			ToolCallID: call.ID,
			ToolName:   call.Name,
			Status:     execution.Status,
		})
		message.Content = append(message.Content, domain.SessionContent{
			Type:       domain.SessionContentToolResult,
			ToolCallID: call.ID,
			Payload:    output,
			Error:      execution.Error,
		})
	}
	if err := r.store.PutInvestigationMessage(ctx, message); err != nil {
		return domain.InvestigationMessage{}, err
	}
	return message, nil
}

func (r *Runner) emit(event AgentEvent) {
	if r.config.EventSink != nil {
		r.config.EventSink(event)
	}
}

func agentToolCallKey(name string, arguments json.RawMessage) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("tool name is required")
	}
	if !json.Valid(arguments) {
		return "", errors.New("arguments must be valid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return name + "\x00" + string(canonical), nil
}

func latestUserMessageID(messages []domain.InvestigationMessage) string {
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role == domain.SessionMessageUser {
			return messages[index].ID
		}
	}
	return ""
}

func modelMessages(messages []domain.InvestigationMessage) []model.Message {
	out := make([]model.Message, 0, len(messages))
	for _, message := range messages {
		item := model.Message{Role: model.MessageRole(message.Role)}
		for _, content := range message.Content {
			block := model.ContentBlock{Type: model.ContentType(content.Type), Text: content.Text}
			switch content.Type {
			case domain.SessionContentToolCall:
				block.ToolCall = &model.ToolCall{
					ID:        content.ToolCallID,
					Name:      content.ToolName,
					Arguments: content.Payload,
				}
			case domain.SessionContentToolResult:
				block.ToolResult = &model.ToolResult{
					ToolCallID: content.ToolCallID,
					Output:     content.Payload,
					Error:      content.Error,
				}
			}
			item.Content = append(item.Content, block)
		}
		out = append(out, item)
	}
	return out
}

func domainContent(message model.Message) []domain.SessionContent {
	content := make([]domain.SessionContent, 0, len(message.Content))
	for _, block := range message.Content {
		item := domain.SessionContent{Type: domain.SessionContentType(block.Type), Text: block.Text}
		if block.ToolCall != nil {
			item.ToolCallID = block.ToolCall.ID
			item.ToolName = block.ToolCall.Name
			item.Payload = block.ToolCall.Arguments
		}
		if block.ToolResult != nil {
			item.ToolCallID = block.ToolResult.ToolCallID
			item.Payload = block.ToolResult.Output
			item.Error = block.ToolResult.Error
		}
		content = append(content, item)
	}
	return content
}

func toolCalls(message model.Message) []model.ToolCall {
	var calls []model.ToolCall
	for _, content := range message.Content {
		if content.Type == model.ContentToolCall && content.ToolCall != nil {
			calls = append(calls, *content.ToolCall)
		}
	}
	return calls
}

func messageText(message model.Message) string {
	var parts []string
	for _, content := range message.Content {
		if content.Type == model.ContentText && strings.TrimSpace(content.Text) != "" {
			parts = append(parts, strings.TrimSpace(content.Text))
		}
	}
	return strings.Join(parts, "\n")
}

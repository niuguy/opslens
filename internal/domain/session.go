package domain

import (
	"encoding/json"
	"time"
)

type InvestigationSessionStatus string

const (
	InvestigationSessionActive    InvestigationSessionStatus = "active"
	InvestigationSessionCompleted InvestigationSessionStatus = "completed"
)

func (s InvestigationSessionStatus) Valid() bool {
	return s == InvestigationSessionActive || s == InvestigationSessionCompleted
}

type InvestigationSession struct {
	ID          string                     `json:"id"`
	WorkspaceID string                     `json:"workspaceId"`
	ProjectID   string                     `json:"projectId"`
	IncidentID  string                     `json:"incidentId,omitempty"`
	Status      InvestigationSessionStatus `json:"status"`
	Title       string                     `json:"title,omitempty"`
	Provider    string                     `json:"provider"`
	Model       string                     `json:"model"`
	CreatedAt   time.Time                  `json:"createdAt"`
	UpdatedAt   time.Time                  `json:"updatedAt"`
	CompletedAt *time.Time                 `json:"completedAt,omitempty"`
}

type InvestigationSessionFilter struct {
	WorkspaceID string
	ProjectID   string
	IncidentID  string
	Status      InvestigationSessionStatus
	Limit       int
}

type SessionMessageRole string

const (
	SessionMessageUser      SessionMessageRole = "user"
	SessionMessageAssistant SessionMessageRole = "assistant"
	SessionMessageTool      SessionMessageRole = "tool"
)

func (r SessionMessageRole) Valid() bool {
	return r == SessionMessageUser ||
		r == SessionMessageAssistant ||
		r == SessionMessageTool
}

type SessionContentType string

const (
	SessionContentText       SessionContentType = "text"
	SessionContentToolCall   SessionContentType = "tool_call"
	SessionContentToolResult SessionContentType = "tool_result"
)

func (t SessionContentType) Valid() bool {
	return t == SessionContentText ||
		t == SessionContentToolCall ||
		t == SessionContentToolResult
}

// SessionContent is the durable, provider-independent conversation format.
// Payload contains tool arguments or output, never a provider wire response.
type SessionContent struct {
	Type       SessionContentType `json:"type"`
	Text       string             `json:"text,omitempty"`
	ToolCallID string             `json:"toolCallId,omitempty"`
	ToolName   string             `json:"toolName,omitempty"`
	Payload    json.RawMessage    `json:"payload,omitempty"`
	Error      string             `json:"error,omitempty"`
}

type InvestigationMessage struct {
	ID          string             `json:"id"`
	WorkspaceID string             `json:"workspaceId"`
	ProjectID   string             `json:"projectId"`
	SessionID   string             `json:"sessionId"`
	Sequence    int                `json:"sequence"`
	Role        SessionMessageRole `json:"role"`
	Content     []SessionContent   `json:"content"`
	CreatedAt   time.Time          `json:"createdAt"`
}

type ToolSideEffect string

const (
	ToolSideEffectRead  ToolSideEffect = "read"
	ToolSideEffectWrite ToolSideEffect = "write"
)

func (s ToolSideEffect) Valid() bool {
	return s == ToolSideEffectRead || s == ToolSideEffectWrite
}

type ToolAuthorization string

const (
	ToolAuthorizationNotRequired ToolAuthorization = "not_required"
	ToolAuthorizationPending     ToolAuthorization = "pending"
	ToolAuthorizationApproved    ToolAuthorization = "approved"
	ToolAuthorizationDenied      ToolAuthorization = "denied"
)

func (a ToolAuthorization) Valid() bool {
	return a == ToolAuthorizationNotRequired ||
		a == ToolAuthorizationPending ||
		a == ToolAuthorizationApproved ||
		a == ToolAuthorizationDenied
}

type ToolExecutionStatus string

const (
	ToolExecutionPending   ToolExecutionStatus = "pending"
	ToolExecutionRunning   ToolExecutionStatus = "running"
	ToolExecutionSucceeded ToolExecutionStatus = "succeeded"
	ToolExecutionFailed    ToolExecutionStatus = "failed"
	ToolExecutionDenied    ToolExecutionStatus = "denied"
)

func (s ToolExecutionStatus) Valid() bool {
	return s == ToolExecutionPending ||
		s == ToolExecutionRunning ||
		s == ToolExecutionSucceeded ||
		s == ToolExecutionFailed ||
		s == ToolExecutionDenied
}

type InvestigationToolExecution struct {
	ID            string              `json:"id"`
	WorkspaceID   string              `json:"workspaceId"`
	ProjectID     string              `json:"projectId"`
	SessionID     string              `json:"sessionId"`
	RunID         string              `json:"runId"`
	ToolCallID    string              `json:"toolCallId"`
	ToolName      string              `json:"toolName"`
	SideEffect    ToolSideEffect      `json:"sideEffect"`
	Authorization ToolAuthorization   `json:"authorization"`
	Status        ToolExecutionStatus `json:"status"`
	Arguments     json.RawMessage     `json:"arguments"`
	Result        json.RawMessage     `json:"result,omitempty"`
	Error         string              `json:"error,omitempty"`
	StartedAt     time.Time           `json:"startedAt"`
	CompletedAt   *time.Time          `json:"completedAt,omitempty"`
}

type InvestigationOutcomeKind string

const (
	InvestigationOutcomeIncident         InvestigationOutcomeKind = "incident"
	InvestigationOutcomeRemediationIssue InvestigationOutcomeKind = "remediation_issue"
)

func (k InvestigationOutcomeKind) Valid() bool {
	return k == InvestigationOutcomeIncident ||
		k == InvestigationOutcomeRemediationIssue
}

type InvestigationOutcome struct {
	WorkspaceID    string                   `json:"workspaceId"`
	ProjectID      string                   `json:"projectId"`
	SessionID      string                   `json:"sessionId"`
	Kind           InvestigationOutcomeKind `json:"kind"`
	OutcomeID      string                   `json:"outcomeId"`
	IssueKind      string                   `json:"issueKind,omitempty"`
	TargetProvider string                   `json:"targetProvider,omitempty"`
	ExternalID     string                   `json:"externalId,omitempty"`
	URL            string                   `json:"url,omitempty"`
	CreatedAt      time.Time                `json:"createdAt"`
}

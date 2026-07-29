package domain

import "time"

type RemediationIssueKind string

const (
	RemediationIssueBug      RemediationIssueKind = "bug"
	RemediationIssueTask     RemediationIssueKind = "task"
	RemediationIssueFollowUp RemediationIssueKind = "follow_up"
	RemediationIssueProblem  RemediationIssueKind = "problem"
)

func (kind RemediationIssueKind) Valid() bool {
	switch kind {
	case RemediationIssueBug,
		RemediationIssueTask,
		RemediationIssueFollowUp,
		RemediationIssueProblem:
		return true
	default:
		return false
	}
}

type RemediationIssueStatus string

const (
	RemediationIssueStatusOpen   RemediationIssueStatus = "open"
	RemediationIssueStatusClosed RemediationIssueStatus = "closed"
)

func (status RemediationIssueStatus) Valid() bool {
	return status == RemediationIssueStatusOpen ||
		status == RemediationIssueStatusClosed
}

type RemediationIssue struct {
	ID          string                 `json:"id"`
	WorkspaceID string                 `json:"workspaceId"`
	ProjectID   string                 `json:"projectId"`
	Kind        RemediationIssueKind   `json:"kind"`
	Status      RemediationIssueStatus `json:"status"`
	Title       string                 `json:"title"`
	Description string                 `json:"description,omitempty"`
	CreatedAt   time.Time              `json:"createdAt"`
	UpdatedAt   time.Time              `json:"updatedAt"`
	ClosedAt    *time.Time             `json:"closedAt,omitempty"`
}

type RemediationIssueFilter struct {
	WorkspaceID string
	ProjectID   string
	Kind        RemediationIssueKind
	Status      RemediationIssueStatus
}

type InvestigationResolution struct {
	WorkspaceID        string            `json:"workspaceId"`
	ProjectID          string            `json:"projectId"`
	SessionID          string            `json:"sessionId"`
	CompletedAt        time.Time         `json:"completedAt"`
	ExistingIncidentID string            `json:"existingIncidentId,omitempty"`
	Incident           *Incident         `json:"incident,omitempty"`
	Issue              *RemediationIssue `json:"issue,omitempty"`
}

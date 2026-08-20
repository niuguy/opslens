package domain

import "time"

type IncidentSeverity string

const (
	IncidentSeverityCritical IncidentSeverity = "critical"
	IncidentSeverityHigh     IncidentSeverity = "high"
	IncidentSeverityMedium   IncidentSeverity = "medium"
	IncidentSeverityLow      IncidentSeverity = "low"
)

func (severity IncidentSeverity) Valid() bool {
	switch severity {
	case IncidentSeverityCritical,
		IncidentSeverityHigh,
		IncidentSeverityMedium,
		IncidentSeverityLow:
		return true
	default:
		return false
	}
}

type IncidentStatus string

const (
	IncidentStatusTriage        IncidentStatus = "triage"
	IncidentStatusInvestigating IncidentStatus = "investigating"
	IncidentStatusMitigating    IncidentStatus = "mitigating"
	IncidentStatusMonitoring    IncidentStatus = "monitoring"
	IncidentStatusResolved      IncidentStatus = "resolved"
	IncidentStatusPostIncident  IncidentStatus = "post_incident"
	IncidentStatusClosed        IncidentStatus = "closed"
	IncidentStatusCancelled     IncidentStatus = "cancelled"
)

func (status IncidentStatus) Valid() bool {
	switch status {
	case IncidentStatusTriage,
		IncidentStatusInvestigating,
		IncidentStatusMitigating,
		IncidentStatusMonitoring,
		IncidentStatusResolved,
		IncidentStatusPostIncident,
		IncidentStatusClosed,
		IncidentStatusCancelled:
		return true
	default:
		return false
	}
}

func (status IncidentStatus) Active() bool {
	switch status {
	case IncidentStatusTriage,
		IncidentStatusInvestigating,
		IncidentStatusMitigating,
		IncidentStatusMonitoring:
		return true
	default:
		return false
	}
}

func (status IncidentStatus) Mutable() bool {
	return status.Valid() && status != IncidentStatusClosed && status != IncidentStatusCancelled
}

func (status IncidentStatus) Terminal() bool {
	return status == IncidentStatusClosed || status == IncidentStatusCancelled
}

func (status IncidentStatus) CanTransitionTo(next IncidentStatus) bool {
	if status == next || !status.Valid() || !next.Valid() {
		return false
	}
	switch status {
	case IncidentStatusTriage:
		return next == IncidentStatusInvestigating || next == IncidentStatusCancelled
	case IncidentStatusInvestigating:
		return next == IncidentStatusMitigating ||
			next == IncidentStatusMonitoring ||
			next == IncidentStatusResolved ||
			next == IncidentStatusCancelled
	case IncidentStatusMitigating:
		return next == IncidentStatusInvestigating ||
			next == IncidentStatusMonitoring ||
			next == IncidentStatusResolved ||
			next == IncidentStatusCancelled
	case IncidentStatusMonitoring:
		return next == IncidentStatusInvestigating ||
			next == IncidentStatusMitigating ||
			next == IncidentStatusResolved ||
			next == IncidentStatusCancelled
	case IncidentStatusResolved:
		return next == IncidentStatusInvestigating ||
			next == IncidentStatusPostIncident ||
			next == IncidentStatusClosed
	case IncidentStatusPostIncident:
		return next == IncidentStatusInvestigating || next == IncidentStatusClosed
	default:
		return false
	}
}

type Incident struct {
	ID               string           `json:"id"`
	WorkspaceID      string           `json:"workspaceId"`
	ProjectID        string           `json:"projectId"`
	Status           IncidentStatus   `json:"status"`
	Severity         IncidentSeverity `json:"severity,omitempty"`
	Title            string           `json:"title"`
	Summary          string           `json:"summary,omitempty"`
	AffectedServices []string         `json:"affectedServices,omitempty"`
	StartedAt        time.Time        `json:"startedAt"`
	UpdatedAt        time.Time        `json:"updatedAt"`
	StatusChangedAt  time.Time        `json:"statusChangedAt"`
	ClosedAt         *time.Time       `json:"closedAt,omitempty"`
}

type IncidentNoteKind string

const (
	IncidentNoteObservation IncidentNoteKind = "observation"
	IncidentNoteDecision    IncidentNoteKind = "decision"
	IncidentNoteMitigation  IncidentNoteKind = "mitigation"
	IncidentNoteAction      IncidentNoteKind = "action"
)

func (kind IncidentNoteKind) Valid() bool {
	switch kind {
	case IncidentNoteObservation,
		IncidentNoteDecision,
		IncidentNoteMitigation,
		IncidentNoteAction:
		return true
	default:
		return false
	}
}

type IncidentNote struct {
	ID          string           `json:"id"`
	WorkspaceID string           `json:"workspaceId"`
	ProjectID   string           `json:"projectId"`
	IncidentID  string           `json:"incidentId"`
	Kind        IncidentNoteKind `json:"kind"`
	Body        string           `json:"body"`
	CreatedAt   time.Time        `json:"createdAt"`
}

type IncidentFilter struct {
	WorkspaceID string
	ProjectID   string
	Status      IncidentStatus
}

type ObservationFilter struct {
	WorkspaceID string
	ProjectID   string
	IncidentID  string
	ServiceKey  string
	Provider    string
}

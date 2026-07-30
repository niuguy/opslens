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
	IncidentStatusOpen   IncidentStatus = "open"
	IncidentStatusClosed IncidentStatus = "closed"
)

func (status IncidentStatus) Valid() bool {
	return status == IncidentStatusOpen || status == IncidentStatusClosed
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

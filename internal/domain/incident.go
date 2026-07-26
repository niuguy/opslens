package domain

import "time"

type IncidentStatus string

const (
	IncidentStatusOpen   IncidentStatus = "open"
	IncidentStatusClosed IncidentStatus = "closed"
)

func (status IncidentStatus) Valid() bool {
	return status == IncidentStatusOpen || status == IncidentStatusClosed
}

type Incident struct {
	ID          string         `json:"id"`
	WorkspaceID string         `json:"workspaceId"`
	ProjectID   string         `json:"projectId"`
	Status      IncidentStatus `json:"status"`
	Title       string         `json:"title"`
	Summary     string         `json:"summary,omitempty"`
	StartedAt   time.Time      `json:"startedAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	ClosedAt    *time.Time     `json:"closedAt,omitempty"`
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

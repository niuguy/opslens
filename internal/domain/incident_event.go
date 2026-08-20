package domain

import (
	"encoding/json"
	"time"
)

type IncidentEventType string

const (
	IncidentEventCreated           IncidentEventType = "incident_created"
	IncidentEventDetailsUpdated    IncidentEventType = "incident_details_updated"
	IncidentEventStatusChanged     IncidentEventType = "incident_status_changed"
	IncidentEventNoteAdded         IncidentEventType = "incident_note_added"
	IncidentEventHypothesisCreated IncidentEventType = "incident_hypothesis_created"
	IncidentEventHypothesisUpdated IncidentEventType = "incident_hypothesis_updated"
)

func (eventType IncidentEventType) Valid() bool {
	switch eventType {
	case IncidentEventCreated,
		IncidentEventDetailsUpdated,
		IncidentEventStatusChanged,
		IncidentEventNoteAdded,
		IncidentEventHypothesisCreated,
		IncidentEventHypothesisUpdated:
		return true
	default:
		return false
	}
}

type IncidentEvent struct {
	ID          string            `json:"id"`
	WorkspaceID string            `json:"workspaceId"`
	ProjectID   string            `json:"projectId"`
	IncidentID  string            `json:"incidentId"`
	Sequence    int               `json:"sequence"`
	Type        IncidentEventType `json:"type"`
	Payload     json.RawMessage   `json:"payload"`
	OccurredAt  time.Time         `json:"occurredAt"`
}

type IncidentEventFilter struct {
	WorkspaceID string
	ProjectID   string
	IncidentID  string
	Type        IncidentEventType
}

package domain

import "time"

type EvidenceReference struct {
	EvidenceID    string       `json:"evidenceId"`
	Kind          EvidenceKind `json:"kind"`
	ServiceKey    string       `json:"serviceKey,omitempty"`
	IncidentID    string       `json:"incidentId,omitempty"`
	ObservationID string       `json:"observationId,omitempty"`
	Path          string       `json:"path,omitempty"`
	SourceURL     string       `json:"sourceUrl,omitempty"`
	StartLine     int          `json:"startLine,omitempty"`
	EndLine       int          `json:"endLine,omitempty"`
}

type IncidentAnswer struct {
	ID             string              `json:"id"`
	WorkspaceID    string              `json:"workspaceId"`
	ProjectID      string              `json:"projectId"`
	IncidentID     string              `json:"incidentId"`
	Question       string              `json:"question"`
	Answer         string              `json:"answer"`
	Provider       string              `json:"provider"`
	Model          string              `json:"model"`
	RetrievalMode  string              `json:"retrievalMode"`
	Evidence       []EvidenceReference `json:"evidence"`
	ObservationIDs []string            `json:"observationIds"`
	CreatedAt      time.Time           `json:"createdAt"`
}

type IncidentAnswerFilter struct {
	WorkspaceID string
	ProjectID   string
	IncidentID  string
}

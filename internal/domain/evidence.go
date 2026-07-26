package domain

import "time"

type EvidenceKind string

const (
	EvidenceKindDocument    EvidenceKind = "document"
	EvidenceKindService     EvidenceKind = "service"
	EvidenceKindSignal      EvidenceKind = "signal"
	EvidenceKindQuery       EvidenceKind = "query"
	EvidenceKindIncident    EvidenceKind = "incident"
	EvidenceKindObservation EvidenceKind = "observation"
	EvidenceKindRemediation EvidenceKind = "remediation_issue"
)

func (k EvidenceKind) Valid() bool {
	switch k {
	case EvidenceKindService, EvidenceKindSignal, EvidenceKindQuery,
		EvidenceKindIncident, EvidenceKindObservation, EvidenceKindRemediation:
		return true
	default:
		return false
	}
}

type SearchEvidence struct {
	ID          string       `json:"id"`
	WorkspaceID string       `json:"workspaceId"`
	ProjectID   string       `json:"projectId"`
	OwnerKind   string       `json:"ownerKind"`
	OwnerID     string       `json:"ownerId"`
	Kind        EvidenceKind `json:"kind"`
	ServiceKey  string       `json:"serviceKey,omitempty"`
	IncidentID  string       `json:"incidentId,omitempty"`
	Title       string       `json:"title"`
	Content     string       `json:"content"`
	Path        string       `json:"path,omitempty"`
	StartLine   int          `json:"startLine,omitempty"`
	EndLine     int          `json:"endLine,omitempty"`
	SourceURL   string       `json:"sourceUrl,omitempty"`
	ContentHash string       `json:"contentHash"`
	UpdatedAt   time.Time    `json:"updatedAt"`
}

type EvidenceProjection struct {
	WorkspaceID string           `json:"workspaceId"`
	ProjectID   string           `json:"projectId"`
	OwnerKind   string           `json:"ownerKind"`
	OwnerID     string           `json:"ownerId"`
	Documents   []SearchEvidence `json:"documents"`
}

type EvidenceFilter struct {
	WorkspaceID string
	ProjectID   string
	ServiceKey  string
	IncidentID  string
	Kind        EvidenceKind
}

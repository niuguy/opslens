package domain

import "time"

type HypothesisStatus string

const (
	HypothesisStatusCandidate    HypothesisStatus = "candidate"
	HypothesisStatusValidated    HypothesisStatus = "validated"
	HypothesisStatusInvalidated  HypothesisStatus = "invalidated"
	HypothesisStatusInconclusive HypothesisStatus = "inconclusive"
)

func (status HypothesisStatus) Valid() bool {
	switch status {
	case HypothesisStatusCandidate,
		HypothesisStatusValidated,
		HypothesisStatusInvalidated,
		HypothesisStatusInconclusive:
		return true
	default:
		return false
	}
}

func (status HypothesisStatus) CanTransitionTo(next HypothesisStatus) bool {
	if !status.Valid() || !next.Valid() || status == next {
		return false
	}
	switch status {
	case HypothesisStatusCandidate, HypothesisStatusInconclusive:
		return true
	case HypothesisStatusValidated, HypothesisStatusInvalidated:
		return next == HypothesisStatusCandidate
	default:
		return false
	}
}

type HypothesisAuthorType string

const (
	HypothesisAuthorOperator HypothesisAuthorType = "operator"
	HypothesisAuthorAgent    HypothesisAuthorType = "agent"
	HypothesisAuthorSystem   HypothesisAuthorType = "system"
)

func (authorType HypothesisAuthorType) Valid() bool {
	return authorType == HypothesisAuthorOperator ||
		authorType == HypothesisAuthorAgent ||
		authorType == HypothesisAuthorSystem
}

type IncidentHypothesis struct {
	ID                    string               `json:"id"`
	WorkspaceID           string               `json:"workspaceId"`
	ProjectID             string               `json:"projectId"`
	IncidentID            string               `json:"incidentId"`
	Version               int                  `json:"version"`
	Status                HypothesisStatus     `json:"status"`
	Claim                 string               `json:"claim"`
	Rationale             string               `json:"rationale,omitempty"`
	Confidence            float64              `json:"confidence"`
	SupportingEvidence    []EvidenceReference  `json:"supportingEvidence,omitempty"`
	ContradictingEvidence []EvidenceReference  `json:"contradictingEvidence,omitempty"`
	AuthorType            HypothesisAuthorType `json:"authorType"`
	Author                string               `json:"author,omitempty"`
	CreatedAt             time.Time            `json:"createdAt"`
	UpdatedAt             time.Time            `json:"updatedAt"`
}

type IncidentHypothesisFilter struct {
	WorkspaceID string
	ProjectID   string
	IncidentID  string
	Status      HypothesisStatus
}

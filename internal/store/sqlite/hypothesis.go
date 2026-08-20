package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/niuguy/opslens/internal/domain"
)

func (s *Store) CreateIncidentHypothesis(
	ctx context.Context,
	hypothesis domain.IncidentHypothesis,
) error {
	if err := validateIncidentHypothesis(hypothesis); err != nil {
		return err
	}
	if hypothesis.Version != 1 {
		return errors.New("new incident hypothesis must start at version 1")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	incident, err := hypothesisIncident(ctx, tx, hypothesis.WorkspaceID, hypothesis.ProjectID, hypothesis.IncidentID)
	if err != nil {
		return err
	}
	if hypothesis.CreatedAt.Before(incident.StartedAt) {
		return errors.New("hypothesis creation time cannot precede incident start")
	}
	supporting, contradicting, err := encodeHypothesisEvidence(hypothesis)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO incident_hypotheses(
  workspace_id, project_id, id, incident_id, version, status, claim, rationale,
  confidence, supporting_evidence_json, contradicting_evidence_json,
  author_type, author, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		hypothesis.WorkspaceID,
		hypothesis.ProjectID,
		hypothesis.ID,
		hypothesis.IncidentID,
		hypothesis.Version,
		hypothesis.Status,
		hypothesis.Claim,
		hypothesis.Rationale,
		hypothesis.Confidence,
		supporting,
		contradicting,
		hypothesis.AuthorType,
		hypothesis.Author,
		formatTime(hypothesis.CreatedAt),
		formatTime(hypothesis.UpdatedAt),
	); err != nil {
		return fmt.Errorf("create incident hypothesis %q: %w", hypothesis.ID, err)
	}
	if err := appendIncidentEventTx(
		ctx,
		tx,
		hypothesis.WorkspaceID,
		hypothesis.ProjectID,
		hypothesis.IncidentID,
		domain.IncidentEventHypothesisCreated,
		hypothesis,
		hypothesis.CreatedAt,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE incident_records
SET updated_at = CASE WHEN updated_at < ? THEN ? ELSE updated_at END
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		formatTime(hypothesis.UpdatedAt),
		formatTime(hypothesis.UpdatedAt),
		hypothesis.WorkspaceID,
		hypothesis.ProjectID,
		hypothesis.IncidentID,
	); err != nil {
		return fmt.Errorf("refresh incident after hypothesis creation: %w", err)
	}
	return tx.Commit()
}

func (s *Store) UpdateIncidentHypothesis(
	ctx context.Context,
	hypothesis domain.IncidentHypothesis,
) error {
	if err := validateIncidentHypothesis(hypothesis); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := hypothesisIncident(
		ctx,
		tx,
		hypothesis.WorkspaceID,
		hypothesis.ProjectID,
		hypothesis.IncidentID,
	); err != nil {
		return err
	}
	current, err := scanIncidentHypothesis(tx.QueryRowContext(ctx, hypothesisSelect+`
WHERE workspace_id = ? AND project_id = ? AND incident_id = ? AND id = ?`,
		hypothesis.WorkspaceID,
		hypothesis.ProjectID,
		hypothesis.IncidentID,
		hypothesis.ID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("incident hypothesis %q was not found", hypothesis.ID)
	}
	if err != nil {
		return err
	}
	if hypothesis.Version != current.Version+1 {
		return fmt.Errorf(
			"incident hypothesis %q version must advance from %d to %d",
			hypothesis.ID,
			current.Version,
			current.Version+1,
		)
	}
	if !hypothesis.CreatedAt.Equal(current.CreatedAt) ||
		hypothesis.AuthorType != current.AuthorType ||
		hypothesis.Author != current.Author {
		return errors.New("hypothesis creation and author fields cannot be changed")
	}
	if hypothesis.UpdatedAt.Before(current.UpdatedAt) {
		return errors.New("hypothesis update time cannot move backwards")
	}
	if hypothesis.Status != current.Status && !current.Status.CanTransitionTo(hypothesis.Status) {
		return fmt.Errorf(
			"incident hypothesis %q cannot transition from %s to %s",
			hypothesis.ID,
			current.Status,
			hypothesis.Status,
		)
	}
	supporting, contradicting, err := encodeHypothesisEvidence(hypothesis)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `
UPDATE incident_hypotheses
SET version = ?, status = ?, claim = ?, rationale = ?, confidence = ?,
    supporting_evidence_json = ?, contradicting_evidence_json = ?, updated_at = ?
WHERE workspace_id = ? AND project_id = ? AND incident_id = ? AND id = ?
  AND version = ?`,
		hypothesis.Version,
		hypothesis.Status,
		hypothesis.Claim,
		hypothesis.Rationale,
		hypothesis.Confidence,
		supporting,
		contradicting,
		formatTime(hypothesis.UpdatedAt),
		hypothesis.WorkspaceID,
		hypothesis.ProjectID,
		hypothesis.IncidentID,
		hypothesis.ID,
		current.Version,
	)
	if err != nil {
		return fmt.Errorf("update incident hypothesis %q: %w", hypothesis.ID, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("incident hypothesis %q changed concurrently", hypothesis.ID)
	}
	if err := appendIncidentEventTx(
		ctx,
		tx,
		hypothesis.WorkspaceID,
		hypothesis.ProjectID,
		hypothesis.IncidentID,
		domain.IncidentEventHypothesisUpdated,
		struct {
			Before domain.IncidentHypothesis `json:"before"`
			After  domain.IncidentHypothesis `json:"after"`
		}{Before: current, After: hypothesis},
		hypothesis.UpdatedAt,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE incident_records
SET updated_at = CASE WHEN updated_at < ? THEN ? ELSE updated_at END
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		formatTime(hypothesis.UpdatedAt),
		formatTime(hypothesis.UpdatedAt),
		hypothesis.WorkspaceID,
		hypothesis.ProjectID,
		hypothesis.IncidentID,
	); err != nil {
		return fmt.Errorf("refresh incident after hypothesis update: %w", err)
	}
	return tx.Commit()
}

func (s *Store) IncidentHypothesis(
	ctx context.Context,
	workspaceID string,
	projectID string,
	incidentID string,
	id string,
) (domain.IncidentHypothesis, bool, error) {
	if strings.TrimSpace(workspaceID) == "" ||
		strings.TrimSpace(projectID) == "" ||
		strings.TrimSpace(incidentID) == "" ||
		strings.TrimSpace(id) == "" {
		return domain.IncidentHypothesis{}, false, errors.New(
			"hypothesis workspace, project, incident, and ID are required",
		)
	}
	hypothesis, err := scanIncidentHypothesis(s.db.QueryRowContext(ctx, hypothesisSelect+`
WHERE workspace_id = ? AND project_id = ? AND incident_id = ? AND id = ?`,
		workspaceID, projectID, incidentID, id,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.IncidentHypothesis{}, false, nil
	}
	if err != nil {
		return domain.IncidentHypothesis{}, false, err
	}
	return hypothesis, true, nil
}

func (s *Store) IncidentHypotheses(
	ctx context.Context,
	filter domain.IncidentHypothesisFilter,
) ([]domain.IncidentHypothesis, error) {
	if strings.TrimSpace(filter.WorkspaceID) == "" ||
		strings.TrimSpace(filter.ProjectID) == "" ||
		strings.TrimSpace(filter.IncidentID) == "" {
		return nil, errors.New("hypothesis workspace, project, and incident are required")
	}
	if filter.Status != "" && !filter.Status.Valid() {
		return nil, fmt.Errorf("invalid hypothesis status %q", filter.Status)
	}
	rows, err := s.db.QueryContext(ctx, hypothesisSelect+`
WHERE workspace_id = ? AND project_id = ? AND incident_id = ?
  AND (? = '' OR status = ?)
ORDER BY created_at, id`,
		filter.WorkspaceID,
		filter.ProjectID,
		filter.IncidentID,
		string(filter.Status),
		string(filter.Status),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hypotheses []domain.IncidentHypothesis
	for rows.Next() {
		hypothesis, err := scanIncidentHypothesis(rows)
		if err != nil {
			return nil, err
		}
		hypotheses = append(hypotheses, hypothesis)
	}
	return hypotheses, rows.Err()
}

const hypothesisSelect = `
SELECT id, workspace_id, project_id, incident_id, version, status, claim,
       rationale, confidence, supporting_evidence_json,
       contradicting_evidence_json, author_type, author, created_at, updated_at
FROM incident_hypotheses
`

func hypothesisIncident(
	ctx context.Context,
	tx *sql.Tx,
	workspaceID string,
	projectID string,
	incidentID string,
) (domain.Incident, error) {
	incident, err := scanIncident(tx.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, status, severity, title, summary,
       affected_services_json, started_at, updated_at, status_changed_at, closed_at
FROM incident_records
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		workspaceID, projectID, incidentID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Incident{}, fmt.Errorf("incident %q was not found", incidentID)
	}
	if err != nil {
		return domain.Incident{}, err
	}
	if !incident.Status.Mutable() {
		return domain.Incident{}, fmt.Errorf("incident %q is %s", incident.ID, incident.Status)
	}
	return incident, nil
}

func encodeHypothesisEvidence(hypothesis domain.IncidentHypothesis) (string, string, error) {
	supporting, err := json.Marshal(hypothesis.SupportingEvidence)
	if err != nil {
		return "", "", fmt.Errorf("encode supporting evidence: %w", err)
	}
	contradicting, err := json.Marshal(hypothesis.ContradictingEvidence)
	if err != nil {
		return "", "", fmt.Errorf("encode contradicting evidence: %w", err)
	}
	return string(supporting), string(contradicting), nil
}

func scanIncidentHypothesis(row scanner) (domain.IncidentHypothesis, error) {
	var hypothesis domain.IncidentHypothesis
	var status, supporting, contradicting, authorType, createdAt, updatedAt string
	if err := row.Scan(
		&hypothesis.ID,
		&hypothesis.WorkspaceID,
		&hypothesis.ProjectID,
		&hypothesis.IncidentID,
		&hypothesis.Version,
		&status,
		&hypothesis.Claim,
		&hypothesis.Rationale,
		&hypothesis.Confidence,
		&supporting,
		&contradicting,
		&authorType,
		&hypothesis.Author,
		&createdAt,
		&updatedAt,
	); err != nil {
		return domain.IncidentHypothesis{}, err
	}
	hypothesis.Status = domain.HypothesisStatus(status)
	hypothesis.AuthorType = domain.HypothesisAuthorType(authorType)
	if err := json.Unmarshal([]byte(supporting), &hypothesis.SupportingEvidence); err != nil {
		return domain.IncidentHypothesis{}, fmt.Errorf("decode hypothesis supporting evidence: %w", err)
	}
	if err := json.Unmarshal([]byte(contradicting), &hypothesis.ContradictingEvidence); err != nil {
		return domain.IncidentHypothesis{}, fmt.Errorf("decode hypothesis contradicting evidence: %w", err)
	}
	var err error
	hypothesis.CreatedAt, err = parseTime(createdAt)
	if err != nil {
		return domain.IncidentHypothesis{}, fmt.Errorf("decode hypothesis creation time: %w", err)
	}
	hypothesis.UpdatedAt, err = parseTime(updatedAt)
	if err != nil {
		return domain.IncidentHypothesis{}, fmt.Errorf("decode hypothesis update time: %w", err)
	}
	return hypothesis, nil
}

func validateIncidentHypothesis(hypothesis domain.IncidentHypothesis) error {
	if strings.TrimSpace(hypothesis.ID) == "" ||
		strings.TrimSpace(hypothesis.WorkspaceID) == "" ||
		strings.TrimSpace(hypothesis.ProjectID) == "" ||
		strings.TrimSpace(hypothesis.IncidentID) == "" ||
		hypothesis.Version < 1 ||
		!hypothesis.Status.Valid() ||
		strings.TrimSpace(hypothesis.Claim) == "" ||
		hypothesis.Claim != strings.TrimSpace(hypothesis.Claim) ||
		!hypothesis.AuthorType.Valid() ||
		hypothesis.CreatedAt.IsZero() ||
		hypothesis.UpdatedAt.IsZero() {
		return errors.New(
			"hypothesis ID, scope, incident, version, status, claim, author type, and timestamps are required",
		)
	}
	if len(hypothesis.Claim) > 8*1024 {
		return errors.New("hypothesis claim exceeds 8 KiB")
	}
	if hypothesis.Rationale != strings.TrimSpace(hypothesis.Rationale) || len(hypothesis.Rationale) > 64*1024 {
		return errors.New("hypothesis rationale must be trimmed and at most 64 KiB")
	}
	if hypothesis.Author != strings.TrimSpace(hypothesis.Author) || len(hypothesis.Author) > 256 {
		return errors.New("hypothesis author must be trimmed and at most 256 bytes")
	}
	if hypothesis.Status != domain.HypothesisStatusCandidate && hypothesis.Rationale == "" {
		return errors.New("assessed hypothesis requires a rationale")
	}
	if math.IsNaN(hypothesis.Confidence) || math.IsInf(hypothesis.Confidence, 0) ||
		hypothesis.Confidence < 0 || hypothesis.Confidence > 1 {
		return errors.New("hypothesis confidence must be between 0 and 1")
	}
	if hypothesis.UpdatedAt.Before(hypothesis.CreatedAt) {
		return errors.New("hypothesis update time cannot precede creation time")
	}
	if len(hypothesis.SupportingEvidence) > 100 || len(hypothesis.ContradictingEvidence) > 100 {
		return errors.New("hypothesis cannot reference more than 100 items per evidence relation")
	}
	seen := map[string]string{}
	for relation, references := range map[string][]domain.EvidenceReference{
		"supporting":    hypothesis.SupportingEvidence,
		"contradicting": hypothesis.ContradictingEvidence,
	} {
		for _, reference := range references {
			if strings.TrimSpace(reference.EvidenceID) == "" ||
				reference.EvidenceID != strings.TrimSpace(reference.EvidenceID) ||
				(reference.Kind != domain.EvidenceKindDocument && !reference.Kind.Valid()) {
				return fmt.Errorf("%s hypothesis evidence requires an ID and valid kind", relation)
			}
			key := string(reference.Kind) + "\x00" + reference.EvidenceID
			if previous, exists := seen[key]; exists {
				return fmt.Errorf("hypothesis evidence %q is both %s and %s", reference.EvidenceID, previous, relation)
			}
			seen[key] = relation
		}
	}
	if hypothesis.Status == domain.HypothesisStatusValidated && len(hypothesis.SupportingEvidence) == 0 {
		return errors.New("validated hypothesis requires supporting evidence")
	}
	if hypothesis.Status == domain.HypothesisStatusInvalidated && len(hypothesis.ContradictingEvidence) == 0 {
		return errors.New("invalidated hypothesis requires contradicting evidence")
	}
	return nil
}

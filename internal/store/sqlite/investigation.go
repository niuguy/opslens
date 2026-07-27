package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/niuguy/opslens/internal/domain"
)

func (s *Store) PutIncidentAnswer(ctx context.Context, answer domain.IncidentAnswer) error {
	if err := validateIncidentAnswer(answer); err != nil {
		return err
	}
	if _, found, err := s.Incident(
		ctx,
		answer.WorkspaceID,
		answer.ProjectID,
		answer.IncidentID,
	); err != nil {
		return err
	} else if !found {
		return fmt.Errorf("incident %q was not found", answer.IncidentID)
	}
	evidence, err := json.Marshal(answer.Evidence)
	if err != nil {
		return fmt.Errorf("encode incident answer evidence: %w", err)
	}
	observationIDs, err := json.Marshal(answer.ObservationIDs)
	if err != nil {
		return fmt.Errorf("encode incident answer observation IDs: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO incident_answers(
  workspace_id, project_id, id, incident_id, question, answer, provider, model,
  retrieval_mode, evidence_json, observation_ids_json, created_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		answer.WorkspaceID,
		answer.ProjectID,
		answer.ID,
		answer.IncidentID,
		answer.Question,
		answer.Answer,
		answer.Provider,
		answer.Model,
		answer.RetrievalMode,
		string(evidence),
		string(observationIDs),
		formatTime(answer.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert incident answer %q: %w", answer.ID, err)
	}
	return nil
}

func (s *Store) IncidentAnswers(
	ctx context.Context,
	filter domain.IncidentAnswerFilter,
) ([]domain.IncidentAnswer, error) {
	if strings.TrimSpace(filter.WorkspaceID) == "" ||
		strings.TrimSpace(filter.ProjectID) == "" ||
		strings.TrimSpace(filter.IncidentID) == "" {
		return nil, errors.New("incident answer workspace, project, and incident are required")
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, incident_id, question, answer, provider, model,
       retrieval_mode, evidence_json, observation_ids_json, created_at
FROM incident_answers
WHERE workspace_id = ? AND project_id = ? AND incident_id = ?
ORDER BY created_at, id`,
		filter.WorkspaceID,
		filter.ProjectID,
		filter.IncidentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var answers []domain.IncidentAnswer
	for rows.Next() {
		var answer domain.IncidentAnswer
		var evidence string
		var observationIDs string
		var createdAt string
		if err := rows.Scan(
			&answer.ID,
			&answer.WorkspaceID,
			&answer.ProjectID,
			&answer.IncidentID,
			&answer.Question,
			&answer.Answer,
			&answer.Provider,
			&answer.Model,
			&answer.RetrievalMode,
			&evidence,
			&observationIDs,
			&createdAt,
		); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(evidence), &answer.Evidence); err != nil {
			return nil, fmt.Errorf("decode incident answer %q evidence: %w", answer.ID, err)
		}
		if err := json.Unmarshal([]byte(observationIDs), &answer.ObservationIDs); err != nil {
			return nil, fmt.Errorf("decode incident answer %q observation IDs: %w", answer.ID, err)
		}
		answer.CreatedAt, err = parseTime(createdAt)
		if err != nil {
			return nil, fmt.Errorf("decode incident answer %q creation time: %w", answer.ID, err)
		}
		answers = append(answers, answer)
	}
	return answers, rows.Err()
}

func validateIncidentAnswer(answer domain.IncidentAnswer) error {
	if strings.TrimSpace(answer.ID) == "" ||
		strings.TrimSpace(answer.WorkspaceID) == "" ||
		strings.TrimSpace(answer.ProjectID) == "" ||
		strings.TrimSpace(answer.IncidentID) == "" ||
		strings.TrimSpace(answer.Question) == "" ||
		strings.TrimSpace(answer.Answer) == "" ||
		strings.TrimSpace(answer.Provider) == "" ||
		strings.TrimSpace(answer.Model) == "" ||
		strings.TrimSpace(answer.RetrievalMode) == "" {
		return errors.New(
			"incident answer ID, scope, incident, question, answer, provider, model, and retrieval mode are required",
		)
	}
	if answer.CreatedAt.IsZero() {
		return errors.New("incident answer creation time is required")
	}
	if len(answer.Evidence) == 0 {
		return errors.New("incident answer requires at least one evidence reference")
	}
	for _, reference := range answer.Evidence {
		if strings.TrimSpace(reference.EvidenceID) == "" {
			return errors.New("incident answer evidence IDs are required")
		}
		if reference.Kind != domain.EvidenceKindDocument && !reference.Kind.Valid() {
			return fmt.Errorf(
				"incident answer evidence %q has invalid kind %q",
				reference.EvidenceID,
				reference.Kind,
			)
		}
	}
	return nil
}

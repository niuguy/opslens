package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/niuguy/opslens/internal/domain"
)

func (s *Store) RemediationIssue(
	ctx context.Context,
	workspaceID string,
	projectID string,
	id string,
) (domain.RemediationIssue, bool, error) {
	if strings.TrimSpace(workspaceID) == "" ||
		strings.TrimSpace(projectID) == "" ||
		strings.TrimSpace(id) == "" {
		return domain.RemediationIssue{}, false,
			errors.New("workspace, project, and remediation issue ID are required")
	}
	issue, err := scanRemediationIssue(s.db.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, kind, status, title, description,
       created_at, updated_at, closed_at
FROM remediation_issues
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		workspaceID,
		projectID,
		id,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RemediationIssue{}, false, nil
	}
	return issue, err == nil, err
}

func (s *Store) RemediationIssues(
	ctx context.Context,
	filter domain.RemediationIssueFilter,
) ([]domain.RemediationIssue, error) {
	if strings.TrimSpace(filter.WorkspaceID) == "" ||
		strings.TrimSpace(filter.ProjectID) == "" {
		return nil, errors.New("remediation issue workspace and project are required")
	}
	if filter.Kind != "" && !filter.Kind.Valid() {
		return nil, fmt.Errorf("invalid remediation issue kind %q", filter.Kind)
	}
	if filter.Status != "" && !filter.Status.Valid() {
		return nil, fmt.Errorf("invalid remediation issue status %q", filter.Status)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, kind, status, title, description,
       created_at, updated_at, closed_at
FROM remediation_issues
WHERE workspace_id = ? AND project_id = ?
  AND (? = '' OR kind = ?)
  AND (? = '' OR status = ?)
ORDER BY updated_at DESC, id`,
		filter.WorkspaceID,
		filter.ProjectID,
		string(filter.Kind),
		string(filter.Kind),
		string(filter.Status),
		string(filter.Status),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var issues []domain.RemediationIssue
	for rows.Next() {
		issue, err := scanRemediationIssue(rows)
		if err != nil {
			return nil, err
		}
		issues = append(issues, issue)
	}
	return issues, rows.Err()
}

func (s *Store) UpdateRemediationIssue(
	ctx context.Context,
	issue domain.RemediationIssue,
) error {
	if err := validateRemediationIssue(issue); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := scanRemediationIssue(tx.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, kind, status, title, description,
       created_at, updated_at, closed_at
FROM remediation_issues
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		issue.WorkspaceID,
		issue.ProjectID,
		issue.ID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("remediation issue %q was not found", issue.ID)
	}
	if err != nil {
		return err
	}
	if current.Status != domain.RemediationIssueStatusOpen {
		return fmt.Errorf("remediation issue %q is already %s", issue.ID, current.Status)
	}
	if !issue.CreatedAt.Equal(current.CreatedAt) {
		return errors.New("remediation issue creation time cannot be changed")
	}
	if issue.UpdatedAt.Before(current.UpdatedAt) {
		return errors.New("remediation issue update time cannot move backwards")
	}
	var closedAt any
	if issue.ClosedAt != nil {
		closedAt = formatTime(*issue.ClosedAt)
	}
	result, err := tx.ExecContext(ctx, `
UPDATE remediation_issues
SET kind = ?, status = ?, title = ?, description = ?, updated_at = ?, closed_at = ?
WHERE workspace_id = ? AND project_id = ? AND id = ? AND status = ?`,
		issue.Kind,
		issue.Status,
		issue.Title,
		issue.Description,
		formatTime(issue.UpdatedAt),
		closedAt,
		issue.WorkspaceID,
		issue.ProjectID,
		issue.ID,
		domain.RemediationIssueStatusOpen,
	)
	if err != nil {
		return fmt.Errorf("update remediation issue %q: %w", issue.ID, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("remediation issue %q is no longer open", issue.ID)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE investigation_outcomes
SET issue_kind = ?
WHERE workspace_id = ? AND project_id = ? AND kind = ? AND outcome_id = ?`,
		issue.Kind,
		issue.WorkspaceID,
		issue.ProjectID,
		domain.InvestigationOutcomeRemediationIssue,
		issue.ID,
	); err != nil {
		return fmt.Errorf(
			"refresh investigation links for remediation issue %q: %w",
			issue.ID,
			err,
		)
	}
	return tx.Commit()
}

func (s *Store) ResolveInvestigationSession(
	ctx context.Context,
	resolution domain.InvestigationResolution,
) error {
	if strings.TrimSpace(resolution.WorkspaceID) == "" ||
		strings.TrimSpace(resolution.ProjectID) == "" ||
		strings.TrimSpace(resolution.SessionID) == "" ||
		resolution.CompletedAt.IsZero() {
		return errors.New(
			"investigation resolution scope, session, and completion time are required",
		)
	}
	if resolution.Incident != nil && strings.TrimSpace(resolution.ExistingIncidentID) != "" {
		return errors.New("resolution cannot create and attach an incident at the same time")
	}
	if resolution.Incident != nil {
		if err := validateIncident(*resolution.Incident); err != nil {
			return err
		}
		if resolution.Incident.WorkspaceID != resolution.WorkspaceID ||
			resolution.Incident.ProjectID != resolution.ProjectID {
			return errors.New("resolved incident must use the investigation scope")
		}
	}
	if resolution.Issue != nil {
		if err := validateRemediationIssue(*resolution.Issue); err != nil {
			return err
		}
		if resolution.Issue.WorkspaceID != resolution.WorkspaceID ||
			resolution.Issue.ProjectID != resolution.ProjectID {
			return errors.New("resolved remediation issue must use the investigation scope")
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	session, err := scanInvestigationSession(tx.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, incident_id, status, title, provider, model,
       created_at, updated_at, completed_at
FROM investigation_sessions
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		resolution.WorkspaceID,
		resolution.ProjectID,
		resolution.SessionID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("investigation session %q was not found", resolution.SessionID)
	}
	if err != nil {
		return err
	}
	if session.Status != domain.InvestigationSessionActive {
		return fmt.Errorf("investigation session %q is not active", session.ID)
	}
	if resolution.CompletedAt.Before(session.UpdatedAt) {
		return errors.New("resolution time cannot precede the session update time")
	}
	incidentID := strings.TrimSpace(resolution.ExistingIncidentID)
	if resolution.Incident != nil {
		incidentID = resolution.Incident.ID
	}
	if session.IncidentID != "" &&
		incidentID != "" &&
		session.IncidentID != incidentID {
		return fmt.Errorf(
			"investigation session %q is already linked to incident %q",
			session.ID,
			session.IncidentID,
		)
	}
	if incidentID != "" && resolution.Incident == nil {
		incident, err := scanIncident(tx.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, status, severity, title, summary,
       affected_services_json, started_at, updated_at, status_changed_at, closed_at
FROM incident_records
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
			resolution.WorkspaceID,
			resolution.ProjectID,
			incidentID,
		))
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("incident %q was not found", incidentID)
		}
		if err != nil {
			return err
		}
		if !incident.Status.Active() {
			return fmt.Errorf(
				"incident %q is %s; investigations can only attach to active incidents",
				incident.ID,
				incident.Status,
			)
		}
	}
	if resolution.Incident != nil {
		incident := resolution.Incident
		if _, err := tx.ExecContext(ctx, `
INSERT INTO incident_records(
  workspace_id, project_id, id, status, title, summary, started_at, updated_at,
  status_changed_at, closed_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			incident.WorkspaceID,
			incident.ProjectID,
			incident.ID,
			incident.Status,
			incident.Title,
			incident.Summary,
			formatTime(incident.StartedAt),
			formatTime(incident.UpdatedAt),
			formatTime(incident.StatusChangedAt),
		); err != nil {
			return fmt.Errorf("create resolved incident %q: %w", incident.ID, err)
		}
		if err := appendIncidentEventTx(
			ctx,
			tx,
			incident.WorkspaceID,
			incident.ProjectID,
			incident.ID,
			domain.IncidentEventCreated,
			incident,
			incident.StartedAt,
		); err != nil {
			return err
		}
		if err := putResolutionOutcome(
			ctx,
			tx,
			domain.InvestigationOutcome{
				WorkspaceID: resolution.WorkspaceID,
				ProjectID:   resolution.ProjectID,
				SessionID:   resolution.SessionID,
				Kind:        domain.InvestigationOutcomeIncident,
				OutcomeID:   incident.ID,
				CreatedAt:   resolution.CompletedAt,
			},
		); err != nil {
			return err
		}
	}
	if strings.TrimSpace(resolution.ExistingIncidentID) != "" {
		if err := putResolutionOutcome(
			ctx,
			tx,
			domain.InvestigationOutcome{
				WorkspaceID: resolution.WorkspaceID,
				ProjectID:   resolution.ProjectID,
				SessionID:   resolution.SessionID,
				Kind:        domain.InvestigationOutcomeIncident,
				OutcomeID:   resolution.ExistingIncidentID,
				CreatedAt:   resolution.CompletedAt,
			},
		); err != nil {
			return err
		}
	}
	if resolution.Issue != nil {
		issue := resolution.Issue
		if _, err := tx.ExecContext(ctx, `
INSERT INTO remediation_issues(
  workspace_id, project_id, id, kind, status, title, description,
  created_at, updated_at, closed_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			issue.WorkspaceID,
			issue.ProjectID,
			issue.ID,
			issue.Kind,
			issue.Status,
			issue.Title,
			issue.Description,
			formatTime(issue.CreatedAt),
			formatTime(issue.UpdatedAt),
		); err != nil {
			return fmt.Errorf("create resolved remediation issue %q: %w", issue.ID, err)
		}
		if err := putResolutionOutcome(
			ctx,
			tx,
			domain.InvestigationOutcome{
				WorkspaceID:    resolution.WorkspaceID,
				ProjectID:      resolution.ProjectID,
				SessionID:      resolution.SessionID,
				Kind:           domain.InvestigationOutcomeRemediationIssue,
				OutcomeID:      issue.ID,
				IssueKind:      string(issue.Kind),
				TargetProvider: "local",
				CreatedAt:      resolution.CompletedAt,
			},
		); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, `
UPDATE investigation_sessions
SET incident_id = CASE WHEN ? = '' THEN incident_id ELSE ? END,
    status = ?, updated_at = ?, completed_at = ?
WHERE workspace_id = ? AND project_id = ? AND id = ? AND status = ?`,
		incidentID,
		incidentID,
		domain.InvestigationSessionCompleted,
		formatTime(resolution.CompletedAt),
		formatTime(resolution.CompletedAt),
		resolution.WorkspaceID,
		resolution.ProjectID,
		resolution.SessionID,
		domain.InvestigationSessionActive,
	)
	if err != nil {
		return fmt.Errorf("complete investigation session %q: %w", resolution.SessionID, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("investigation session %q is no longer active", resolution.SessionID)
	}
	return tx.Commit()
}

func putResolutionOutcome(
	ctx context.Context,
	tx *sql.Tx,
	outcome domain.InvestigationOutcome,
) error {
	if err := validateInvestigationOutcome(outcome); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO investigation_outcomes(
  workspace_id, project_id, session_id, kind, outcome_id, issue_kind,
  target_provider, external_id, url, created_at
) VALUES(?, ?, ?, ?, ?, ?, ?, '', '', ?)`,
		outcome.WorkspaceID,
		outcome.ProjectID,
		outcome.SessionID,
		outcome.Kind,
		outcome.OutcomeID,
		outcome.IssueKind,
		outcome.TargetProvider,
		formatTime(outcome.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("link investigation outcome %q: %w", outcome.OutcomeID, err)
	}
	return nil
}

func validateRemediationIssue(issue domain.RemediationIssue) error {
	if strings.TrimSpace(issue.WorkspaceID) == "" ||
		strings.TrimSpace(issue.ProjectID) == "" ||
		strings.TrimSpace(issue.ID) == "" ||
		!issue.Kind.Valid() ||
		!issue.Status.Valid() ||
		strings.TrimSpace(issue.Title) == "" ||
		issue.CreatedAt.IsZero() ||
		issue.UpdatedAt.IsZero() {
		return errors.New(
			"remediation issue scope, ID, kind, status, title, and times are required",
		)
	}
	if issue.UpdatedAt.Before(issue.CreatedAt) {
		return errors.New("remediation issue update time cannot precede creation time")
	}
	if issue.Status == domain.RemediationIssueStatusClosed && issue.ClosedAt == nil {
		return errors.New("closed remediation issue requires a close time")
	}
	if issue.Status == domain.RemediationIssueStatusOpen && issue.ClosedAt != nil {
		return errors.New("open remediation issue cannot have a close time")
	}
	if issue.ClosedAt != nil && issue.ClosedAt.Before(issue.CreatedAt) {
		return errors.New("remediation issue close time cannot precede creation time")
	}
	if issue.ClosedAt != nil && issue.UpdatedAt.Before(*issue.ClosedAt) {
		return errors.New("remediation issue update time cannot precede close time")
	}
	return nil
}

func scanRemediationIssue(row scanner) (domain.RemediationIssue, error) {
	var issue domain.RemediationIssue
	var kind, status, createdAt, updatedAt string
	var closedAt sql.NullString
	if err := row.Scan(
		&issue.ID,
		&issue.WorkspaceID,
		&issue.ProjectID,
		&kind,
		&status,
		&issue.Title,
		&issue.Description,
		&createdAt,
		&updatedAt,
		&closedAt,
	); err != nil {
		return domain.RemediationIssue{}, err
	}
	issue.Kind = domain.RemediationIssueKind(kind)
	issue.Status = domain.RemediationIssueStatus(status)
	var err error
	issue.CreatedAt, err = parseTime(createdAt)
	if err != nil {
		return domain.RemediationIssue{}, fmt.Errorf(
			"decode remediation issue %q creation time: %w",
			issue.ID,
			err,
		)
	}
	issue.UpdatedAt, err = parseTime(updatedAt)
	if err != nil {
		return domain.RemediationIssue{}, fmt.Errorf(
			"decode remediation issue %q update time: %w",
			issue.ID,
			err,
		)
	}
	if closedAt.Valid {
		value, err := parseTime(closedAt.String)
		if err != nil {
			return domain.RemediationIssue{}, fmt.Errorf(
				"decode remediation issue %q close time: %w",
				issue.ID,
				err,
			)
		}
		issue.ClosedAt = &value
	}
	return issue, nil
}

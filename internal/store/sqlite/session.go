package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/niuguy/opslens/internal/domain"
)

func (s *Store) CreateInvestigationSession(
	ctx context.Context,
	session domain.InvestigationSession,
) error {
	if err := validateInvestigationSession(session); err != nil {
		return err
	}
	var completedAt any
	if session.CompletedAt != nil {
		completedAt = formatTime(*session.CompletedAt)
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO investigation_sessions(
  workspace_id, project_id, id, incident_id, status, title, provider, model,
  created_at, updated_at, completed_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		session.WorkspaceID, session.ProjectID, session.ID, session.IncidentID, session.Status,
		session.Title, session.Provider, session.Model, formatTime(session.CreatedAt),
		formatTime(session.UpdatedAt), completedAt,
	)
	if err != nil {
		return fmt.Errorf("create investigation session %q: %w", session.ID, err)
	}
	return nil
}

func (s *Store) StartInvestigationSession(
	ctx context.Context,
	session domain.InvestigationSession,
	message domain.InvestigationMessage,
) error {
	if err := validateInvestigationSession(session); err != nil {
		return err
	}
	if err := validateInvestigationMessage(message); err != nil {
		return err
	}
	if message.WorkspaceID != session.WorkspaceID ||
		message.ProjectID != session.ProjectID ||
		message.SessionID != session.ID ||
		message.Sequence != 0 ||
		message.Role != domain.SessionMessageUser {
		return errors.New(
			"initial message must be user sequence zero in the investigation session scope",
		)
	}
	content, err := json.Marshal(message.Content)
	if err != nil {
		return fmt.Errorf("encode initial investigation message: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO investigation_sessions(
  workspace_id, project_id, id, incident_id, status, title, provider, model,
  created_at, updated_at, completed_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
		session.WorkspaceID, session.ProjectID, session.ID, session.IncidentID, session.Status,
		session.Title, session.Provider, session.Model, formatTime(session.CreatedAt),
		formatTime(session.UpdatedAt),
	); err != nil {
		return fmt.Errorf("create investigation session %q: %w", session.ID, err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO investigation_messages(
  workspace_id, project_id, id, session_id, sequence, role, content_json, created_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		message.WorkspaceID, message.ProjectID, message.ID, message.SessionID,
		message.Sequence, message.Role, string(content), formatTime(message.CreatedAt),
	); err != nil {
		return fmt.Errorf("put initial investigation message %q: %w", message.ID, err)
	}
	return tx.Commit()
}

func (s *Store) UpdateInvestigationSession(
	ctx context.Context,
	session domain.InvestigationSession,
) error {
	if err := validateInvestigationSession(session); err != nil {
		return err
	}
	var completedAt any
	if session.CompletedAt != nil {
		completedAt = formatTime(*session.CompletedAt)
	}
	result, err := s.db.ExecContext(ctx, `
UPDATE investigation_sessions
SET incident_id = ?, status = ?, title = ?, provider = ?, model = ?,
    updated_at = ?, completed_at = ?
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		session.IncidentID, session.Status, session.Title, session.Provider, session.Model,
		formatTime(session.UpdatedAt), completedAt, session.WorkspaceID,
		session.ProjectID, session.ID,
	)
	if err != nil {
		return fmt.Errorf("update investigation session %q: %w", session.ID, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return fmt.Errorf("investigation session %q was not found", session.ID)
	}
	return nil
}

func (s *Store) InvestigationSession(
	ctx context.Context,
	workspaceID string,
	projectID string,
	id string,
) (domain.InvestigationSession, bool, error) {
	if err := validateSessionScope(workspaceID, projectID, id); err != nil {
		return domain.InvestigationSession{}, false, err
	}
	row := s.db.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, incident_id, status, title, provider, model,
       created_at, updated_at, completed_at
FROM investigation_sessions
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		workspaceID, projectID, id,
	)
	session, err := scanInvestigationSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.InvestigationSession{}, false, nil
	}
	return session, err == nil, err
}

func (s *Store) InvestigationSessions(
	ctx context.Context,
	filter domain.InvestigationSessionFilter,
) ([]domain.InvestigationSession, error) {
	if strings.TrimSpace(filter.WorkspaceID) == "" ||
		strings.TrimSpace(filter.ProjectID) == "" {
		return nil, errors.New("investigation session workspace and project are required")
	}
	if filter.Status != "" && !filter.Status.Valid() {
		return nil, fmt.Errorf("invalid investigation session status %q", filter.Status)
	}
	if filter.Limit < 0 || filter.Limit > 1000 {
		return nil, errors.New("investigation session limit must be between 0 and 1000")
	}
	limit := filter.Limit
	if limit == 0 {
		limit = 1000
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, incident_id, status, title, provider, model,
       created_at, updated_at, completed_at
FROM investigation_sessions
WHERE workspace_id = ? AND project_id = ?
  AND (? = '' OR incident_id = ?)
  AND (? = '' OR status = ?)
ORDER BY updated_at DESC, created_at DESC, id
LIMIT ?`,
		filter.WorkspaceID,
		filter.ProjectID,
		filter.IncidentID,
		filter.IncidentID,
		filter.Status,
		filter.Status,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []domain.InvestigationSession
	for rows.Next() {
		session, err := scanInvestigationSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func (s *Store) PutInvestigationMessage(
	ctx context.Context,
	message domain.InvestigationMessage,
) error {
	if err := validateInvestigationMessage(message); err != nil {
		return err
	}
	if err := s.requireInvestigationSession(
		ctx,
		message.WorkspaceID,
		message.ProjectID,
		message.SessionID,
	); err != nil {
		return err
	}
	content, err := json.Marshal(message.Content)
	if err != nil {
		return fmt.Errorf("encode investigation message content: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO investigation_messages(
  workspace_id, project_id, id, session_id, sequence, role, content_json, created_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		message.WorkspaceID, message.ProjectID, message.ID, message.SessionID,
		message.Sequence, message.Role, string(content), formatTime(message.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("put investigation message %q: %w", message.ID, err)
	}
	return nil
}

func (s *Store) AppendInvestigationUserMessage(
	ctx context.Context,
	message domain.InvestigationMessage,
) (domain.InvestigationSession, domain.InvestigationMessage, error) {
	if err := validateInvestigationMessage(message); err != nil {
		return domain.InvestigationSession{}, domain.InvestigationMessage{}, err
	}
	if message.Role != domain.SessionMessageUser {
		return domain.InvestigationSession{}, domain.InvestigationMessage{},
			errors.New("only user messages can be appended through the follow-up path")
	}
	content, err := json.Marshal(message.Content)
	if err != nil {
		return domain.InvestigationSession{}, domain.InvestigationMessage{},
			fmt.Errorf("encode investigation user message content: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.InvestigationSession{}, domain.InvestigationMessage{}, err
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, incident_id, status, title, provider, model,
       created_at, updated_at, completed_at
FROM investigation_sessions
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		message.WorkspaceID,
		message.ProjectID,
		message.SessionID,
	)
	session, err := scanInvestigationSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.InvestigationSession{}, domain.InvestigationMessage{},
			fmt.Errorf("investigation session %q was not found", message.SessionID)
	}
	if err != nil {
		return domain.InvestigationSession{}, domain.InvestigationMessage{}, err
	}
	if session.Status != domain.InvestigationSessionActive {
		return domain.InvestigationSession{}, domain.InvestigationMessage{},
			fmt.Errorf("investigation session %q is not active", message.SessionID)
	}
	if message.CreatedAt.Before(session.UpdatedAt) {
		return domain.InvestigationSession{}, domain.InvestigationMessage{},
			errors.New("follow-up message time cannot precede the session update time")
	}
	row = tx.QueryRowContext(ctx, `
INSERT INTO investigation_messages(
  workspace_id, project_id, id, session_id, sequence, role, content_json, created_at
)
SELECT ?, ?, ?, ?, COALESCE(MAX(sequence), -1) + 1, ?, ?, ?
FROM investigation_messages
WHERE workspace_id = ? AND project_id = ? AND session_id = ?
RETURNING sequence`,
		message.WorkspaceID,
		message.ProjectID,
		message.ID,
		message.SessionID,
		message.Role,
		string(content),
		formatTime(message.CreatedAt),
		message.WorkspaceID,
		message.ProjectID,
		message.SessionID,
	)
	if err := row.Scan(&message.Sequence); err != nil {
		return domain.InvestigationSession{}, domain.InvestigationMessage{},
			fmt.Errorf("append investigation user message %q: %w", message.ID, err)
	}
	result, err := tx.ExecContext(ctx, `
UPDATE investigation_sessions
SET updated_at = ?
WHERE workspace_id = ? AND project_id = ? AND id = ? AND status = ?`,
		formatTime(message.CreatedAt),
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
		domain.InvestigationSessionActive,
	)
	if err != nil {
		return domain.InvestigationSession{}, domain.InvestigationMessage{},
			fmt.Errorf("refresh investigation session %q: %w", session.ID, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return domain.InvestigationSession{}, domain.InvestigationMessage{}, err
	}
	if changed != 1 {
		return domain.InvestigationSession{}, domain.InvestigationMessage{},
			fmt.Errorf("investigation session %q is no longer active", session.ID)
	}
	if err := tx.Commit(); err != nil {
		return domain.InvestigationSession{}, domain.InvestigationMessage{}, err
	}
	session.UpdatedAt = message.CreatedAt
	return session, message, nil
}

func (s *Store) InvestigationMessages(
	ctx context.Context,
	workspaceID string,
	projectID string,
	sessionID string,
) ([]domain.InvestigationMessage, error) {
	if err := validateSessionScope(workspaceID, projectID, sessionID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, session_id, sequence, role, content_json, created_at
FROM investigation_messages
WHERE workspace_id = ? AND project_id = ? AND session_id = ?
ORDER BY sequence, id`,
		workspaceID, projectID, sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var messages []domain.InvestigationMessage
	for rows.Next() {
		var message domain.InvestigationMessage
		var role, content, createdAt string
		if err := rows.Scan(
			&message.ID, &message.WorkspaceID, &message.ProjectID,
			&message.SessionID, &message.Sequence, &role, &content, &createdAt,
		); err != nil {
			return nil, err
		}
		message.Role = domain.SessionMessageRole(role)
		if err := json.Unmarshal([]byte(content), &message.Content); err != nil {
			return nil, fmt.Errorf("decode investigation message %q: %w", message.ID, err)
		}
		message.CreatedAt, err = parseTime(createdAt)
		if err != nil {
			return nil, fmt.Errorf("decode investigation message %q time: %w", message.ID, err)
		}
		messages = append(messages, message)
	}
	return messages, rows.Err()
}

func (s *Store) PutInvestigationToolExecution(
	ctx context.Context,
	execution domain.InvestigationToolExecution,
) error {
	if err := validateInvestigationToolExecution(execution); err != nil {
		return err
	}
	if err := s.requireInvestigationSession(
		ctx,
		execution.WorkspaceID,
		execution.ProjectID,
		execution.SessionID,
	); err != nil {
		return err
	}
	var result any
	if len(execution.Result) > 0 {
		result = string(execution.Result)
	}
	var completedAt any
	if execution.CompletedAt != nil {
		completedAt = formatTime(*execution.CompletedAt)
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO investigation_tool_executions(
  workspace_id, project_id, id, session_id, run_id, tool_call_id, tool_name,
  side_effect, authorization, status, arguments_json, result_json, error,
  started_at, completed_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(workspace_id, project_id, id) DO UPDATE SET
  authorization = excluded.authorization,
  status = excluded.status,
  result_json = excluded.result_json,
  error = excluded.error,
  completed_at = excluded.completed_at`,
		execution.WorkspaceID, execution.ProjectID, execution.ID, execution.SessionID,
		execution.RunID,
		execution.ToolCallID, execution.ToolName, execution.SideEffect,
		execution.Authorization, execution.Status, string(execution.Arguments), result,
		execution.Error, formatTime(execution.StartedAt), completedAt,
	)
	if err != nil {
		return fmt.Errorf("put investigation tool execution %q: %w", execution.ID, err)
	}
	return nil
}

func (s *Store) InvestigationToolExecutions(
	ctx context.Context,
	workspaceID string,
	projectID string,
	sessionID string,
) ([]domain.InvestigationToolExecution, error) {
	if err := validateSessionScope(workspaceID, projectID, sessionID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, session_id, run_id, tool_call_id, tool_name,
       side_effect, authorization, status, arguments_json, result_json, error,
       started_at, completed_at
FROM investigation_tool_executions
WHERE workspace_id = ? AND project_id = ? AND session_id = ?
ORDER BY started_at, id`,
		workspaceID, projectID, sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanInvestigationToolExecutions(rows)
}

func (s *Store) InvestigationToolExecutionsForRun(
	ctx context.Context,
	workspaceID string,
	projectID string,
	sessionID string,
	runID string,
) ([]domain.InvestigationToolExecution, error) {
	if err := validateSessionScope(workspaceID, projectID, sessionID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(runID) == "" {
		return nil, errors.New("investigation run ID is required")
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, session_id, run_id, tool_call_id, tool_name,
       side_effect, authorization, status, arguments_json, result_json, error,
       started_at, completed_at
FROM investigation_tool_executions
WHERE workspace_id = ? AND project_id = ? AND session_id = ? AND run_id = ?
ORDER BY started_at, id`,
		workspaceID, projectID, sessionID, runID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanInvestigationToolExecutions(rows)
}

func scanInvestigationToolExecutions(
	rows *sql.Rows,
) ([]domain.InvestigationToolExecution, error) {
	var executions []domain.InvestigationToolExecution
	for rows.Next() {
		var execution domain.InvestigationToolExecution
		var sideEffect, authorization, status, arguments, startedAt string
		var result, completedAt sql.NullString
		if err := rows.Scan(
			&execution.ID, &execution.WorkspaceID, &execution.ProjectID,
			&execution.SessionID, &execution.RunID, &execution.ToolCallID,
			&execution.ToolName,
			&sideEffect, &authorization, &status, &arguments, &result,
			&execution.Error, &startedAt, &completedAt,
		); err != nil {
			return nil, err
		}
		execution.SideEffect = domain.ToolSideEffect(sideEffect)
		execution.Authorization = domain.ToolAuthorization(authorization)
		execution.Status = domain.ToolExecutionStatus(status)
		execution.Arguments = json.RawMessage(arguments)
		if result.Valid {
			execution.Result = json.RawMessage(result.String)
		}
		var err error
		execution.StartedAt, err = parseTime(startedAt)
		if err != nil {
			return nil, fmt.Errorf("decode tool execution %q start: %w", execution.ID, err)
		}
		if completedAt.Valid {
			value, err := parseTime(completedAt.String)
			if err != nil {
				return nil, fmt.Errorf("decode tool execution %q completion: %w", execution.ID, err)
			}
			execution.CompletedAt = &value
		}
		executions = append(executions, execution)
	}
	return executions, rows.Err()
}

func (s *Store) PutInvestigationOutcome(
	ctx context.Context,
	outcome domain.InvestigationOutcome,
) error {
	if err := validateInvestigationOutcome(outcome); err != nil {
		return err
	}
	if err := s.requireInvestigationSession(
		ctx,
		outcome.WorkspaceID,
		outcome.ProjectID,
		outcome.SessionID,
	); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO investigation_outcomes(
  workspace_id, project_id, session_id, kind, outcome_id, issue_kind,
  target_provider, external_id, url, created_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		outcome.WorkspaceID, outcome.ProjectID, outcome.SessionID, outcome.Kind,
		outcome.OutcomeID, outcome.IssueKind, outcome.TargetProvider,
		outcome.ExternalID, outcome.URL, formatTime(outcome.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("put investigation outcome %q: %w", outcome.OutcomeID, err)
	}
	return nil
}

func (s *Store) InvestigationOutcomes(
	ctx context.Context,
	workspaceID string,
	projectID string,
	sessionID string,
) ([]domain.InvestigationOutcome, error) {
	if err := validateSessionScope(workspaceID, projectID, sessionID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT workspace_id, project_id, session_id, kind, outcome_id, issue_kind,
       target_provider, external_id, url, created_at
FROM investigation_outcomes
WHERE workspace_id = ? AND project_id = ? AND session_id = ?
ORDER BY created_at, kind, outcome_id`,
		workspaceID, projectID, sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var outcomes []domain.InvestigationOutcome
	for rows.Next() {
		var outcome domain.InvestigationOutcome
		var kind, createdAt string
		if err := rows.Scan(
			&outcome.WorkspaceID, &outcome.ProjectID, &outcome.SessionID,
			&kind, &outcome.OutcomeID, &outcome.IssueKind,
			&outcome.TargetProvider, &outcome.ExternalID, &outcome.URL, &createdAt,
		); err != nil {
			return nil, err
		}
		outcome.Kind = domain.InvestigationOutcomeKind(kind)
		outcome.CreatedAt, err = parseTime(createdAt)
		if err != nil {
			return nil, fmt.Errorf("decode investigation outcome time: %w", err)
		}
		outcomes = append(outcomes, outcome)
	}
	return outcomes, rows.Err()
}

func (s *Store) InvestigationSessionsForOutcome(
	ctx context.Context,
	workspaceID string,
	projectID string,
	kind domain.InvestigationOutcomeKind,
	outcomeID string,
) ([]domain.InvestigationSession, error) {
	if strings.TrimSpace(workspaceID) == "" ||
		strings.TrimSpace(projectID) == "" ||
		!kind.Valid() ||
		strings.TrimSpace(outcomeID) == "" {
		return nil, errors.New(
			"workspace, project, valid outcome kind, and outcome ID are required",
		)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT s.id, s.workspace_id, s.project_id, s.incident_id, s.status, s.title,
       s.provider, s.model, s.created_at, s.updated_at, s.completed_at
FROM investigation_sessions AS s
JOIN investigation_outcomes AS o
  ON o.workspace_id = s.workspace_id
 AND o.project_id = s.project_id
 AND o.session_id = s.id
WHERE o.workspace_id = ? AND o.project_id = ? AND o.kind = ? AND o.outcome_id = ?
ORDER BY s.updated_at DESC, s.created_at DESC, s.id`,
		workspaceID,
		projectID,
		kind,
		outcomeID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []domain.InvestigationSession
	for rows.Next() {
		session, err := scanInvestigationSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func (s *Store) requireInvestigationSession(
	ctx context.Context,
	workspaceID string,
	projectID string,
	sessionID string,
) error {
	_, found, err := s.InvestigationSession(ctx, workspaceID, projectID, sessionID)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("investigation session %q was not found", sessionID)
	}
	return nil
}

func scanInvestigationSession(row scanner) (domain.InvestigationSession, error) {
	var session domain.InvestigationSession
	var status, createdAt, updatedAt string
	var completedAt sql.NullString
	if err := row.Scan(
		&session.ID, &session.WorkspaceID, &session.ProjectID, &session.IncidentID, &status,
		&session.Title, &session.Provider, &session.Model,
		&createdAt, &updatedAt, &completedAt,
	); err != nil {
		return domain.InvestigationSession{}, err
	}
	session.Status = domain.InvestigationSessionStatus(status)
	var err error
	session.CreatedAt, err = parseTime(createdAt)
	if err != nil {
		return domain.InvestigationSession{}, fmt.Errorf("decode session creation: %w", err)
	}
	session.UpdatedAt, err = parseTime(updatedAt)
	if err != nil {
		return domain.InvestigationSession{}, fmt.Errorf("decode session update: %w", err)
	}
	if completedAt.Valid {
		value, err := parseTime(completedAt.String)
		if err != nil {
			return domain.InvestigationSession{}, fmt.Errorf("decode session completion: %w", err)
		}
		session.CompletedAt = &value
	}
	return session, nil
}

func validateInvestigationSession(session domain.InvestigationSession) error {
	if err := validateSessionScope(session.WorkspaceID, session.ProjectID, session.ID); err != nil {
		return err
	}
	if !session.Status.Valid() ||
		strings.TrimSpace(session.Provider) == "" ||
		strings.TrimSpace(session.Model) == "" ||
		session.CreatedAt.IsZero() ||
		session.UpdatedAt.IsZero() {
		return errors.New("session status, provider, model, creation, and update times are required")
	}
	if session.UpdatedAt.Before(session.CreatedAt) {
		return errors.New("session update time cannot precede creation time")
	}
	if session.Status == domain.InvestigationSessionCompleted && session.CompletedAt == nil {
		return errors.New("completed session requires a completion time")
	}
	if session.Status == domain.InvestigationSessionActive && session.CompletedAt != nil {
		return errors.New("active session cannot have a completion time")
	}
	if session.CompletedAt != nil && session.CompletedAt.Before(session.CreatedAt) {
		return errors.New("session completion time cannot precede creation time")
	}
	return nil
}

func validateInvestigationMessage(message domain.InvestigationMessage) error {
	if err := validateSessionScope(message.WorkspaceID, message.ProjectID, message.SessionID); err != nil {
		return err
	}
	if strings.TrimSpace(message.ID) == "" ||
		message.Sequence < 0 ||
		!message.Role.Valid() ||
		len(message.Content) == 0 ||
		message.CreatedAt.IsZero() {
		return errors.New("message ID, non-negative sequence, role, content, and creation time are required")
	}
	for _, content := range message.Content {
		if !content.Type.Valid() {
			return fmt.Errorf("invalid session content type %q", content.Type)
		}
		switch content.Type {
		case domain.SessionContentText:
			if strings.TrimSpace(content.Text) == "" {
				return errors.New("text session content cannot be empty")
			}
		case domain.SessionContentToolCall:
			if strings.TrimSpace(content.ToolCallID) == "" ||
				strings.TrimSpace(content.ToolName) == "" ||
				!validJSON(content.Payload) {
				return errors.New("tool call content requires ID, name, and JSON payload")
			}
		case domain.SessionContentToolResult:
			if strings.TrimSpace(content.ToolCallID) == "" ||
				(len(content.Payload) == 0 && strings.TrimSpace(content.Error) == "") ||
				(len(content.Payload) > 0 && !validJSON(content.Payload)) {
				return errors.New("tool result content requires call ID and JSON output or error")
			}
		}
	}
	return nil
}

func validateInvestigationToolExecution(execution domain.InvestigationToolExecution) error {
	if err := validateSessionScope(execution.WorkspaceID, execution.ProjectID, execution.SessionID); err != nil {
		return err
	}
	if strings.TrimSpace(execution.ID) == "" ||
		strings.TrimSpace(execution.RunID) == "" ||
		strings.TrimSpace(execution.ToolCallID) == "" ||
		strings.TrimSpace(execution.ToolName) == "" ||
		!execution.SideEffect.Valid() ||
		!execution.Authorization.Valid() ||
		!execution.Status.Valid() ||
		!validJSON(execution.Arguments) ||
		(len(execution.Result) > 0 && !validJSON(execution.Result)) ||
		execution.StartedAt.IsZero() {
		return errors.New("valid tool identity, policy, status, JSON, and start time are required")
	}
	if execution.CompletedAt != nil && execution.CompletedAt.Before(execution.StartedAt) {
		return errors.New("tool completion time cannot precede start time")
	}
	return nil
}

func validateInvestigationOutcome(outcome domain.InvestigationOutcome) error {
	if err := validateSessionScope(outcome.WorkspaceID, outcome.ProjectID, outcome.SessionID); err != nil {
		return err
	}
	if !outcome.Kind.Valid() ||
		strings.TrimSpace(outcome.OutcomeID) == "" ||
		outcome.CreatedAt.IsZero() {
		return errors.New("outcome kind, ID, and creation time are required")
	}
	if outcome.Kind == domain.InvestigationOutcomeRemediationIssue &&
		strings.TrimSpace(outcome.IssueKind) == "" {
		return errors.New("remediation issue outcome requires an issue kind")
	}
	return nil
}

func validateSessionScope(workspaceID, projectID, sessionID string) error {
	if strings.TrimSpace(workspaceID) == "" ||
		strings.TrimSpace(projectID) == "" ||
		strings.TrimSpace(sessionID) == "" {
		return errors.New("workspace, project, and investigation session IDs are required")
	}
	return nil
}

func validJSON(value json.RawMessage) bool {
	return len(value) > 0 && json.Valid(value)
}

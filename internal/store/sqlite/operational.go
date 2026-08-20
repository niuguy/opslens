package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

const timestampLayout = "2006-01-02T15:04:05.999999999Z07:00"

func (s *Store) ReconcileCatalogSource(ctx context.Context, snapshot domain.CatalogSnapshot) error {
	if err := validateCatalogSnapshot(snapshot); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	scopeArgs := []any{snapshot.WorkspaceID, snapshot.ProjectID, snapshot.SourcePath}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM query_definitions
WHERE workspace_id = ? AND project_id = ? AND source_path = ?`, scopeArgs...); err != nil {
		return fmt.Errorf("delete prior query definitions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM signal_definitions
WHERE workspace_id = ? AND project_id = ? AND source_path = ?`, scopeArgs...); err != nil {
		return fmt.Errorf("delete prior signal definitions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM catalog_services
WHERE workspace_id = ? AND project_id = ? AND source_path = ?`, scopeArgs...); err != nil {
		return fmt.Errorf("delete prior services: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO catalog_sources(workspace_id, project_id, source_path, content_hash, reconciled_at)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(workspace_id, project_id, source_path) DO UPDATE SET
content_hash = excluded.content_hash,
reconciled_at = excluded.reconciled_at`,
		snapshot.WorkspaceID, snapshot.ProjectID, snapshot.SourcePath,
		snapshot.ContentHash, formatTime(snapshot.CapturedAt)); err != nil {
		return fmt.Errorf("upsert catalog source: %w", err)
	}

	for _, service := range snapshot.Services {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO catalog_services(
  workspace_id, project_id, id, service_key, namespace, name, display_name,
  source_path, start_line, end_line, content_hash, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			service.WorkspaceID, service.ProjectID, service.ID, service.Key,
			service.Namespace, service.Name, service.DisplayName, service.Source.Path,
			service.Source.StartLine, service.Source.EndLine, service.ContentHash,
			formatTime(service.UpdatedAt)); err != nil {
			return fmt.Errorf("insert service %q: %w", service.ID, err)
		}
	}

	for _, signal := range snapshot.Signals {
		attributeKeys, err := json.Marshal(signal.AttributeKeys)
		if err != nil {
			return fmt.Errorf("encode signal %q attributes: %w", signal.ID, err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO signal_definitions(
  workspace_id, project_id, id, service_key, kind, name, description, template,
  instrument, unit, severity, attribute_keys_json, schema_url, confidence,
  source_path, start_line, end_line, content_hash, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			signal.WorkspaceID, signal.ProjectID, signal.ID, signal.ServiceKey,
			string(signal.Kind), signal.Name, signal.Description, signal.Template,
			signal.Instrument, signal.Unit, signal.Severity, string(attributeKeys),
			signal.SchemaURL, signal.Confidence, signal.Source.Path,
			signal.Source.StartLine, signal.Source.EndLine, signal.ContentHash,
			formatTime(signal.UpdatedAt)); err != nil {
			return fmt.Errorf("insert signal definition %q: %w", signal.ID, err)
		}
	}
	for _, query := range snapshot.Queries {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO query_definitions(
  workspace_id, project_id, id, service_key, name, language, provider, purpose,
  query, description, source_path, start_line, end_line, content_hash, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			query.WorkspaceID, query.ProjectID, query.ID, query.ServiceKey,
			query.Name, string(query.Language), query.Provider, query.Purpose,
			query.Query, query.Description, query.Source.Path,
			query.Source.StartLine, query.Source.EndLine, query.ContentHash,
			formatTime(query.UpdatedAt)); err != nil {
			return fmt.Errorf("insert query definition %q: %w", query.ID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit catalog reconciliation: %w", err)
	}
	return nil
}

func (s *Store) QueryDefinitions(ctx context.Context, filter domain.QueryFilter) ([]domain.QueryDefinition, error) {
	if strings.TrimSpace(filter.WorkspaceID) == "" || strings.TrimSpace(filter.ProjectID) == "" {
		return nil, errors.New("query workspace and project are required")
	}
	if filter.Language != "" && !filter.Language.Valid() {
		return nil, fmt.Errorf("invalid query language %q", filter.Language)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, service_key, name, language, provider,
       purpose, query, description, source_path, start_line, end_line,
       content_hash, updated_at
FROM query_definitions
WHERE workspace_id = ? AND project_id = ?
  AND (? = '' OR service_key = ?)
  AND (? = '' OR language = ?)
ORDER BY service_key, language, name, source_path, start_line, id`,
		filter.WorkspaceID, filter.ProjectID,
		filter.ServiceKey, filter.ServiceKey,
		string(filter.Language), string(filter.Language))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var queries []domain.QueryDefinition
	for rows.Next() {
		var query domain.QueryDefinition
		var language, updatedAt string
		if err := rows.Scan(
			&query.ID, &query.WorkspaceID, &query.ProjectID, &query.ServiceKey,
			&query.Name, &language, &query.Provider, &query.Purpose, &query.Query,
			&query.Description, &query.Source.Path, &query.Source.StartLine,
			&query.Source.EndLine, &query.ContentHash, &updatedAt,
		); err != nil {
			return nil, err
		}
		query.Language = domain.QueryLanguage(language)
		query.UpdatedAt, err = parseTime(updatedAt)
		if err != nil {
			return nil, fmt.Errorf("decode query %q updated time: %w", query.ID, err)
		}
		queries = append(queries, query)
	}
	return queries, rows.Err()
}

func (s *Store) Services(ctx context.Context, filter domain.CatalogFilter) ([]domain.Service, error) {
	if err := validateCatalogFilter(filter); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, service_key, namespace, name, display_name,
       source_path, start_line, end_line, content_hash, updated_at
FROM catalog_services
WHERE workspace_id = ? AND project_id = ?
  AND (? = '' OR service_key = ?)
ORDER BY service_key, source_path, start_line, id`,
		filter.WorkspaceID, filter.ProjectID, filter.ServiceKey, filter.ServiceKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var services []domain.Service
	for rows.Next() {
		var service domain.Service
		var updatedAt string
		if err := rows.Scan(
			&service.ID, &service.WorkspaceID, &service.ProjectID, &service.Key,
			&service.Namespace, &service.Name, &service.DisplayName,
			&service.Source.Path, &service.Source.StartLine, &service.Source.EndLine,
			&service.ContentHash, &updatedAt,
		); err != nil {
			return nil, err
		}
		service.UpdatedAt, err = parseTime(updatedAt)
		if err != nil {
			return nil, fmt.Errorf("decode service %q updated time: %w", service.ID, err)
		}
		services = append(services, service)
	}
	return services, rows.Err()
}

func (s *Store) SignalDefinitions(ctx context.Context, filter domain.CatalogFilter) ([]domain.SignalDefinition, error) {
	if err := validateCatalogFilter(filter); err != nil {
		return nil, err
	}
	if filter.Kind != "" && !filter.Kind.Valid() {
		return nil, fmt.Errorf("invalid signal kind %q", filter.Kind)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, service_key, kind, name, description,
       template, instrument, unit, severity, attribute_keys_json, schema_url,
       confidence, source_path, start_line, end_line, content_hash, updated_at
FROM signal_definitions
WHERE workspace_id = ? AND project_id = ?
  AND (? = '' OR service_key = ?)
  AND (? = '' OR kind = ?)
ORDER BY service_key, kind, name, source_path, start_line, id`,
		filter.WorkspaceID, filter.ProjectID,
		filter.ServiceKey, filter.ServiceKey, string(filter.Kind), string(filter.Kind))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var signals []domain.SignalDefinition
	for rows.Next() {
		var signal domain.SignalDefinition
		var kind, attributeKeys, updatedAt string
		if err := rows.Scan(
			&signal.ID, &signal.WorkspaceID, &signal.ProjectID, &signal.ServiceKey,
			&kind, &signal.Name, &signal.Description, &signal.Template,
			&signal.Instrument, &signal.Unit, &signal.Severity, &attributeKeys,
			&signal.SchemaURL, &signal.Confidence, &signal.Source.Path,
			&signal.Source.StartLine, &signal.Source.EndLine, &signal.ContentHash,
			&updatedAt,
		); err != nil {
			return nil, err
		}
		signal.Kind = domain.SignalKind(kind)
		if err := json.Unmarshal([]byte(attributeKeys), &signal.AttributeKeys); err != nil {
			return nil, fmt.Errorf("decode signal %q attributes: %w", signal.ID, err)
		}
		signal.UpdatedAt, err = parseTime(updatedAt)
		if err != nil {
			return nil, fmt.Errorf("decode signal %q updated time: %w", signal.ID, err)
		}
		signals = append(signals, signal)
	}
	return signals, rows.Err()
}

func (s *Store) CreateIncident(ctx context.Context, incident domain.Incident) error {
	if err := validateIncident(incident); err != nil {
		return err
	}
	affectedServices, err := json.Marshal(incident.AffectedServices)
	if err != nil {
		return fmt.Errorf("encode incident affected services: %w", err)
	}
	var closedAt any
	if incident.ClosedAt != nil {
		closedAt = formatTime(*incident.ClosedAt)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
INSERT INTO incident_records(
  workspace_id, project_id, id, status, severity, title, summary,
  affected_services_json, started_at, updated_at, status_changed_at, closed_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		incident.WorkspaceID, incident.ProjectID, incident.ID,
		string(incident.Status), string(incident.Severity), incident.Title,
		incident.Summary, string(affectedServices),
		formatTime(incident.StartedAt), formatTime(incident.UpdatedAt),
		formatTime(incident.StatusChangedAt), closedAt)
	if err != nil {
		return fmt.Errorf("create incident %q: %w", incident.ID, err)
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
	return tx.Commit()
}

func (s *Store) UpdateIncident(
	ctx context.Context,
	incident domain.Incident,
) error {
	if err := validateIncident(incident); err != nil {
		return err
	}
	if !incident.Status.Mutable() {
		return errors.New("terminal incidents cannot be updated")
	}
	affectedServices, err := json.Marshal(incident.AffectedServices)
	if err != nil {
		return fmt.Errorf("encode incident affected services: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := scanIncident(tx.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, status, severity, title, summary,
       affected_services_json, started_at, updated_at, status_changed_at, closed_at
FROM incident_records
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		incident.WorkspaceID,
		incident.ProjectID,
		incident.ID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("incident %q was not found", incident.ID)
	}
	if err != nil {
		return err
	}
	if !current.Status.Mutable() {
		return fmt.Errorf("incident %q is %s", incident.ID, current.Status)
	}
	if incident.Status != current.Status || !incident.StatusChangedAt.Equal(current.StatusChangedAt) {
		return errors.New("incident status must be changed through a lifecycle transition")
	}
	if !incident.StartedAt.Equal(current.StartedAt) {
		return errors.New("incident start time cannot be changed")
	}
	if incident.UpdatedAt.Before(current.UpdatedAt) {
		return errors.New("incident update time cannot move backwards")
	}
	result, err := tx.ExecContext(ctx, `
UPDATE incident_records
SET severity = ?, title = ?, summary = ?, affected_services_json = ?,
    updated_at = ?
WHERE workspace_id = ? AND project_id = ? AND id = ? AND status = ?`,
		incident.Severity,
		incident.Title,
		incident.Summary,
		string(affectedServices),
		formatTime(incident.UpdatedAt),
		incident.WorkspaceID,
		incident.ProjectID,
		incident.ID,
		current.Status,
	)
	if err != nil {
		return fmt.Errorf("update incident %q: %w", incident.ID, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("incident %q changed concurrently", incident.ID)
	}
	if err := appendIncidentEventTx(
		ctx,
		tx,
		incident.WorkspaceID,
		incident.ProjectID,
		incident.ID,
		domain.IncidentEventDetailsUpdated,
		struct {
			Before domain.Incident `json:"before"`
			After  domain.Incident `json:"after"`
		}{Before: current, After: incident},
		incident.UpdatedAt,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Incident(
	ctx context.Context,
	workspaceID string,
	projectID string,
	id string,
) (domain.Incident, bool, error) {
	if strings.TrimSpace(workspaceID) == "" ||
		strings.TrimSpace(projectID) == "" ||
		strings.TrimSpace(id) == "" {
		return domain.Incident{}, false, errors.New("workspace, project, and incident ID are required")
	}
	incident, err := scanIncident(s.db.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, status, severity, title, summary,
       affected_services_json, started_at, updated_at, status_changed_at, closed_at
FROM incident_records
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		workspaceID, projectID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Incident{}, false, nil
	}
	if err != nil {
		return domain.Incident{}, false, err
	}
	return incident, true, nil
}

func (s *Store) Incidents(
	ctx context.Context,
	filter domain.IncidentFilter,
) ([]domain.Incident, error) {
	if strings.TrimSpace(filter.WorkspaceID) == "" ||
		strings.TrimSpace(filter.ProjectID) == "" {
		return nil, errors.New("incident workspace and project are required")
	}
	if filter.Status != "" && !filter.Status.Valid() {
		return nil, fmt.Errorf("invalid incident status %q", filter.Status)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, status, severity, title, summary,
       affected_services_json, started_at, updated_at, status_changed_at, closed_at
FROM incident_records
WHERE workspace_id = ? AND project_id = ?
  AND (? = '' OR status = ?)
ORDER BY started_at DESC, id`,
		filter.WorkspaceID, filter.ProjectID,
		string(filter.Status), string(filter.Status))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var incidents []domain.Incident
	for rows.Next() {
		incident, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		incidents = append(incidents, incident)
	}
	return incidents, rows.Err()
}

func (s *Store) IncidentEvents(
	ctx context.Context,
	filter domain.IncidentEventFilter,
) ([]domain.IncidentEvent, error) {
	if strings.TrimSpace(filter.WorkspaceID) == "" ||
		strings.TrimSpace(filter.ProjectID) == "" {
		return nil, errors.New("incident event workspace and project are required")
	}
	if filter.Type != "" && !filter.Type.Valid() {
		return nil, fmt.Errorf("invalid incident event type %q", filter.Type)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, incident_id, sequence, type, payload_json,
       occurred_at
FROM incident_events
WHERE workspace_id = ? AND project_id = ?
  AND (? = '' OR incident_id = ?)
  AND (? = '' OR type = ?)
ORDER BY incident_id, sequence`,
		filter.WorkspaceID,
		filter.ProjectID,
		filter.IncidentID,
		filter.IncidentID,
		string(filter.Type),
		string(filter.Type),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []domain.IncidentEvent
	for rows.Next() {
		var event domain.IncidentEvent
		var eventType, payload, occurredAt string
		if err := rows.Scan(
			&event.ID,
			&event.WorkspaceID,
			&event.ProjectID,
			&event.IncidentID,
			&event.Sequence,
			&eventType,
			&payload,
			&occurredAt,
		); err != nil {
			return nil, err
		}
		event.Type = domain.IncidentEventType(eventType)
		event.Payload = json.RawMessage(payload)
		event.OccurredAt, err = parseTime(occurredAt)
		if err != nil {
			return nil, fmt.Errorf("decode incident event %q time: %w", event.ID, err)
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *Store) AddIncidentNote(
	ctx context.Context,
	note domain.IncidentNote,
) (domain.Incident, error) {
	if err := validateIncidentNote(note); err != nil {
		return domain.Incident{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Incident{}, err
	}
	defer tx.Rollback()
	incident, err := scanIncident(tx.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, status, severity, title, summary,
       affected_services_json, started_at, updated_at, status_changed_at, closed_at
FROM incident_records
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		note.WorkspaceID,
		note.ProjectID,
		note.IncidentID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Incident{}, fmt.Errorf("incident %q was not found", note.IncidentID)
	}
	if err != nil {
		return domain.Incident{}, err
	}
	if !incident.Status.Mutable() {
		return domain.Incident{}, fmt.Errorf(
			"incident %q is already %s",
			incident.ID,
			incident.Status,
		)
	}
	if note.CreatedAt.Before(incident.StartedAt) {
		return domain.Incident{}, errors.New("incident note time cannot precede incident start")
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO incident_notes(
  workspace_id, project_id, id, incident_id, kind, body, created_at
) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		note.WorkspaceID,
		note.ProjectID,
		note.ID,
		note.IncidentID,
		note.Kind,
		note.Body,
		formatTime(note.CreatedAt),
	); err != nil {
		return domain.Incident{}, fmt.Errorf("add incident note %q: %w", note.ID, err)
	}
	if err := appendIncidentEventTx(
		ctx,
		tx,
		note.WorkspaceID,
		note.ProjectID,
		note.IncidentID,
		domain.IncidentEventNoteAdded,
		note,
		note.CreatedAt,
	); err != nil {
		return domain.Incident{}, err
	}
	result, err := tx.ExecContext(ctx, `
UPDATE incident_records
SET updated_at = CASE WHEN updated_at < ? THEN ? ELSE updated_at END
WHERE workspace_id = ? AND project_id = ? AND id = ? AND status = ?`,
		formatTime(note.CreatedAt),
		formatTime(note.CreatedAt),
		note.WorkspaceID,
		note.ProjectID,
		note.IncidentID,
		incident.Status,
	)
	if err != nil {
		return domain.Incident{}, fmt.Errorf(
			"refresh incident %q after note: %w",
			note.IncidentID,
			err,
		)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return domain.Incident{}, err
	}
	if changed != 1 {
		return domain.Incident{}, fmt.Errorf(
			"incident %q changed concurrently",
			note.IncidentID,
		)
	}
	if err := tx.Commit(); err != nil {
		return domain.Incident{}, err
	}
	if note.CreatedAt.After(incident.UpdatedAt) {
		incident.UpdatedAt = note.CreatedAt
	}
	return incident, nil
}

func (s *Store) IncidentNotes(
	ctx context.Context,
	workspaceID string,
	projectID string,
	incidentID string,
) ([]domain.IncidentNote, error) {
	if strings.TrimSpace(workspaceID) == "" ||
		strings.TrimSpace(projectID) == "" ||
		strings.TrimSpace(incidentID) == "" {
		return nil, errors.New("workspace, project, and incident ID are required")
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, incident_id, kind, body, created_at
FROM incident_notes
WHERE workspace_id = ? AND project_id = ? AND incident_id = ?
ORDER BY created_at, id`,
		workspaceID,
		projectID,
		incidentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var notes []domain.IncidentNote
	for rows.Next() {
		var note domain.IncidentNote
		var kind, createdAt string
		if err := rows.Scan(
			&note.ID,
			&note.WorkspaceID,
			&note.ProjectID,
			&note.IncidentID,
			&kind,
			&note.Body,
			&createdAt,
		); err != nil {
			return nil, err
		}
		note.Kind = domain.IncidentNoteKind(kind)
		note.CreatedAt, err = parseTime(createdAt)
		if err != nil {
			return nil, fmt.Errorf("decode incident note %q time: %w", note.ID, err)
		}
		notes = append(notes, note)
	}
	return notes, rows.Err()
}

func (s *Store) TransitionIncident(
	ctx context.Context,
	workspaceID string,
	projectID string,
	id string,
	status domain.IncidentStatus,
	changedAt time.Time,
) (domain.Incident, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Incident{}, err
	}
	defer tx.Rollback()
	incident, err := transitionIncidentTx(
		ctx,
		tx,
		workspaceID,
		projectID,
		id,
		status,
		changedAt,
		nil,
	)
	if err != nil {
		return domain.Incident{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Incident{}, err
	}
	return incident, nil
}

func (s *Store) CloseIncident(
	ctx context.Context,
	workspaceID string,
	projectID string,
	id string,
	summary string,
	closedAt time.Time,
) (domain.Incident, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Incident{}, err
	}
	defer tx.Rollback()
	current, err := scanIncident(tx.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, status, severity, title, summary,
       affected_services_json, started_at, updated_at, status_changed_at, closed_at
FROM incident_records
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		workspaceID, projectID, id,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Incident{}, fmt.Errorf("incident %q was not found", id)
	}
	if err != nil {
		return domain.Incident{}, err
	}
	if current.Status.CanTransitionTo(domain.IncidentStatusResolved) {
		if _, err := transitionIncidentTx(
			ctx,
			tx,
			workspaceID,
			projectID,
			id,
			domain.IncidentStatusResolved,
			closedAt,
			nil,
		); err != nil {
			return domain.Incident{}, err
		}
	}
	incident, err := transitionIncidentTx(
		ctx,
		tx,
		workspaceID,
		projectID,
		id,
		domain.IncidentStatusClosed,
		closedAt,
		&summary,
	)
	if err != nil {
		return domain.Incident{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Incident{}, err
	}
	return incident, nil
}

func transitionIncidentTx(
	ctx context.Context,
	tx *sql.Tx,
	workspaceID string,
	projectID string,
	id string,
	status domain.IncidentStatus,
	changedAt time.Time,
	summary *string,
) (domain.Incident, error) {
	if strings.TrimSpace(workspaceID) == "" ||
		strings.TrimSpace(projectID) == "" ||
		strings.TrimSpace(id) == "" ||
		!status.Valid() ||
		changedAt.IsZero() {
		return domain.Incident{}, errors.New(
			"workspace, project, incident ID, valid status, and transition time are required",
		)
	}
	current, err := scanIncident(tx.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, status, severity, title, summary,
       affected_services_json, started_at, updated_at, status_changed_at, closed_at
FROM incident_records
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		workspaceID, projectID, id,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Incident{}, fmt.Errorf("incident %q was not found", id)
	}
	if err != nil {
		return domain.Incident{}, err
	}
	if !current.Status.CanTransitionTo(status) {
		return domain.Incident{}, fmt.Errorf(
			"incident %q cannot transition from %s to %s",
			id,
			current.Status,
			status,
		)
	}
	if changedAt.Before(current.UpdatedAt) {
		return domain.Incident{}, errors.New("incident transition time cannot precede last update")
	}
	newSummary := current.Summary
	if summary != nil && strings.TrimSpace(*summary) != "" {
		newSummary = strings.TrimSpace(*summary)
	}
	var closedAt any
	if status.Terminal() {
		closedAt = formatTime(changedAt)
	}
	result, err := tx.ExecContext(ctx, `
UPDATE incident_records
SET status = ?, summary = ?, updated_at = ?, status_changed_at = ?, closed_at = ?
WHERE workspace_id = ? AND project_id = ? AND id = ? AND status = ?`,
		string(status), newSummary, formatTime(changedAt), formatTime(changedAt), closedAt,
		workspaceID, projectID, id, string(current.Status),
	)
	if err != nil {
		return domain.Incident{}, fmt.Errorf("transition incident %q: %w", id, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return domain.Incident{}, err
	}
	if changed != 1 {
		return domain.Incident{}, fmt.Errorf("incident %q changed concurrently", id)
	}
	if err := appendIncidentEventTx(
		ctx,
		tx,
		workspaceID,
		projectID,
		id,
		domain.IncidentEventStatusChanged,
		struct {
			From domain.IncidentStatus `json:"from"`
			To   domain.IncidentStatus `json:"to"`
		}{From: current.Status, To: status},
		changedAt,
	); err != nil {
		return domain.Incident{}, err
	}
	current.Status = status
	current.Summary = newSummary
	current.UpdatedAt = changedAt
	current.StatusChangedAt = changedAt
	if status.Terminal() {
		value := changedAt
		current.ClosedAt = &value
	} else {
		current.ClosedAt = nil
	}
	return current, nil
}

func appendIncidentEventTx(
	ctx context.Context,
	tx *sql.Tx,
	workspaceID string,
	projectID string,
	incidentID string,
	eventType domain.IncidentEventType,
	payload any,
	occurredAt time.Time,
) error {
	if strings.TrimSpace(workspaceID) == "" ||
		strings.TrimSpace(projectID) == "" ||
		strings.TrimSpace(incidentID) == "" ||
		!eventType.Valid() ||
		occurredAt.IsZero() {
		return errors.New("incident event scope, incident, type, and occurrence time are required")
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode incident event %s payload: %w", eventType, err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO incident_events(
  workspace_id, project_id, id, incident_id, sequence, type, payload_json,
  occurred_at
)
VALUES(
  ?, ?, lower(hex(randomblob(16))), ?,
  COALESCE((
    SELECT MAX(sequence) + 1
    FROM incident_events
    WHERE workspace_id = ? AND project_id = ? AND incident_id = ?
  ), 1),
  ?, ?, ?
)`,
		workspaceID,
		projectID,
		incidentID,
		workspaceID,
		projectID,
		incidentID,
		string(eventType),
		string(payloadJSON),
		formatTime(occurredAt),
	); err != nil {
		return fmt.Errorf("append incident event %s: %w", eventType, err)
	}
	return nil
}

type scanner interface {
	Scan(...any) error
}

func scanIncident(row scanner) (domain.Incident, error) {
	var incident domain.Incident
	var status, severity, affectedServices, startedAt, updatedAt, statusChangedAt string
	var closedAt sql.NullString
	if err := row.Scan(
		&incident.ID, &incident.WorkspaceID, &incident.ProjectID, &status, &severity,
		&incident.Title, &incident.Summary, &affectedServices, &startedAt,
		&updatedAt, &statusChangedAt, &closedAt,
	); err != nil {
		return domain.Incident{}, err
	}
	incident.Status = domain.IncidentStatus(status)
	incident.Severity = domain.IncidentSeverity(severity)
	if err := json.Unmarshal([]byte(affectedServices), &incident.AffectedServices); err != nil {
		return domain.Incident{}, fmt.Errorf("decode incident affected services: %w", err)
	}
	var err error
	if incident.StartedAt, err = parseTime(startedAt); err != nil {
		return domain.Incident{}, fmt.Errorf("decode incident start: %w", err)
	}
	if incident.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return domain.Incident{}, fmt.Errorf("decode incident update: %w", err)
	}
	if incident.StatusChangedAt, err = parseTime(statusChangedAt); err != nil {
		return domain.Incident{}, fmt.Errorf("decode incident status change: %w", err)
	}
	if closedAt.Valid {
		value, err := parseTime(closedAt.String)
		if err != nil {
			return domain.Incident{}, fmt.Errorf("decode incident close: %w", err)
		}
		incident.ClosedAt = &value
	}
	return incident, nil
}

func (s *Store) PutObservationWindow(ctx context.Context, window domain.ObservationWindow) error {
	if err := validateObservationWindow(window); err != nil {
		return err
	}

	filters, err := json.Marshal(window.Filters)
	if err != nil {
		return fmt.Errorf("encode observation filters: %w", err)
	}
	logs, err := json.Marshal(window.RepresentativeLogs)
	if err != nil {
		return fmt.Errorf("encode representative logs: %w", err)
	}
	metrics, err := json.Marshal(window.MetricSummaries)
	if err != nil {
		return fmt.Errorf("encode metric summaries: %w", err)
	}
	traces, err := json.Marshal(window.TraceReferences)
	if err != nil {
		return fmt.Errorf("encode trace references: %w", err)
	}
	unmatched, err := json.Marshal(window.UnmatchedSignals)
	if err != nil {
		return fmt.Errorf("encode unmatched signals: %w", err)
	}

	var expiresAt any
	if window.ExpiresAt != nil {
		expiresAt = formatTime(*window.ExpiresAt)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO observation_windows(
  workspace_id, project_id, id, incident_id, service_key, provider, started_at,
  ended_at, captured_at, summary, source_query, source_url, filters_json,
  representative_logs_json, metric_summaries_json, trace_references_json,
  unmatched_signals_json, expires_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(workspace_id, project_id, id) DO UPDATE SET
  incident_id = excluded.incident_id,
  service_key = excluded.service_key,
  provider = excluded.provider,
  started_at = excluded.started_at,
  ended_at = excluded.ended_at,
  captured_at = excluded.captured_at,
  summary = excluded.summary,
  source_query = excluded.source_query,
  source_url = excluded.source_url,
  filters_json = excluded.filters_json,
  representative_logs_json = excluded.representative_logs_json,
  metric_summaries_json = excluded.metric_summaries_json,
  trace_references_json = excluded.trace_references_json,
  unmatched_signals_json = excluded.unmatched_signals_json,
  expires_at = excluded.expires_at`,
		window.WorkspaceID, window.ProjectID, window.ID, window.IncidentID,
		window.ServiceKey, window.Provider, formatTime(window.StartTime),
		formatTime(window.EndTime), formatTime(window.CapturedAt), window.Summary,
		window.SourceQuery, window.SourceURL, string(filters), string(logs),
		string(metrics), string(traces), string(unmatched), expiresAt)
	if err != nil {
		return fmt.Errorf("put observation window: %w", err)
	}
	return nil
}

func (s *Store) ObservationWindow(
	ctx context.Context,
	workspaceID string,
	projectID string,
	id string,
) (domain.ObservationWindow, bool, error) {
	if strings.TrimSpace(workspaceID) == "" || strings.TrimSpace(projectID) == "" || strings.TrimSpace(id) == "" {
		return domain.ObservationWindow{}, false, errors.New("workspace, project, and observation window ID are required")
	}

	window, err := scanObservation(s.db.QueryRowContext(ctx, `
SELECT id, workspace_id, project_id, incident_id, service_key, provider,
       started_at, ended_at, captured_at, summary, source_query, source_url,
       filters_json, representative_logs_json, metric_summaries_json,
       trace_references_json, unmatched_signals_json, expires_at
FROM observation_windows
WHERE workspace_id = ? AND project_id = ? AND id = ?`,
		workspaceID, projectID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ObservationWindow{}, false, nil
	}
	if err != nil {
		return domain.ObservationWindow{}, false, err
	}
	return window, true, nil
}

func (s *Store) ObservationWindows(
	ctx context.Context,
	filter domain.ObservationFilter,
) ([]domain.ObservationWindow, error) {
	if strings.TrimSpace(filter.WorkspaceID) == "" ||
		strings.TrimSpace(filter.ProjectID) == "" {
		return nil, errors.New("observation workspace and project are required")
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, workspace_id, project_id, incident_id, service_key, provider,
       started_at, ended_at, captured_at, summary, source_query, source_url,
       filters_json, representative_logs_json, metric_summaries_json,
       trace_references_json, unmatched_signals_json, expires_at
FROM observation_windows
WHERE workspace_id = ? AND project_id = ?
  AND (? = '' OR incident_id = ?)
  AND (? = '' OR service_key = ?)
  AND (? = '' OR provider = ?)
ORDER BY started_at, id`,
		filter.WorkspaceID, filter.ProjectID,
		filter.IncidentID, filter.IncidentID,
		filter.ServiceKey, filter.ServiceKey,
		filter.Provider, filter.Provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var windows []domain.ObservationWindow
	for rows.Next() {
		window, err := scanObservation(rows)
		if err != nil {
			return nil, err
		}
		windows = append(windows, window)
	}
	return windows, rows.Err()
}

func scanObservation(row scanner) (domain.ObservationWindow, error) {
	var window domain.ObservationWindow
	var startedAt, endedAt, capturedAt string
	var filters, logs, metrics, traces, unmatched string
	var expiresAt sql.NullString
	if err := row.Scan(
		&window.ID, &window.WorkspaceID, &window.ProjectID, &window.IncidentID,
		&window.ServiceKey, &window.Provider, &startedAt, &endedAt, &capturedAt,
		&window.Summary, &window.SourceQuery, &window.SourceURL, &filters, &logs,
		&metrics, &traces, &unmatched, &expiresAt,
	); err != nil {
		return domain.ObservationWindow{}, err
	}
	var err error
	if window.StartTime, err = parseTime(startedAt); err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("decode observation start: %w", err)
	}
	if window.EndTime, err = parseTime(endedAt); err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("decode observation end: %w", err)
	}
	if window.CapturedAt, err = parseTime(capturedAt); err != nil {
		return domain.ObservationWindow{}, fmt.Errorf("decode observation capture time: %w", err)
	}
	if expiresAt.Valid {
		value, err := parseTime(expiresAt.String)
		if err != nil {
			return domain.ObservationWindow{}, fmt.Errorf("decode observation expiration: %w", err)
		}
		window.ExpiresAt = &value
	}
	for name, value := range map[string]struct {
		data   string
		target any
	}{
		"filters":             {filters, &window.Filters},
		"representative logs": {logs, &window.RepresentativeLogs},
		"metric summaries":    {metrics, &window.MetricSummaries},
		"trace references":    {traces, &window.TraceReferences},
		"unmatched signals":   {unmatched, &window.UnmatchedSignals},
	} {
		if err := json.Unmarshal([]byte(value.data), value.target); err != nil {
			return domain.ObservationWindow{}, fmt.Errorf("decode observation %s: %w", name, err)
		}
	}
	return window, nil
}

func validateCatalogSnapshot(snapshot domain.CatalogSnapshot) error {
	if strings.TrimSpace(snapshot.WorkspaceID) == "" ||
		strings.TrimSpace(snapshot.ProjectID) == "" ||
		strings.TrimSpace(snapshot.SourcePath) == "" {
		return errors.New("catalog workspace, project, and source path are required")
	}
	if snapshot.CapturedAt.IsZero() {
		return errors.New("catalog capture time is required")
	}
	for _, service := range snapshot.Services {
		if service.ID == "" || service.Key == "" || service.Name == "" {
			return errors.New("catalog service ID, key, and name are required")
		}
		if service.WorkspaceID != snapshot.WorkspaceID || service.ProjectID != snapshot.ProjectID {
			return fmt.Errorf("service %q is outside the catalog scope", service.ID)
		}
		if err := validateSourceRef(service.Source, snapshot.SourcePath); err != nil {
			return fmt.Errorf("service %q: %w", service.ID, err)
		}
		if service.UpdatedAt.IsZero() {
			return fmt.Errorf("service %q update time is required", service.ID)
		}
	}
	for _, signal := range snapshot.Signals {
		if signal.ID == "" || signal.Name == "" {
			return errors.New("signal definition ID and name are required")
		}
		if !signal.Kind.Valid() {
			return fmt.Errorf("signal %q has invalid kind %q", signal.ID, signal.Kind)
		}
		if signal.WorkspaceID != snapshot.WorkspaceID || signal.ProjectID != snapshot.ProjectID {
			return fmt.Errorf("signal %q is outside the catalog scope", signal.ID)
		}
		if err := validateSourceRef(signal.Source, snapshot.SourcePath); err != nil {
			return fmt.Errorf("signal %q: %w", signal.ID, err)
		}
		if signal.UpdatedAt.IsZero() {
			return fmt.Errorf("signal %q update time is required", signal.ID)
		}
	}
	for _, query := range snapshot.Queries {
		if query.ID == "" || query.Name == "" || strings.TrimSpace(query.Query) == "" {
			return errors.New("query definition ID, name, and query are required")
		}
		if !query.Language.Valid() {
			return fmt.Errorf("query %q has invalid language %q", query.ID, query.Language)
		}
		if query.WorkspaceID != snapshot.WorkspaceID || query.ProjectID != snapshot.ProjectID {
			return fmt.Errorf("query %q is outside the catalog scope", query.ID)
		}
		if err := validateSourceRef(query.Source, snapshot.SourcePath); err != nil {
			return fmt.Errorf("query %q: %w", query.ID, err)
		}
		if query.UpdatedAt.IsZero() {
			return fmt.Errorf("query %q update time is required", query.ID)
		}
	}
	return nil
}

func validateSourceRef(ref domain.SourceRef, expectedPath string) error {
	if ref.Path != expectedPath {
		return fmt.Errorf("source path %q does not match snapshot source %q", ref.Path, expectedPath)
	}
	if ref.StartLine < 0 || ref.EndLine < 0 ||
		(ref.StartLine == 0) != (ref.EndLine == 0) ||
		(ref.StartLine > 0 && ref.EndLine < ref.StartLine) {
		return fmt.Errorf("invalid source line range %d-%d", ref.StartLine, ref.EndLine)
	}
	return nil
}

func validateCatalogFilter(filter domain.CatalogFilter) error {
	if strings.TrimSpace(filter.WorkspaceID) == "" || strings.TrimSpace(filter.ProjectID) == "" {
		return errors.New("catalog workspace and project are required")
	}
	return nil
}

func validateIncident(incident domain.Incident) error {
	if strings.TrimSpace(incident.ID) == "" ||
		strings.TrimSpace(incident.WorkspaceID) == "" ||
		strings.TrimSpace(incident.ProjectID) == "" ||
		strings.TrimSpace(incident.Title) == "" {
		return errors.New("incident ID, workspace, project, and title are required")
	}
	if !incident.Status.Valid() {
		return fmt.Errorf("incident %q has invalid status %q", incident.ID, incident.Status)
	}
	if incident.Severity != "" && !incident.Severity.Valid() {
		return fmt.Errorf(
			"incident %q has invalid severity %q",
			incident.ID,
			incident.Severity,
		)
	}
	if len(incident.AffectedServices) > 100 {
		return errors.New("incident cannot reference more than 100 affected services")
	}
	services := make(map[string]struct{}, len(incident.AffectedServices))
	for _, service := range incident.AffectedServices {
		if strings.TrimSpace(service) == "" ||
			service != strings.TrimSpace(service) ||
			len(service) > 256 {
			return errors.New(
				"incident affected services must be trimmed and between 1 and 256 bytes",
			)
		}
		if _, exists := services[service]; exists {
			return fmt.Errorf("incident affected service %q is duplicated", service)
		}
		services[service] = struct{}{}
	}
	if incident.StartedAt.IsZero() || incident.UpdatedAt.IsZero() || incident.StatusChangedAt.IsZero() {
		return errors.New("incident start, update, and status change times are required")
	}
	if incident.UpdatedAt.Before(incident.StartedAt) {
		return errors.New("incident update time cannot precede start time")
	}
	if incident.StatusChangedAt.Before(incident.StartedAt) || incident.StatusChangedAt.After(incident.UpdatedAt) {
		return errors.New("incident status change time must fall between start and update times")
	}
	if !incident.Status.Terminal() && incident.ClosedAt != nil {
		return errors.New("non-terminal incident cannot have a close time")
	}
	if incident.Status.Terminal() {
		if incident.ClosedAt == nil {
			return errors.New("terminal incident requires a close time")
		}
		if incident.ClosedAt.Before(incident.StartedAt) {
			return errors.New("incident close time cannot precede start time")
		}
	}
	return nil
}

func validateIncidentNote(note domain.IncidentNote) error {
	if strings.TrimSpace(note.ID) == "" ||
		strings.TrimSpace(note.WorkspaceID) == "" ||
		strings.TrimSpace(note.ProjectID) == "" ||
		strings.TrimSpace(note.IncidentID) == "" ||
		!note.Kind.Valid() ||
		strings.TrimSpace(note.Body) == "" ||
		note.Body != strings.TrimSpace(note.Body) ||
		note.CreatedAt.IsZero() {
		return errors.New(
			"incident note ID, scope, incident, kind, trimmed body, and creation time are required",
		)
	}
	if len(note.Body) > 64*1024 {
		return errors.New("incident note body exceeds 64 KiB")
	}
	return nil
}

func validateObservationWindow(window domain.ObservationWindow) error {
	if strings.TrimSpace(window.ID) == "" ||
		strings.TrimSpace(window.WorkspaceID) == "" ||
		strings.TrimSpace(window.ProjectID) == "" {
		return errors.New("observation ID, workspace, and project are required")
	}
	if strings.TrimSpace(window.Provider) == "" {
		return errors.New("observation provider is required")
	}
	if strings.TrimSpace(window.Summary) == "" {
		return errors.New("observation summary is required")
	}
	if window.StartTime.IsZero() || window.EndTime.IsZero() || window.CapturedAt.IsZero() {
		return errors.New("observation start, end, and capture times are required")
	}
	if window.EndTime.Before(window.StartTime) {
		return errors.New("observation end time cannot precede start time")
	}
	return nil
}

func formatTime(value time.Time) string {
	return value.UTC().Format(timestampLayout)
}

func parseTime(value string) (time.Time, error) {
	return time.Parse(timestampLayout, value)
}

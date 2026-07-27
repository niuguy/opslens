package sqlite

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/niuguy/opslens/internal/domain"
)

func (s *Store) ReplaceEvidenceProjection(ctx context.Context, projection domain.EvidenceProjection) error {
	if err := validateEvidenceProjection(projection); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
SELECT fts_key FROM search_evidence
WHERE workspace_id = ? AND project_id = ? AND owner_kind = ? AND owner_id = ?`,
		projection.WorkspaceID, projection.ProjectID, projection.OwnerKind, projection.OwnerID)
	if err != nil {
		return fmt.Errorf("list prior evidence projection: %w", err)
	}
	var priorKeys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return fmt.Errorf("scan prior evidence projection: %w", err)
		}
		priorKeys = append(priorKeys, key)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close prior evidence projection rows: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list prior evidence projection: %w", err)
	}
	for _, key := range priorKeys {
		if _, err := tx.ExecContext(ctx, `DELETE FROM search_evidence_fts WHERE evidence_key = ?`, key); err != nil {
			return fmt.Errorf("delete prior evidence FTS entry: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM search_evidence
WHERE workspace_id = ? AND project_id = ? AND owner_kind = ? AND owner_id = ?`,
		projection.WorkspaceID, projection.ProjectID, projection.OwnerKind, projection.OwnerID); err != nil {
		return fmt.Errorf("delete prior evidence projection: %w", err)
	}

	for _, document := range projection.Documents {
		ftsKey := evidenceFTSKey(document.WorkspaceID, document.ProjectID, document.ID)
		if _, err := tx.ExecContext(ctx, `
INSERT INTO search_evidence(
  workspace_id, project_id, id, fts_key, owner_kind, owner_id, kind, service_key,
  incident_id, title, content, path, start_line, end_line, source_url,
  content_hash, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			document.WorkspaceID, document.ProjectID, document.ID, ftsKey,
			document.OwnerKind, document.OwnerID, string(document.Kind),
			document.ServiceKey, document.IncidentID, document.Title,
			document.Content, document.Path, document.StartLine, document.EndLine,
			document.SourceURL, document.ContentHash, formatTime(document.UpdatedAt)); err != nil {
			return fmt.Errorf("insert search evidence %q: %w", document.ID, err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO search_evidence_fts(evidence_key, title, content, path)
VALUES(?, ?, ?, ?)`, ftsKey, document.Title, document.Content, document.Path); err != nil {
			return fmt.Errorf("insert search evidence FTS %q: %w", document.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit evidence projection: %w", err)
	}
	return nil
}

func (s *Store) LexicalEvidenceSearch(
	ctx context.Context,
	query string,
	filter domain.EvidenceFilter,
	limit int,
) ([]domain.SearchResult, error) {
	if strings.TrimSpace(filter.WorkspaceID) == "" || strings.TrimSpace(filter.ProjectID) == "" {
		return nil, errors.New("evidence workspace and project are required")
	}
	if filter.Kind != "" && !filter.Kind.Valid() {
		return nil, fmt.Errorf("invalid evidence kind %q", filter.Kind)
	}
	ftsQuery := forgivingFTSQuery(query)
	if ftsQuery == "" || limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT e.id, e.owner_id, e.kind, e.service_key, e.incident_id, e.path,
       e.source_url, e.start_line, e.end_line, e.content,
       bm25(search_evidence_fts)
FROM search_evidence_fts
JOIN search_evidence e ON e.fts_key = search_evidence_fts.evidence_key
WHERE search_evidence_fts MATCH ?
  AND e.workspace_id = ?
  AND e.project_id = ?
  AND (? = '' OR e.service_key = ?)
  AND (? = '' OR e.incident_id = ?)
  AND (? = '' OR e.kind = ?)
ORDER BY bm25(search_evidence_fts), e.id
LIMIT ?`,
		ftsQuery,
		filter.WorkspaceID,
		filter.ProjectID,
		filter.ServiceKey,
		filter.ServiceKey,
		filter.IncidentID,
		filter.IncidentID,
		string(filter.Kind),
		string(filter.Kind),
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []domain.SearchResult
	for rows.Next() {
		var result domain.SearchResult
		var kind string
		var bm25 float64
		if err := rows.Scan(
			&result.ChunkID,
			&result.DocumentID,
			&kind,
			&result.ServiceKey,
			&result.IncidentID,
			&result.Path,
			&result.SourceURL,
			&result.StartLine,
			&result.EndLine,
			&result.Content,
			&bm25,
		); err != nil {
			return nil, err
		}
		result.EvidenceKind = domain.EvidenceKind(kind)
		result.Score = -bm25
		results = append(results, result)
	}
	return results, rows.Err()
}

func validateEvidenceProjection(projection domain.EvidenceProjection) error {
	if strings.TrimSpace(projection.WorkspaceID) == "" ||
		strings.TrimSpace(projection.ProjectID) == "" ||
		strings.TrimSpace(projection.OwnerKind) == "" ||
		strings.TrimSpace(projection.OwnerID) == "" {
		return errors.New("evidence projection scope, owner kind, and owner ID are required")
	}
	for _, document := range projection.Documents {
		if document.WorkspaceID != projection.WorkspaceID ||
			document.ProjectID != projection.ProjectID ||
			document.OwnerKind != projection.OwnerKind ||
			document.OwnerID != projection.OwnerID {
			return fmt.Errorf("search evidence %q is outside its projection scope or owner", document.ID)
		}
		if strings.TrimSpace(document.ID) == "" ||
			strings.TrimSpace(document.Title) == "" ||
			strings.TrimSpace(document.Content) == "" ||
			strings.TrimSpace(document.ContentHash) == "" ||
			document.UpdatedAt.IsZero() {
			return fmt.Errorf("search evidence %q requires ID, title, content, hash, and update time", document.ID)
		}
		if !document.Kind.Valid() {
			return fmt.Errorf("search evidence %q has invalid kind %q", document.ID, document.Kind)
		}
		if document.StartLine < 0 ||
			document.EndLine < 0 ||
			(document.StartLine == 0) != (document.EndLine == 0) ||
			(document.StartLine > 0 && document.EndLine < document.StartLine) {
			return fmt.Errorf(
				"search evidence %q has invalid source line range %d-%d",
				document.ID,
				document.StartLine,
				document.EndLine,
			)
		}
		if strings.TrimSpace(document.Path) == "" && strings.TrimSpace(document.SourceURL) == "" {
			return fmt.Errorf("search evidence %q requires a source path or URL", document.ID)
		}
	}
	return nil
}

func evidenceFTSKey(workspaceID, projectID, id string) string {
	return fmt.Sprintf("%d:%s%d:%s%s", len(workspaceID), workspaceID, len(projectID), projectID, id)
}

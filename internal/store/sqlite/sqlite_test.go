package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestMigrateTracksVersionsAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(schemaMigrations) {
		t.Fatalf("migration count = %d, want %d", count, len(schemaMigrations))
	}
	var version int
	var name, appliedAt string
	if err := s.db.QueryRowContext(ctx, `
SELECT version, name, applied_at
FROM schema_migrations
ORDER BY version DESC
LIMIT 1`).Scan(&version, &name, &appliedAt); err != nil {
		t.Fatal(err)
	}
	latest := schemaMigrations[len(schemaMigrations)-1]
	if version != latest.Version || name != latest.Name || appliedAt == "" {
		t.Fatalf("unexpected latest migration: version=%d name=%q appliedAt=%q", version, name, appliedAt)
	}
	var runIDColumnCount int
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM pragma_table_info('investigation_tool_executions')
WHERE name = 'run_id'`).Scan(&runIDColumnCount); err != nil {
		t.Fatal(err)
	}
	if runIDColumnCount != 1 {
		t.Fatalf("run_id column count = %d, want 1", runIDColumnCount)
	}
	var incidentIDColumnCount int
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM pragma_table_info('investigation_sessions')
WHERE name = 'incident_id'`).Scan(&incidentIDColumnCount); err != nil {
		t.Fatal(err)
	}
	if incidentIDColumnCount != 1 {
		t.Fatalf("incident_id column count = %d, want 1", incidentIDColumnCount)
	}
	var incidentManagementColumns int
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM pragma_table_info('incident_records')
WHERE name IN ('severity', 'affected_services_json', 'status_changed_at')`).Scan(&incidentManagementColumns); err != nil {
		t.Fatal(err)
	}
	if incidentManagementColumns != 3 {
		t.Fatalf("incident management column count = %d, want 3", incidentManagementColumns)
	}
	var incidentNotesTable int
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM sqlite_master
WHERE type = 'table' AND name = 'incident_notes'`).Scan(&incidentNotesTable); err != nil {
		t.Fatal(err)
	}
	if incidentNotesTable != 1 {
		t.Fatalf("incident_notes table count = %d, want 1", incidentNotesTable)
	}
	var incidentEventsTable int
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM sqlite_master
WHERE type = 'table' AND name = 'incident_events'`).Scan(&incidentEventsTable); err != nil {
		t.Fatal(err)
	}
	if incidentEventsTable != 1 {
		t.Fatalf("incident_events table count = %d, want 1", incidentEventsTable)
	}
	var incidentHypothesesTable int
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM sqlite_master
WHERE type = 'table' AND name = 'incident_hypotheses'`).Scan(&incidentHypothesesTable); err != nil {
		t.Fatal(err)
	}
	if incidentHypothesesTable != 1 {
		t.Fatalf("incident_hypotheses table count = %d, want 1", incidentHypothesesTable)
	}
}

func TestMigrateAdoptsExistingUnversionedSchema(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := s.db.ExecContext(ctx, baseSchema); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	var providerColumnCount int
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM pragma_table_info('incident_answers')
WHERE name = 'provider'`).Scan(&providerColumnCount); err != nil {
		t.Fatal(err)
	}
	if providerColumnCount != 1 {
		t.Fatalf("provider column count = %d, want 1", providerColumnCount)
	}
}

func TestMigrateConvertsOpenIncidentsToInvestigating(t *testing.T) {
	ctx := t.Context()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.ExecContext(ctx, `
CREATE TABLE schema_migrations (
  version INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  applied_at TEXT NOT NULL
)`); err != nil {
		t.Fatal(err)
	}
	for _, migration := range schemaMigrations[:7] {
		if _, err := s.db.ExecContext(ctx, migration.Schema); err != nil {
			t.Fatalf("apply fixture migration %d: %v", migration.Version, err)
		}
		if _, err := s.db.ExecContext(ctx, `
INSERT INTO schema_migrations(version, name, applied_at) VALUES(?, ?, ?)`,
			migration.Version, migration.Name, "2026-08-20T10:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO incident_records(
  workspace_id, project_id, id, status, severity, title, summary,
  affected_services_json, started_at, updated_at, closed_at
) VALUES('workspace', 'project', 'incident-1', 'open', '', 'Legacy', '', '[]',
  '2026-08-20T09:00:00Z', '2026-08-20T09:30:00Z', NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var status, statusChangedAt string
	if err := s.db.QueryRowContext(ctx, `
SELECT status, status_changed_at FROM incident_records WHERE id = 'incident-1'`).Scan(
		&status,
		&statusChangedAt,
	); err != nil {
		t.Fatal(err)
	}
	if status != string(domain.IncidentStatusInvestigating) ||
		statusChangedAt != "2026-08-20T09:30:00Z" {
		t.Fatalf("unexpected migrated lifecycle: status=%q changed=%q", status, statusChangedAt)
	}
}

func TestStoreLexicalAndVectorSearch(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	doc := domain.Document{ID: "doc", Path: "runbook.md", Title: "Runbook", SourceType: "document", ContentHash: "hash", UpdatedAt: time.Now()}
	chunks := []domain.Chunk{
		{ID: "payment", DocumentID: "doc", Content: "payment service connection refused", Path: "runbook.md", StartLine: 1, EndLine: 2, ContentHash: "a", Embedding: []float32{1, 0}, EmbeddingDim: 2},
		{ID: "catalog", DocumentID: "doc", Ordinal: 1, Content: "catalog returned a missing product", Path: "runbook.md", StartLine: 3, EndLine: 4, ContentHash: "b", Embedding: []float32{0, 1}, EmbeddingDim: 2},
	}
	if err := s.ReplaceDocument(ctx, doc, chunks); err != nil {
		t.Fatal(err)
	}

	lexical, err := s.LexicalSearch(ctx, "Why was the payment connection refused?", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(lexical) == 0 || lexical[0].ChunkID != "payment" {
		t.Fatalf("unexpected lexical results: %+v", lexical)
	}

	vector, err := s.VectorSearch(ctx, []float32{0.9, 0.1}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(vector) != 1 || vector[0].ChunkID != "payment" {
		t.Fatalf("unexpected vector results: %+v", vector)
	}

	stats, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Documents != 1 || stats.Chunks != 2 || stats.EmbeddedChunks != 2 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestReplaceDocumentKeepsFTSInSync(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	doc := domain.Document{ID: "doc", Path: "doc.md", Title: "Doc", SourceType: "document", ContentHash: "one", UpdatedAt: time.Now()}
	if err := s.ReplaceDocument(ctx, doc, []domain.Chunk{{ID: "old", DocumentID: "doc", Content: "obsolete zebra", Path: "doc.md", StartLine: 1, EndLine: 1}}); err != nil {
		t.Fatal(err)
	}
	doc.ContentHash = "two"
	if err := s.ReplaceDocument(ctx, doc, []domain.Chunk{{ID: "new", DocumentID: "doc", Content: "current payment", Path: "doc.md", StartLine: 1, EndLine: 1}}); err != nil {
		t.Fatal(err)
	}
	results, err := s.LexicalSearch(ctx, "zebra", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 0 {
		t.Fatalf("stale FTS result remained: %+v", results)
	}
}

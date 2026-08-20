package sqlite

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/niuguy/opslens/internal/domain"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000; PRAGMA synchronous=NORMAL;`); err != nil {
		db.Close()
		return nil, fmt.Errorf("configure sqlite: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

const baseSchema = `
CREATE TABLE IF NOT EXISTS documents (
  id TEXT PRIMARY KEY,
  path TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  source_type TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS chunks (
  id TEXT PRIMARY KEY,
  document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
  ordinal INTEGER NOT NULL,
  content TEXT NOT NULL,
  path TEXT NOT NULL,
  start_line INTEGER NOT NULL,
  end_line INTEGER NOT NULL,
  content_hash TEXT NOT NULL,
  embedding BLOB,
  embedding_dim INTEGER NOT NULL DEFAULT 0,
  UNIQUE(document_id, ordinal)
);
CREATE INDEX IF NOT EXISTS idx_chunks_document ON chunks(document_id);
CREATE VIRTUAL TABLE IF NOT EXISTS chunks_fts USING fts5(
  chunk_id UNINDEXED,
  content,
  path,
  tokenize='unicode61'
);
CREATE TABLE IF NOT EXISTS incidents (
  id TEXT PRIMARY KEY,
  status TEXT NOT NULL,
  title TEXT,
  summary TEXT,
  started_at TEXT NOT NULL,
  ended_at TEXT
);
CREATE TABLE IF NOT EXISTS incident_records (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  status TEXT NOT NULL,
  title TEXT NOT NULL,
  summary TEXT NOT NULL,
  started_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  closed_at TEXT,
  PRIMARY KEY(workspace_id, project_id, id)
);
CREATE INDEX IF NOT EXISTS idx_incident_records_scope_status_time
  ON incident_records(workspace_id, project_id, status, started_at);
CREATE TABLE IF NOT EXISTS incident_answers (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  incident_id TEXT NOT NULL,
  question TEXT NOT NULL,
  answer TEXT NOT NULL,
  model TEXT NOT NULL,
  retrieval_mode TEXT NOT NULL,
  evidence_json TEXT NOT NULL,
  observation_ids_json TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, id)
);
CREATE INDEX IF NOT EXISTS idx_incident_answers_scope_incident_time
  ON incident_answers(workspace_id, project_id, incident_id, created_at);
CREATE TABLE IF NOT EXISTS telemetry_snapshots (
  id TEXT PRIMARY KEY,
  incident_id TEXT,
  service TEXT,
  started_at TEXT NOT NULL,
  ended_at TEXT NOT NULL,
  summary TEXT NOT NULL,
  source_query TEXT,
  expires_at TEXT
);
CREATE TABLE IF NOT EXISTS catalog_sources (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  source_path TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  reconciled_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, source_path)
);
CREATE TABLE IF NOT EXISTS catalog_services (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  service_key TEXT NOT NULL,
  namespace TEXT NOT NULL,
  name TEXT NOT NULL,
  display_name TEXT NOT NULL,
  source_path TEXT NOT NULL,
  start_line INTEGER NOT NULL,
  end_line INTEGER NOT NULL,
  content_hash TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, id)
);
CREATE INDEX IF NOT EXISTS idx_catalog_services_scope_key
  ON catalog_services(workspace_id, project_id, service_key);
CREATE INDEX IF NOT EXISTS idx_catalog_services_source
  ON catalog_services(workspace_id, project_id, source_path);
CREATE TABLE IF NOT EXISTS signal_definitions (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  service_key TEXT NOT NULL,
  kind TEXT NOT NULL,
  name TEXT NOT NULL,
  description TEXT NOT NULL,
  template TEXT NOT NULL,
  instrument TEXT NOT NULL,
  unit TEXT NOT NULL,
  severity TEXT NOT NULL,
  attribute_keys_json TEXT NOT NULL,
  schema_url TEXT NOT NULL,
  confidence TEXT NOT NULL,
  source_path TEXT NOT NULL,
  start_line INTEGER NOT NULL,
  end_line INTEGER NOT NULL,
  content_hash TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, id)
);
CREATE INDEX IF NOT EXISTS idx_signal_definitions_scope_service_kind
  ON signal_definitions(workspace_id, project_id, service_key, kind);
CREATE INDEX IF NOT EXISTS idx_signal_definitions_source
  ON signal_definitions(workspace_id, project_id, source_path);
CREATE TABLE IF NOT EXISTS query_definitions (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  service_key TEXT NOT NULL,
  name TEXT NOT NULL,
  language TEXT NOT NULL,
  provider TEXT NOT NULL,
  purpose TEXT NOT NULL,
  query TEXT NOT NULL,
  description TEXT NOT NULL,
  source_path TEXT NOT NULL,
  start_line INTEGER NOT NULL,
  end_line INTEGER NOT NULL,
  content_hash TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, id)
);
CREATE INDEX IF NOT EXISTS idx_query_definitions_scope
  ON query_definitions(workspace_id, project_id, service_key, language);
CREATE INDEX IF NOT EXISTS idx_query_definitions_source
  ON query_definitions(workspace_id, project_id, source_path);
CREATE TABLE IF NOT EXISTS observation_windows (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  incident_id TEXT NOT NULL,
  service_key TEXT NOT NULL,
  provider TEXT NOT NULL,
  started_at TEXT NOT NULL,
  ended_at TEXT NOT NULL,
  captured_at TEXT NOT NULL,
  summary TEXT NOT NULL,
  source_query TEXT NOT NULL,
  source_url TEXT NOT NULL,
  filters_json TEXT NOT NULL,
  representative_logs_json TEXT NOT NULL,
  metric_summaries_json TEXT NOT NULL,
  trace_references_json TEXT NOT NULL,
  unmatched_signals_json TEXT NOT NULL,
  expires_at TEXT,
  PRIMARY KEY(workspace_id, project_id, id)
);
CREATE INDEX IF NOT EXISTS idx_observation_windows_incident_time
  ON observation_windows(workspace_id, project_id, incident_id, started_at);
CREATE INDEX IF NOT EXISTS idx_observation_windows_service_time
  ON observation_windows(workspace_id, project_id, service_key, started_at);
CREATE TABLE IF NOT EXISTS search_evidence (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  fts_key TEXT NOT NULL UNIQUE,
  owner_kind TEXT NOT NULL,
  owner_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  service_key TEXT NOT NULL,
  incident_id TEXT NOT NULL,
  title TEXT NOT NULL,
  content TEXT NOT NULL,
  path TEXT NOT NULL,
  start_line INTEGER NOT NULL,
  end_line INTEGER NOT NULL,
  source_url TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, id)
);
CREATE INDEX IF NOT EXISTS idx_search_evidence_owner
  ON search_evidence(workspace_id, project_id, owner_kind, owner_id);
CREATE INDEX IF NOT EXISTS idx_search_evidence_filters
  ON search_evidence(workspace_id, project_id, service_key, incident_id, kind);
CREATE VIRTUAL TABLE IF NOT EXISTS search_evidence_fts USING fts5(
  evidence_key UNINDEXED,
  title,
  content,
  path,
  tokenize='unicode61'
);
`

type schemaMigration struct {
	Version int
	Name    string
	Schema  string
}

var schemaMigrations = []schemaMigration{
	{Version: 1, Name: "initial_schema", Schema: baseSchema},
	{
		Version: 2,
		Name:    "incident_answer_provider",
		Schema:  `ALTER TABLE incident_answers ADD COLUMN provider TEXT NOT NULL DEFAULT 'openai';`,
	},
	{
		Version: 3,
		Name:    "investigation_sessions",
		Schema: `
CREATE TABLE investigation_sessions (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  status TEXT NOT NULL,
  title TEXT NOT NULL,
  provider TEXT NOT NULL,
  model TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  completed_at TEXT,
  PRIMARY KEY(workspace_id, project_id, id)
);
CREATE INDEX idx_investigation_sessions_scope_status_time
  ON investigation_sessions(workspace_id, project_id, status, updated_at);
CREATE TABLE investigation_messages (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  sequence INTEGER NOT NULL,
  role TEXT NOT NULL,
  content_json TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, id),
  UNIQUE(workspace_id, project_id, session_id, sequence),
  FOREIGN KEY(workspace_id, project_id, session_id)
    REFERENCES investigation_sessions(workspace_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_investigation_messages_session_sequence
  ON investigation_messages(workspace_id, project_id, session_id, sequence);
CREATE TABLE investigation_tool_executions (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  tool_call_id TEXT NOT NULL,
  tool_name TEXT NOT NULL,
  side_effect TEXT NOT NULL,
  authorization TEXT NOT NULL,
  status TEXT NOT NULL,
  arguments_json TEXT NOT NULL,
  result_json TEXT,
  error TEXT NOT NULL,
  started_at TEXT NOT NULL,
  completed_at TEXT,
  PRIMARY KEY(workspace_id, project_id, id),
  UNIQUE(workspace_id, project_id, session_id, tool_call_id),
  FOREIGN KEY(workspace_id, project_id, session_id)
    REFERENCES investigation_sessions(workspace_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_investigation_tool_executions_session_time
  ON investigation_tool_executions(workspace_id, project_id, session_id, started_at);
CREATE TABLE investigation_outcomes (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  outcome_id TEXT NOT NULL,
  issue_kind TEXT NOT NULL,
  target_provider TEXT NOT NULL,
  external_id TEXT NOT NULL,
  url TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, session_id, kind, outcome_id),
  FOREIGN KEY(workspace_id, project_id, session_id)
    REFERENCES investigation_sessions(workspace_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_investigation_outcomes_target
  ON investigation_outcomes(workspace_id, project_id, kind, outcome_id);
`,
	},
	{
		Version: 4,
		Name:    "remediation_issues",
		Schema: `
CREATE TABLE remediation_issues (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  kind TEXT NOT NULL,
  status TEXT NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  closed_at TEXT,
  PRIMARY KEY(workspace_id, project_id, id)
);
CREATE INDEX idx_remediation_issues_scope_status_time
  ON remediation_issues(workspace_id, project_id, status, updated_at);
`,
	},
	{
		Version: 5,
		Name:    "investigation_tool_run_identity",
		Schema: `
ALTER TABLE investigation_tool_executions
  ADD COLUMN run_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_investigation_tool_executions_run_time
  ON investigation_tool_executions(
    workspace_id, project_id, session_id, run_id, started_at
  );
`,
	},
	{
		Version: 6,
		Name:    "investigation_incident_link",
		Schema: `
ALTER TABLE investigation_sessions
  ADD COLUMN incident_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_investigation_sessions_incident
  ON investigation_sessions(workspace_id, project_id, incident_id, updated_at);
`,
	},
	{
		Version: 7,
		Name:    "incident_management",
		Schema: `
ALTER TABLE incident_records
  ADD COLUMN severity TEXT NOT NULL DEFAULT '';
ALTER TABLE incident_records
  ADD COLUMN affected_services_json TEXT NOT NULL DEFAULT '[]';
CREATE TABLE incident_notes (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  incident_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  body TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, id),
  FOREIGN KEY(workspace_id, project_id, incident_id)
    REFERENCES incident_records(workspace_id, project_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_incident_notes_incident_time
  ON incident_notes(workspace_id, project_id, incident_id, created_at, id);
`,
	},
	{
		Version: 8,
		Name:    "incident_lifecycle",
		Schema: `
ALTER TABLE incident_records
  ADD COLUMN status_changed_at TEXT NOT NULL DEFAULT '';
UPDATE incident_records
SET status = 'investigating'
WHERE status = 'open';
UPDATE incident_records
SET status_changed_at = updated_at
WHERE status_changed_at = '';
`,
	},
	{
		Version: 9,
		Name:    "append_only_incident_events",
		Schema: `
CREATE TABLE incident_events (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  incident_id TEXT NOT NULL,
  sequence INTEGER NOT NULL CHECK(sequence > 0),
  type TEXT NOT NULL,
  payload_json TEXT NOT NULL CHECK(json_valid(payload_json)),
  occurred_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, id),
  UNIQUE(workspace_id, project_id, incident_id, sequence),
  FOREIGN KEY(workspace_id, project_id, incident_id)
    REFERENCES incident_records(workspace_id, project_id, id)
);
CREATE INDEX idx_incident_events_incident_sequence
  ON incident_events(workspace_id, project_id, incident_id, sequence);
CREATE INDEX idx_incident_events_scope_type_time
  ON incident_events(workspace_id, project_id, type, occurred_at);
INSERT INTO incident_events(
  workspace_id, project_id, id, incident_id, sequence, type, payload_json, occurred_at
)
SELECT workspace_id, project_id, lower(hex(randomblob(16))), id, 1,
       'incident_created',
       json_object('status', status, 'backfilled', json('true')),
       started_at
FROM incident_records;
CREATE TRIGGER incident_events_no_update
BEFORE UPDATE ON incident_events
BEGIN
  SELECT RAISE(ABORT, 'incident events are append-only');
END;
CREATE TRIGGER incident_events_no_delete
BEFORE DELETE ON incident_events
BEGIN
  SELECT RAISE(ABORT, 'incident events are append-only');
END;
`,
	},
	{
		Version: 10,
		Name:    "structured_incident_hypotheses",
		Schema: `
CREATE TABLE incident_hypotheses (
  workspace_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  id TEXT NOT NULL,
  incident_id TEXT NOT NULL,
  version INTEGER NOT NULL CHECK(version > 0),
  status TEXT NOT NULL,
  claim TEXT NOT NULL,
  rationale TEXT NOT NULL,
  confidence REAL NOT NULL CHECK(confidence >= 0 AND confidence <= 1),
  supporting_evidence_json TEXT NOT NULL CHECK(json_valid(supporting_evidence_json)),
  contradicting_evidence_json TEXT NOT NULL CHECK(json_valid(contradicting_evidence_json)),
  author_type TEXT NOT NULL,
  author TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, project_id, id),
  FOREIGN KEY(workspace_id, project_id, incident_id)
    REFERENCES incident_records(workspace_id, project_id, id)
);
CREATE INDEX idx_incident_hypotheses_incident_status_time
  ON incident_hypotheses(workspace_id, project_id, incident_id, status, updated_at);
`,
	},
}

func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
  version INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  applied_at TEXT NOT NULL
)`); err != nil {
		return fmt.Errorf("create schema migrations table: %w", err)
	}
	for _, migration := range schemaMigrations {
		var applied int
		if err := s.db.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`,
			migration.Version,
		).Scan(&applied); err != nil {
			return fmt.Errorf("check schema migration %d: %w", migration.Version, err)
		}
		if applied > 0 {
			continue
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin schema migration %d: %w", migration.Version, err)
		}
		if _, err := tx.ExecContext(ctx, migration.Schema); err != nil {
			tx.Rollback()
			return fmt.Errorf(
				"apply schema migration %d (%s): %w",
				migration.Version,
				migration.Name,
				err,
			)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO schema_migrations(version, name, applied_at)
VALUES(?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`,
			migration.Version,
			migration.Name,
		); err != nil {
			tx.Rollback()
			return fmt.Errorf("record schema migration %d: %w", migration.Version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit schema migration %d: %w", migration.Version, err)
		}
	}
	return nil
}

func (s *Store) DocumentHash(ctx context.Context, path string) (string, bool, error) {
	var hash string
	err := s.db.QueryRowContext(ctx, `SELECT content_hash FROM documents WHERE path = ?`, path).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return hash, err == nil, err
}

func (s *Store) ReplaceDocument(ctx context.Context, doc domain.Document, chunks []domain.Chunk) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM chunks_fts WHERE chunk_id IN (SELECT id FROM chunks WHERE document_id = ?)`, doc.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM chunks WHERE document_id = ?`, doc.ID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO documents(id, path, title, source_type, content_hash, updated_at)
VALUES(?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET path=excluded.path, title=excluded.title,
source_type=excluded.source_type, content_hash=excluded.content_hash, updated_at=excluded.updated_at`,
		doc.ID, doc.Path, doc.Title, doc.SourceType, doc.ContentHash, doc.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"))
	if err != nil {
		return err
	}
	for _, chunk := range chunks {
		_, err = tx.ExecContext(ctx, `INSERT INTO chunks(
id, document_id, ordinal, content, path, start_line, end_line, content_hash, embedding, embedding_dim)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, chunk.ID, chunk.DocumentID, chunk.Ordinal, chunk.Content,
			chunk.Path, chunk.StartLine, chunk.EndLine, chunk.ContentHash, encodeVector(chunk.Embedding), chunk.EmbeddingDim)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO chunks_fts(chunk_id, content, path) VALUES(?, ?, ?)`, chunk.ID, chunk.Content, chunk.Path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteDocument(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM chunks_fts WHERE chunk_id IN (SELECT id FROM chunks WHERE document_id = ?)`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM documents WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) LexicalSearch(ctx context.Context, query string, limit int) ([]domain.SearchResult, error) {
	ftsQuery := forgivingFTSQuery(query)
	if ftsQuery == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT c.id, c.document_id, c.path, c.start_line, c.end_line, c.content, bm25(chunks_fts)
FROM chunks_fts JOIN chunks c ON c.id = chunks_fts.chunk_id
WHERE chunks_fts MATCH ?
ORDER BY bm25(chunks_fts)
LIMIT ?`, ftsQuery, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.SearchResult
	for rows.Next() {
		var r domain.SearchResult
		var bm25 float64
		if err := rows.Scan(&r.ChunkID, &r.DocumentID, &r.Path, &r.StartLine, &r.EndLine, &r.Content, &bm25); err != nil {
			return nil, err
		}
		r.Score = -bm25
		r.EvidenceKind = domain.EvidenceKindDocument
		out = append(out, r)
	}
	return out, rows.Err()
}

func forgivingFTSQuery(query string) string {
	terms := strings.FieldsFunc(query, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_'
	})
	for i := range terms {
		terms[i] = `"` + strings.ReplaceAll(terms[i], `"`, `""`) + `"`
	}
	return strings.Join(terms, " OR ")
}

func (s *Store) VectorSearch(ctx context.Context, query []float32, limit int) ([]domain.SearchResult, error) {
	if len(query) == 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, document_id, path, start_line, end_line, content, embedding, embedding_dim
FROM chunks WHERE embedding IS NOT NULL AND embedding_dim = ?`, len(query))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.SearchResult
	for rows.Next() {
		var r domain.SearchResult
		var raw []byte
		var dim int
		if err := rows.Scan(&r.ChunkID, &r.DocumentID, &r.Path, &r.StartLine, &r.EndLine, &r.Content, &raw, &dim); err != nil {
			return nil, err
		}
		vector, err := decodeVector(raw, dim)
		if err != nil {
			return nil, err
		}
		r.Score = cosine(query, vector)
		r.EvidenceKind = domain.EvidenceKindDocument
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) Stats(ctx context.Context) (domain.Stats, error) {
	var stats domain.Stats
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM documents`).Scan(&stats.Documents); err != nil {
		return stats, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM chunks`).Scan(&stats.Chunks); err != nil {
		return stats, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM chunks WHERE embedding IS NOT NULL`).Scan(&stats.EmbeddedChunks); err != nil {
		return stats, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM search_evidence`).Scan(&stats.SearchEvidence); err != nil {
		return stats, err
	}
	return stats, nil
}

func encodeVector(v []float32) []byte {
	if len(v) == 0 {
		return nil
	}
	raw := make([]byte, len(v)*4)
	for i, n := range v {
		binary.LittleEndian.PutUint32(raw[i*4:], math.Float32bits(n))
	}
	return raw
}

func decodeVector(raw []byte, dim int) ([]float32, error) {
	if len(raw) != dim*4 {
		return nil, fmt.Errorf("invalid embedding: got %d bytes for dimension %d", len(raw), dim)
	}
	v := make([]float32, dim)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return v, nil
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, aa, bb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		aa += x * x
		bb += y * y
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return dot / (math.Sqrt(aa) * math.Sqrt(bb))
}

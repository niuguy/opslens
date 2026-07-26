package store

import (
	"context"

	"github.com/feng/opslens/internal/domain"
)

type Store interface {
	Close() error
	Migrate(context.Context) error
	DocumentHash(context.Context, string) (string, bool, error)
	ReplaceDocument(context.Context, domain.Document, []domain.Chunk) error
	DeleteDocument(context.Context, string) error
	LexicalSearch(context.Context, string, int) ([]domain.SearchResult, error)
	VectorSearch(context.Context, []float32, int) ([]domain.SearchResult, error)
	Stats(context.Context) (domain.Stats, error)
}

// CatalogStore persists source-authoritative service, signal, and query
// definitions.
// ReconcileCatalogSource must atomically replace only records attributed to the
// snapshot's source path and scope.
type CatalogStore interface {
	ReconcileCatalogSource(context.Context, domain.CatalogSnapshot) error
	Services(context.Context, domain.CatalogFilter) ([]domain.Service, error)
	SignalDefinitions(context.Context, domain.CatalogFilter) ([]domain.SignalDefinition, error)
	QueryDefinitions(context.Context, domain.QueryFilter) ([]domain.QueryDefinition, error)
}

// ObservationStore persists compact, bounded telemetry evidence. Telemetry
// adapters return domain records and do not depend on this persistence contract.
type ObservationStore interface {
	PutObservationWindow(context.Context, domain.ObservationWindow) error
	ObservationWindow(context.Context, string, string, string) (domain.ObservationWindow, bool, error)
}

// EvidenceStore owns rebuildable lexical projections of catalog and observation
// records. Authoritative catalog/observation writes remain separate.
type EvidenceStore interface {
	ReplaceEvidenceProjection(context.Context, domain.EvidenceProjection) error
	LexicalEvidenceSearch(context.Context, string, domain.EvidenceFilter, int) ([]domain.SearchResult, error)
}

// OperationalStore describes the complete local/shared backend boundary. The
// narrower interfaces should be accepted by application services whenever
// possible so future SQLite and MongoDB adapters can evolve independently.
type OperationalStore interface {
	Store
	CatalogStore
	ObservationStore
	EvidenceStore
}

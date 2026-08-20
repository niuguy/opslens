package store

import (
	"context"
	"time"

	"github.com/niuguy/opslens/internal/domain"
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
	ObservationWindows(context.Context, domain.ObservationFilter) ([]domain.ObservationWindow, error)
}

type IncidentStore interface {
	CreateIncident(context.Context, domain.Incident) error
	UpdateIncident(context.Context, domain.Incident) error
	Incident(context.Context, string, string, string) (domain.Incident, bool, error)
	Incidents(context.Context, domain.IncidentFilter) ([]domain.Incident, error)
	IncidentEvents(context.Context, domain.IncidentEventFilter) ([]domain.IncidentEvent, error)
	CreateIncidentHypothesis(context.Context, domain.IncidentHypothesis) error
	UpdateIncidentHypothesis(context.Context, domain.IncidentHypothesis) error
	IncidentHypothesis(context.Context, string, string, string, string) (domain.IncidentHypothesis, bool, error)
	IncidentHypotheses(context.Context, domain.IncidentHypothesisFilter) ([]domain.IncidentHypothesis, error)
	TransitionIncident(context.Context, string, string, string, domain.IncidentStatus, time.Time) (domain.Incident, error)
	AddIncidentNote(context.Context, domain.IncidentNote) (domain.Incident, error)
	IncidentNotes(context.Context, string, string, string) ([]domain.IncidentNote, error)
	CloseIncident(context.Context, string, string, string, string, time.Time) (domain.Incident, error)
}

type RemediationIssueStore interface {
	RemediationIssue(context.Context, string, string, string) (domain.RemediationIssue, bool, error)
	RemediationIssues(context.Context, domain.RemediationIssueFilter) ([]domain.RemediationIssue, error)
	UpdateRemediationIssue(context.Context, domain.RemediationIssue) error
}

// InvestigationStore persists generated incident answers and the exact evidence
// references supplied to the model. It never owns raw telemetry.
type InvestigationStore interface {
	PutIncidentAnswer(context.Context, domain.IncidentAnswer) error
	IncidentAnswers(context.Context, domain.IncidentAnswerFilter) ([]domain.IncidentAnswer, error)
}

// InvestigationSessionStore persists neutral agent conversations and their
// audited tool activity. Sessions may have no incident or issue outcome.
type InvestigationSessionStore interface {
	CreateInvestigationSession(context.Context, domain.InvestigationSession) error
	StartInvestigationSession(context.Context, domain.InvestigationSession, domain.InvestigationMessage) error
	UpdateInvestigationSession(context.Context, domain.InvestigationSession) error
	InvestigationSession(context.Context, string, string, string) (domain.InvestigationSession, bool, error)
	InvestigationSessions(context.Context, domain.InvestigationSessionFilter) ([]domain.InvestigationSession, error)
	PutInvestigationMessage(context.Context, domain.InvestigationMessage) error
	AppendInvestigationUserMessage(
		context.Context,
		domain.InvestigationMessage,
	) (domain.InvestigationSession, domain.InvestigationMessage, error)
	InvestigationMessages(context.Context, string, string, string) ([]domain.InvestigationMessage, error)
	PutInvestigationToolExecution(context.Context, domain.InvestigationToolExecution) error
	InvestigationToolExecutions(context.Context, string, string, string) ([]domain.InvestigationToolExecution, error)
	InvestigationToolExecutionsForRun(context.Context, string, string, string, string) ([]domain.InvestigationToolExecution, error)
	PutInvestigationOutcome(context.Context, domain.InvestigationOutcome) error
	InvestigationOutcomes(context.Context, string, string, string) ([]domain.InvestigationOutcome, error)
	InvestigationSessionsForOutcome(
		context.Context,
		string,
		string,
		domain.InvestigationOutcomeKind,
		string,
	) ([]domain.InvestigationSession, error)
	ResolveInvestigationSession(context.Context, domain.InvestigationResolution) error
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
	IncidentStore
	RemediationIssueStore
	InvestigationStore
	InvestigationSessionStore
	ObservationStore
	EvidenceStore
}

package investigation

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/niuguy/opslens/internal/domain"
	evidencepkg "github.com/niuguy/opslens/internal/evidence"
	"github.com/niuguy/opslens/internal/retrieval"
	"github.com/niuguy/opslens/internal/store"
)

type IncidentReader interface {
	Incident(context.Context, string, string, string) (domain.Incident, bool, error)
	ObservationWindows(context.Context, domain.ObservationFilter) ([]domain.ObservationWindow, error)
}

type Bundle struct {
	Incident       domain.Incident
	Observations   []domain.ObservationWindow
	Evidence       []domain.SearchResult
	ObservationIDs []string
}

type Assembler struct {
	incidents IncidentReader
	catalog   store.EvidenceStore
	documents *retrieval.Service
	workspace string
	project   string
}

func New(
	incidents IncidentReader,
	catalog store.EvidenceStore,
	documents *retrieval.Service,
	workspace string,
	project string,
) *Assembler {
	return &Assembler{
		incidents: incidents,
		catalog:   catalog,
		documents: documents,
		workspace: workspace,
		project:   project,
	}
}

func (a *Assembler) Assemble(
	ctx context.Context,
	incidentID string,
	question string,
	mode string,
	relevantLimit int,
) (Bundle, error) {
	if strings.TrimSpace(incidentID) == "" {
		return Bundle{}, errors.New("incident ID is required")
	}
	if strings.TrimSpace(question) == "" {
		return Bundle{}, errors.New("investigation question is required")
	}
	if relevantLimit <= 0 {
		relevantLimit = 6
	}
	incident, found, err := a.incidents.Incident(
		ctx,
		a.workspace,
		a.project,
		incidentID,
	)
	if err != nil {
		return Bundle{}, err
	}
	if !found {
		return Bundle{}, fmt.Errorf("incident %q was not found", incidentID)
	}
	observations, err := a.incidents.ObservationWindows(ctx, domain.ObservationFilter{
		WorkspaceID: a.workspace,
		ProjectID:   a.project,
		IncidentID:  incidentID,
	})
	if err != nil {
		return Bundle{}, err
	}
	bundle := Bundle{
		Incident:     incident,
		Observations: observations,
	}
	bundle.Evidence = append(
		bundle.Evidence,
		evidencepkg.Results(evidencepkg.Incident(incident))...,
	)
	serviceSet := make(map[string]struct{})
	for _, observation := range observations {
		bundle.ObservationIDs = append(bundle.ObservationIDs, observation.ID)
		bundle.Evidence = append(
			bundle.Evidence,
			evidencepkg.Results(evidencepkg.Observation(observation))...,
		)
		if observation.ServiceKey != "" {
			serviceSet[observation.ServiceKey] = struct{}{}
		}
	}

	documents, documentErr := a.documents.Search(ctx, question, mode, relevantLimit)
	var warning *retrieval.VectorWarning
	if documentErr != nil && !errors.As(documentErr, &warning) {
		return Bundle{}, documentErr
	}
	catalog, err := a.searchCatalog(ctx, question, serviceSet, relevantLimit)
	if err != nil {
		return Bundle{}, err
	}
	relevant := retrieval.MergeLexical(documents, catalog, relevantLimit)
	bundle.Evidence = appendUnique(bundle.Evidence, relevant)
	if warning != nil {
		return bundle, warning
	}
	return bundle, nil
}

func (a *Assembler) searchCatalog(
	ctx context.Context,
	question string,
	serviceSet map[string]struct{},
	limit int,
) ([]domain.SearchResult, error) {
	services := make([]string, 0, len(serviceSet))
	for service := range serviceSet {
		services = append(services, service)
	}
	sort.Strings(services)
	kinds := []domain.EvidenceKind{
		domain.EvidenceKindService,
		domain.EvidenceKindSignal,
		domain.EvidenceKindQuery,
	}
	var results []domain.SearchResult
	for _, service := range services {
		for _, kind := range kinds {
			matches, err := a.catalog.LexicalEvidenceSearch(
				ctx,
				question,
				domain.EvidenceFilter{
					WorkspaceID: a.workspace,
					ProjectID:   a.project,
					ServiceKey:  service,
					Kind:        kind,
				},
				limit,
			)
			if err != nil {
				return nil, err
			}
			results = append(results, matches...)
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			return results[i].ChunkID < results[j].ChunkID
		}
		return results[i].Score > results[j].Score
	})
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func References(results []domain.SearchResult) ([]domain.EvidenceReference, []string) {
	references := make([]domain.EvidenceReference, 0, len(results))
	observationIDs := make([]string, 0)
	seenObservations := make(map[string]struct{})
	for _, result := range results {
		kind := result.EvidenceKind
		if kind == "" {
			kind = domain.EvidenceKindDocument
		}
		observationID := ""
		if kind == domain.EvidenceKindObservation {
			observationID = result.DocumentID
			if _, seen := seenObservations[observationID]; !seen {
				seenObservations[observationID] = struct{}{}
				observationIDs = append(observationIDs, observationID)
			}
		}
		references = append(references, domain.EvidenceReference{
			EvidenceID:    result.ChunkID,
			Kind:          kind,
			ServiceKey:    result.ServiceKey,
			IncidentID:    result.IncidentID,
			ObservationID: observationID,
			Path:          result.Path,
			SourceURL:     result.SourceURL,
			StartLine:     result.StartLine,
			EndLine:       result.EndLine,
		})
	}
	return references, observationIDs
}

func appendUnique(
	current []domain.SearchResult,
	additional []domain.SearchResult,
) []domain.SearchResult {
	seen := make(map[string]struct{}, len(current)+len(additional))
	for _, result := range current {
		seen[resultKey(result)] = struct{}{}
	}
	for _, result := range additional {
		key := resultKey(result)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		current = append(current, result)
	}
	return current
}

func resultKey(result domain.SearchResult) string {
	kind := result.EvidenceKind
	if kind == "" {
		kind = domain.EvidenceKindDocument
	}
	return string(kind) + "\x00" + result.ChunkID
}

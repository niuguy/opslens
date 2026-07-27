package retrieval

import (
	"context"
	"fmt"
	"sort"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/store"
)

type Embedder interface {
	Embed(context.Context, []string) ([][]float32, error)
}

type Service struct {
	store            store.Store
	evidenceStore    store.EvidenceStore
	evidenceFilter   domain.EvidenceFilter
	includeDocuments bool
	embedder         Embedder
	lexicalWeight    float64
	vectorWeight     float64
	candidates       int
}

func New(s store.Store, embedder Embedder, lexicalWeight, vectorWeight float64, candidates int) *Service {
	return &Service{
		store:            s,
		includeDocuments: true,
		embedder:         embedder,
		lexicalWeight:    lexicalWeight,
		vectorWeight:     vectorWeight,
		candidates:       candidates,
	}
}

func (s *Service) WithEvidence(
	evidenceStore store.EvidenceStore,
	filter domain.EvidenceFilter,
	includeDocuments bool,
) *Service {
	s.evidenceStore = evidenceStore
	s.evidenceFilter = filter
	s.includeDocuments = includeDocuments
	return s
}

func (s *Service) Search(ctx context.Context, query, mode string, limit int) ([]domain.SearchResult, error) {
	if limit <= 0 {
		limit = 8
	}
	switch mode {
	case "lexical":
		return s.lexicalSearch(ctx, query, limit)
	case "vector":
		if !s.includeDocuments {
			return nil, fmt.Errorf("vector search is not yet available for projected operational evidence")
		}
		vector, err := s.queryVector(ctx, query)
		if err != nil {
			return nil, err
		}
		return s.store.VectorSearch(ctx, vector, limit)
	case "hybrid":
		lexical, err := s.lexicalSearch(ctx, query, s.candidates)
		if err != nil {
			return nil, err
		}
		if !s.includeDocuments {
			if len(lexical) > limit {
				lexical = lexical[:limit]
			}
			return lexical, nil
		}
		vector, vectorErr := s.queryVector(ctx, query)
		if vectorErr != nil {
			// Hybrid retrieval remains useful in offline mode and during initial
			// setup. Callers can display VectorWarning to make the fallback clear.
			if len(lexical) > limit {
				lexical = lexical[:limit]
			}
			return lexical, &VectorWarning{Err: vectorErr, Results: lexical}
		}
		semantic, err := s.store.VectorSearch(ctx, vector, s.candidates)
		if err != nil {
			return nil, err
		}
		return Fuse(lexical, semantic, s.lexicalWeight, s.vectorWeight, limit), nil
	default:
		return nil, fmt.Errorf("unknown search mode %q; use lexical, vector, or hybrid", mode)
	}
}

func (s *Service) lexicalSearch(
	ctx context.Context,
	query string,
	limit int,
) ([]domain.SearchResult, error) {
	var documentResults []domain.SearchResult
	var err error
	if s.includeDocuments {
		documentResults, err = s.store.LexicalSearch(ctx, query, limit)
		if err != nil {
			return nil, err
		}
	}
	if s.evidenceStore == nil {
		return documentResults, nil
	}
	evidenceResults, err := s.evidenceStore.LexicalEvidenceSearch(
		ctx,
		query,
		s.evidenceFilter,
		limit,
	)
	if err != nil {
		return nil, err
	}
	return MergeLexical(documentResults, evidenceResults, limit), nil
}

func (s *Service) queryVector(ctx context.Context, query string) ([]float32, error) {
	if s.embedder == nil {
		return nil, fmt.Errorf("no embedding provider configured")
	}
	vectors, err := s.embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return nil, fmt.Errorf("embedding provider returned no query vector")
	}
	return vectors[0], nil
}

type VectorWarning struct {
	Err     error
	Results []domain.SearchResult
}

func (w *VectorWarning) Error() string { return "vector search unavailable: " + w.Err.Error() }
func (w *VectorWarning) Unwrap() error { return w.Err }

func Fuse(lexical, vector []domain.SearchResult, lexicalWeight, vectorWeight float64, limit int) []domain.SearchResult {
	type accumulated struct {
		result domain.SearchResult
		score  float64
	}
	items := make(map[string]*accumulated, len(lexical)+len(vector))
	for i, result := range lexical {
		key := resultKey(result)
		item := items[key]
		if item == nil {
			item = &accumulated{result: result}
			items[key] = item
		}
		item.result.LexicalRank = i + 1
		item.score += lexicalWeight / float64(60+i+1)
	}
	for i, result := range vector {
		key := resultKey(result)
		item := items[key]
		if item == nil {
			item = &accumulated{result: result}
			items[key] = item
		}
		item.result.VectorRank = i + 1
		item.score += vectorWeight / float64(60+i+1)
	}
	out := make([]domain.SearchResult, 0, len(items))
	for _, item := range items {
		item.result.Score = item.score
		out = append(out, item.result)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			return out[i].ChunkID < out[j].ChunkID
		}
		return out[i].Score > out[j].Score
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func MergeLexical(
	documents []domain.SearchResult,
	evidence []domain.SearchResult,
	limit int,
) []domain.SearchResult {
	if len(evidence) == 0 {
		if len(documents) > limit {
			documents = documents[:limit]
		}
		return documents
	}
	if len(documents) == 0 {
		if len(evidence) > limit {
			evidence = evidence[:limit]
		}
		for index := range evidence {
			evidence[index].LexicalRank = index + 1
		}
		return evidence
	}
	type accumulated struct {
		result domain.SearchResult
		score  float64
	}
	items := make(map[string]*accumulated, len(documents)+len(evidence))
	for _, list := range [][]domain.SearchResult{documents, evidence} {
		for index, result := range list {
			key := resultKey(result)
			item := items[key]
			if item == nil {
				item = &accumulated{result: result}
				items[key] = item
			}
			item.score += 1 / float64(60+index+1)
		}
	}
	results := make([]domain.SearchResult, 0, len(items))
	for _, item := range items {
		item.result.Score = item.score
		results = append(results, item.result)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			return resultKey(results[i]) < resultKey(results[j])
		}
		return results[i].Score > results[j].Score
	})
	if len(results) > limit {
		results = results[:limit]
	}
	for index := range results {
		results[index].LexicalRank = index + 1
	}
	return results
}

func resultKey(result domain.SearchResult) string {
	return string(result.EvidenceKind) + "\x00" + result.ChunkID
}

package retrieval

import (
	"testing"

	"github.com/niuguy/opslens/internal/domain"
)

func TestFuseRewardsResultsPresentInBothLists(t *testing.T) {
	lexical := []domain.SearchResult{{ChunkID: "shared"}, {ChunkID: "lexical-only"}}
	vector := []domain.SearchResult{{ChunkID: "vector-only"}, {ChunkID: "shared"}}
	results := Fuse(lexical, vector, 0.5, 0.5, 3)
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	if results[0].ChunkID != "shared" {
		t.Fatalf("expected shared result first, got %s", results[0].ChunkID)
	}
	if results[0].LexicalRank != 1 || results[0].VectorRank != 2 {
		t.Fatalf("ranks not retained: %+v", results[0])
	}
}

func TestMergeLexicalKeepsDocumentAndOperationalEvidenceKindsDistinct(t *testing.T) {
	documents := []domain.SearchResult{
		{ChunkID: "shared-id", EvidenceKind: domain.EvidenceKindDocument, Path: "runbook.md"},
	}
	evidence := []domain.SearchResult{
		{ChunkID: "shared-id", EvidenceKind: domain.EvidenceKindSignal, Path: "opslens.catalog.json"},
		{ChunkID: "observation", EvidenceKind: domain.EvidenceKindObservation, Path: "observation:capture-1"},
	}
	results := MergeLexical(documents, evidence, 5)
	if len(results) != 3 {
		t.Fatalf("expected distinct evidence records, got %+v", results)
	}
	for index, result := range results {
		if result.LexicalRank != index+1 {
			t.Fatalf("lexical rank not assigned: %+v", results)
		}
	}
}

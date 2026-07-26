package domain

import "time"

type Document struct {
	ID          string
	Path        string
	Title       string
	SourceType  string
	ContentHash string
	UpdatedAt   time.Time
}

type Chunk struct {
	ID           string
	DocumentID   string
	Ordinal      int
	Content      string
	Path         string
	StartLine    int
	EndLine      int
	ContentHash  string
	Embedding    []float32
	EmbeddingDim int
}

type SearchResult struct {
	ChunkID      string       `json:"chunkId"`
	DocumentID   string       `json:"documentId"`
	EvidenceKind EvidenceKind `json:"evidenceKind,omitempty"`
	ServiceKey   string       `json:"serviceKey,omitempty"`
	IncidentID   string       `json:"incidentId,omitempty"`
	Path         string       `json:"path"`
	SourceURL    string       `json:"sourceUrl,omitempty"`
	StartLine    int          `json:"startLine"`
	EndLine      int          `json:"endLine"`
	Content      string       `json:"content"`
	Score        float64      `json:"score"`
	LexicalRank  int          `json:"lexicalRank,omitempty"`
	VectorRank   int          `json:"vectorRank,omitempty"`
}

type Stats struct {
	Documents      int64 `json:"documents"`
	Chunks         int64 `json:"chunks"`
	EmbeddedChunks int64 `json:"embeddedChunks"`
	SearchEvidence int64 `json:"searchEvidence"`
}

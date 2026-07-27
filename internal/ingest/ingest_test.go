package ingest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	storesqlite "github.com/niuguy/opslens/internal/store/sqlite"
)

type fakeEmbedder struct{}

func (fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = []float32{float32(len(texts[i])), 1}
	}
	return vectors, nil
}

func TestRunIsIncremental(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Service\nPayment retries three times."), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := storesqlite.Open(filepath.Join(root, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	opts := Options{ProjectRoot: root, Source: root, MaxFileBytes: 1024, ChunkChars: 200, OverlapLines: 1, Embedder: fakeEmbedder{}}
	first, err := Run(ctx, s, opts)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Run(ctx, s, opts)
	if err != nil {
		t.Fatal(err)
	}
	if first.Indexed != 1 || second.Indexed != 0 || second.Unchanged != 1 {
		t.Fatalf("unexpected reports: first=%+v second=%+v", first, second)
	}
}

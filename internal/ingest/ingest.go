package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/feng/opslens/internal/chunk"
	"github.com/feng/opslens/internal/domain"
	"github.com/feng/opslens/internal/store"
)

type Embedder interface {
	Embed(context.Context, []string) ([][]float32, error)
}

type Options struct {
	ProjectRoot  string
	Source       string
	MaxFileBytes int64
	ChunkChars   int
	OverlapLines int
	ExcludeDirs  []string
	Embedder     Embedder
	BatchSize    int
}

type Report struct {
	Scanned   int `json:"scanned"`
	Indexed   int `json:"indexed"`
	Unchanged int `json:"unchanged"`
	Skipped   int `json:"skipped"`
	Chunks    int `json:"chunks"`
}

func Run(ctx context.Context, s store.Store, opts Options) (Report, error) {
	if opts.BatchSize <= 0 {
		opts.BatchSize = 16
	}
	excluded := make(map[string]bool, len(opts.ExcludeDirs))
	for _, dir := range opts.ExcludeDirs {
		excluded[dir] = true
	}
	var paths []string
	err := filepath.WalkDir(opts.Source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != opts.Source && excluded[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if supported(path) {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return Report{}, err
	}
	sort.Strings(paths)
	var report Report
	for _, path := range paths {
		report.Scanned++
		indexed, chunks, err := ingestFile(ctx, s, opts, path)
		if err != nil {
			return report, fmt.Errorf("ingest %s: %w", path, err)
		}
		if indexed {
			report.Indexed++
			report.Chunks += chunks
		} else {
			report.Unchanged++
		}
	}
	return report, nil
}

func ingestFile(ctx context.Context, s store.Store, opts Options, path string) (bool, int, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, 0, err
	}
	if info.Size() == 0 || info.Size() > opts.MaxFileBytes {
		return false, 0, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, 0, err
	}
	if !utf8.Valid(data) || strings.IndexByte(string(data), 0) >= 0 {
		return false, 0, nil
	}
	rel, err := filepath.Rel(opts.ProjectRoot, path)
	if err != nil {
		return false, 0, err
	}
	rel = filepath.ToSlash(rel)
	docID := digest("document\x00" + rel)
	contentHash := digest(string(data))
	previous, exists, err := s.DocumentHash(ctx, rel)
	if err != nil {
		return false, 0, err
	}
	if exists && previous == contentHash {
		return false, 0, nil
	}
	pieces := chunk.Lines(string(data), opts.ChunkChars, opts.OverlapLines)
	chunks := make([]domain.Chunk, len(pieces))
	texts := make([]string, len(pieces))
	for i, piece := range pieces {
		id := digest(fmt.Sprintf("%s\x00%d\x00%s", rel, i, piece.Content))
		chunks[i] = domain.Chunk{
			ID: id, DocumentID: docID, Ordinal: i, Content: piece.Content, Path: rel,
			StartLine: piece.StartLine, EndLine: piece.EndLine, ContentHash: digest(piece.Content),
		}
		texts[i] = piece.Content
	}
	if opts.Embedder != nil && len(texts) > 0 {
		for start := 0; start < len(texts); start += opts.BatchSize {
			end := min(start+opts.BatchSize, len(texts))
			vectors, err := opts.Embedder.Embed(ctx, texts[start:end])
			if err != nil {
				return false, 0, err
			}
			for i, vector := range vectors {
				chunks[start+i].Embedding = vector
				chunks[start+i].EmbeddingDim = len(vector)
			}
		}
	}
	doc := domain.Document{
		ID: docID, Path: rel, Title: titleFor(rel, string(data)), SourceType: sourceType(path),
		ContentHash: contentHash, UpdatedAt: time.Now().UTC(),
	}
	if err := s.ReplaceDocument(ctx, doc, chunks); err != nil {
		return false, 0, err
	}
	return true, len(chunks), nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:16])
}

func titleFor(path, content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			if title := strings.TrimSpace(strings.TrimLeft(line, "#")); title != "" {
				return title
			}
		}
	}
	return filepath.Base(path)
}

func sourceType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".txt", ".rst":
		return "document"
	case ".yaml", ".yml", ".json", ".toml", ".xml":
		return "configuration"
	default:
		return "source_code"
	}
}

func supported(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".txt", ".rst", ".go", ".py", ".js", ".jsx", ".ts", ".tsx", ".java", ".rs", ".rb", ".php", ".cs", ".c", ".h", ".cpp", ".hpp", ".yaml", ".yml", ".json", ".toml", ".sql", ".sh", ".proto", ".tf", ".gradle", ".xml":
		return true
	default:
		return false
	}
}

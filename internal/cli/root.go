package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/feng/opslens/internal/config"
	"github.com/feng/opslens/internal/domain"
	"github.com/feng/opslens/internal/ingest"
	"github.com/feng/opslens/internal/model"
	"github.com/feng/opslens/internal/retrieval"
	storepkg "github.com/feng/opslens/internal/store"
	storesqlite "github.com/feng/opslens/internal/store/sqlite"
	"github.com/spf13/cobra"
)

func Execute(version string) error {
	return newRootCommand(version).Execute()
}

func newRootCommand(version string) *cobra.Command {
	root := &cobra.Command{
		Use:           "opslens",
		Short:         "Local-first operational knowledge and incident retrieval",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.Version = version
	root.AddCommand(
		newInitCommand(),
		newDoctorCommand(),
		newIngestCommand(),
		newSearchCommand(),
		newAskCommand(),
		newStatsCommand(),
	)
	return root
}

type runtime struct {
	cfg    config.Config
	root   string
	store  storepkg.Store
	openai *model.OpenAI
}

func openRuntime(ctx context.Context) (*runtime, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cfg, root, err := config.Load(cwd)
	if err != nil {
		return nil, err
	}
	db, err := storesqlite.Open(config.DatabasePath(root, cfg))
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return &runtime{
		cfg: cfg, root: root, store: db,
		openai: model.NewOpenAI(
			cfg.OpenAI.URL,
			os.Getenv(cfg.OpenAI.APIKeyEnvironmentVariable),
			cfg.OpenAI.EmbeddingModel,
			cfg.OpenAI.ResponseModel,
		),
	}, nil
}

func (r *runtime) close() { _ = r.store.Close() }

func newInitCommand() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "init [directory]",
		Short: "Initialize OpsLens in a project",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			abs, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			cfg, err := config.WriteDefault(abs, force)
			if err != nil {
				return err
			}
			db, err := storesqlite.Open(config.DatabasePath(abs, cfg))
			if err != nil {
				return err
			}
			defer db.Close()
			if err := db.Migrate(cmd.Context()); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Initialized OpsLens in %s\n", abs)
			fmt.Fprintf(cmd.OutOrStdout(), "Config: %s\n", config.ConfigPath(abs))
			fmt.Fprintf(cmd.OutOrStdout(), "Database: %s\n", config.DatabasePath(abs, cfg))
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "replace an existing config")
	return cmd
}

func newDoctorCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check configuration, storage, and model connectivity",
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			stats, err := r.store.Stats(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "ok  config    %s\n", config.ConfigPath(r.root))
			fmt.Fprintf(cmd.OutOrStdout(), "ok  sqlite    %s (%d documents, %d chunks)\n", config.DatabasePath(r.root, r.cfg), stats.Documents, stats.Chunks)
			if strings.TrimSpace(os.Getenv(r.cfg.OpenAI.APIKeyEnvironmentVariable)) == "" {
				fmt.Fprintf(cmd.OutOrStdout(), "warn openai    %s is not set\n", r.cfg.OpenAI.APIKeyEnvironmentVariable)
				fmt.Fprintln(cmd.OutOrStdout(), "     lexical search is ready; embeddings and ask require the OpenAI API")
				return nil
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 3*time.Second)
			defer cancel()
			models, err := r.openai.Models(ctx)
			if err != nil {
				fmt.Fprintf(cmd.OutOrStdout(), "warn openai    %v\n", err)
				fmt.Fprintln(cmd.OutOrStdout(), "     lexical search is ready; embeddings and ask require the OpenAI API")
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "ok  openai    %s (%d accessible models)\n", r.cfg.OpenAI.URL, len(models))
			printModelStatus(cmd, "embedding", r.cfg.OpenAI.EmbeddingModel, models)
			printModelStatus(cmd, "response", r.cfg.OpenAI.ResponseModel, models)
			return nil
		},
	}
}

func newIngestCommand() *cobra.Command {
	var noEmbeddings bool
	var batchSize int
	cmd := &cobra.Command{
		Use:   "ingest [path]",
		Short: "Incrementally index project documents and source files",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			source := r.root
			if len(args) == 1 {
				source = args[0]
				if !filepath.IsAbs(source) {
					source = filepath.Join(r.root, source)
				}
			}
			var embedder ingest.Embedder
			if !noEmbeddings {
				embedder = r.openai
			}
			report, err := ingest.Run(cmd.Context(), r.store, ingest.Options{
				ProjectRoot: r.root, Source: source,
				MaxFileBytes: r.cfg.Ingestion.MaxFileBytes,
				ChunkChars:   r.cfg.Ingestion.ChunkChars,
				OverlapLines: r.cfg.Ingestion.OverlapLines,
				ExcludeDirs:  r.cfg.Ingestion.ExcludeDirs,
				Embedder:     embedder, BatchSize: batchSize,
			})
			if err != nil {
				if !noEmbeddings {
					return fmt.Errorf("%w (use --no-embeddings for lexical-only ingestion)", err)
				}
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Scanned %d files: %d indexed, %d unchanged, %d chunks\n", report.Scanned, report.Indexed, report.Unchanged, report.Chunks)
			return nil
		},
	}
	cmd.Flags().BoolVar(&noEmbeddings, "no-embeddings", false, "index FTS5 only without calling the embedding model")
	cmd.Flags().IntVar(&batchSize, "batch-size", 16, "embedding request batch size")
	return cmd
}

func newSearchCommand() *cobra.Command {
	var mode string
	var limit int
	var outputJSON bool
	var full bool
	cmd := &cobra.Command{
		Use:   "search <query>",
		Short: "Search indexed evidence",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service := retrieval.New(r.store, r.openai, r.cfg.Retrieval.LexicalWeight, r.cfg.Retrieval.VectorWeight, r.cfg.Retrieval.Candidates)
			results, err := service.Search(cmd.Context(), args[0], mode, limit)
			var warning *retrieval.VectorWarning
			if errors.As(err, &warning) {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %v; using lexical results\n", warning)
			} else if err != nil {
				return err
			}
			if outputJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(results)
			}
			printResults(cmd, results, full)
			return nil
		},
	}
	cmd.Flags().StringVar(&mode, "mode", "hybrid", "retrieval mode: lexical, vector, or hybrid")
	cmd.Flags().IntVarP(&limit, "limit", "n", 8, "maximum number of results")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "write machine-readable JSON")
	cmd.Flags().BoolVar(&full, "full", false, "print complete chunk contents")
	return cmd
}

func newAskCommand() *cobra.Command {
	var limit int
	var mode string
	cmd := &cobra.Command{
		Use:   "ask <question>",
		Short: "Answer from retrieved evidence with citations",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			service := retrieval.New(r.store, r.openai, r.cfg.Retrieval.LexicalWeight, r.cfg.Retrieval.VectorWeight, r.cfg.Retrieval.Candidates)
			results, err := service.Search(cmd.Context(), args[0], mode, limit)
			var warning *retrieval.VectorWarning
			if errors.As(err, &warning) {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %v; answering from lexical results\n", warning)
			} else if err != nil {
				return err
			}
			if len(results) == 0 {
				return fmt.Errorf("no relevant evidence found; ingest the project first")
			}
			prompt := answerPrompt(args[0], results)
			answer, err := r.openai.Generate(cmd.Context(), answerSystemPrompt, prompt)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), answer)
			fmt.Fprintln(cmd.OutOrStdout(), "\nSources:")
			for i, result := range results {
				fmt.Fprintf(cmd.OutOrStdout(), "[%d] %s:%d-%d\n", i+1, result.Path, result.StartLine, result.EndLine)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&mode, "mode", "hybrid", "retrieval mode: lexical, vector, or hybrid")
	cmd.Flags().IntVarP(&limit, "limit", "n", 6, "maximum evidence chunks")
	return cmd
}

func newStatsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "Show local index statistics",
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			stats, err := r.store.Stats(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Documents: %d\nChunks: %d\nEmbedded chunks: %d\n", stats.Documents, stats.Chunks, stats.EmbeddedChunks)
			return nil
		},
	}
}

func printModelStatus(cmd *cobra.Command, purpose, configured string, available []string) {
	for _, candidate := range available {
		if candidate == configured {
			fmt.Fprintf(cmd.OutOrStdout(), "ok  %-9s %s\n", purpose, configured)
			return
		}
	}
	fmt.Fprintf(cmd.OutOrStdout(), "warn %-9s %s is not accessible\n", purpose, configured)
}

func printResults(cmd *cobra.Command, results []domain.SearchResult, full bool) {
	if len(results) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "No results.")
		return
	}
	for i, result := range results {
		fmt.Fprintf(cmd.OutOrStdout(), "%d. %s:%d-%d  score=%.6f", i+1, result.Path, result.StartLine, result.EndLine, result.Score)
		if result.LexicalRank > 0 || result.VectorRank > 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "  lexical=%d vector=%d", result.LexicalRank, result.VectorRank)
		}
		fmt.Fprintln(cmd.OutOrStdout())
		text := result.Content
		if !full && len(text) > 360 {
			text = text[:360] + "..."
		}
		fmt.Fprintln(cmd.OutOrStdout(), indent(text, "   "))
	}
}

const answerSystemPrompt = `You are OpsLens, an evidence-grounded engineering assistant.
Answer only from the supplied evidence. Cite supporting evidence with [1], [2], etc.
Do not invent causes, commands, or system behavior. If evidence is insufficient, say so explicitly.
Prefer a concise diagnosis followed by concrete verification steps.`

func answerPrompt(question string, results []domain.SearchResult) string {
	var b strings.Builder
	b.WriteString("Question:\n")
	b.WriteString(question)
	b.WriteString("\n\nEvidence:\n")
	for i, result := range results {
		fmt.Fprintf(&b, "\n[%d] %s:%d-%d\n%s\n", i+1, result.Path, result.StartLine, result.EndLine, result.Content)
	}
	return b.String()
}

func indent(value, prefix string) string {
	return prefix + strings.ReplaceAll(value, "\n", "\n"+prefix)
}

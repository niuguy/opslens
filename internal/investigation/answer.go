package investigation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/model"
	"github.com/niuguy/opslens/internal/retrieval"
)

const AnswerSystemPrompt = `You are OpsLens, an evidence-grounded engineering assistant.
Answer only from the supplied evidence. Cite supporting evidence with [1], [2], etc.
Do not invent causes, commands, or system behavior. If evidence is insufficient, say so explicitly.
Prefer a concise diagnosis followed by concrete verification steps.`

const DefaultMaxAnswerContextBytes = 256 * 1024

type EvidenceAssembler interface {
	Assemble(context.Context, string, string, string, int) (Bundle, error)
}

type AnswerWriter interface {
	PutIncidentAnswer(context.Context, domain.IncidentAnswer) error
}

type RecordIDGenerator func(string, time.Time) (string, error)

type AnswerServiceConfig struct {
	WorkspaceID     string
	ProjectID       string
	Provider        string
	Model           string
	MaxContextBytes int
	Now             func() time.Time
	NewRecordID     RecordIDGenerator
}

type AnswerService struct {
	assembler EvidenceAssembler
	answers   AnswerWriter
	generator model.Generator
	config    AnswerServiceConfig
}

type AnswerRequest struct {
	IncidentID    string
	Question      string
	RetrievalMode string
	EvidenceLimit int
}

type AnswerResult struct {
	Record   domain.IncidentAnswer
	Evidence []domain.SearchResult
	Warning  error
}

func NewAnswerService(
	assembler EvidenceAssembler,
	answers AnswerWriter,
	generator model.Generator,
	config AnswerServiceConfig,
) *AnswerService {
	if config.MaxContextBytes <= 0 {
		config.MaxContextBytes = DefaultMaxAnswerContextBytes
	}
	return &AnswerService{
		assembler: assembler,
		answers:   answers,
		generator: generator,
		config:    config,
	}
}

func (s *AnswerService) Answer(
	ctx context.Context,
	request AnswerRequest,
) (AnswerResult, error) {
	if s.assembler == nil || s.answers == nil || s.generator == nil {
		return AnswerResult{}, errors.New("investigation answer service dependencies are required")
	}
	if strings.TrimSpace(s.config.WorkspaceID) == "" ||
		strings.TrimSpace(s.config.ProjectID) == "" ||
		strings.TrimSpace(s.config.Provider) == "" ||
		strings.TrimSpace(s.config.Model) == "" {
		return AnswerResult{}, errors.New(
			"investigation answer scope, provider, and model are required",
		)
	}
	if s.config.Now == nil || s.config.NewRecordID == nil {
		return AnswerResult{}, errors.New(
			"investigation answer clock and record ID generator are required",
		)
	}

	bundle, assembleErr := s.assembler.Assemble(
		ctx,
		request.IncidentID,
		request.Question,
		request.RetrievalMode,
		request.EvidenceLimit,
	)
	var warning *retrieval.VectorWarning
	if assembleErr != nil && !errors.As(assembleErr, &warning) {
		return AnswerResult{}, assembleErr
	}
	if len(bundle.Evidence) == 0 {
		return AnswerResult{}, errors.New(
			"no relevant evidence found; ingest documents, build the catalog, or capture telemetry first",
		)
	}

	prompt := AnswerPrompt(request.Question, bundle.Evidence)
	contextBytes := len(AnswerSystemPrompt) + len(prompt)
	if contextBytes > s.config.MaxContextBytes {
		return AnswerResult{}, fmt.Errorf(
			"incident evidence context requires %d bytes, exceeding the %d-byte limit; retry with a smaller --limit or investigate a narrower set of compact observations",
			contextBytes,
			s.config.MaxContextBytes,
		)
	}
	generated, err := s.generator.Generate(
		ctx,
		AnswerSystemPrompt,
		prompt,
	)
	if err != nil {
		return AnswerResult{}, err
	}
	createdAt := s.config.Now().UTC()
	answerID, err := s.config.NewRecordID("answer", createdAt)
	if err != nil {
		return AnswerResult{}, fmt.Errorf("create incident answer ID: %w", err)
	}
	references, observationIDs := References(bundle.Evidence)
	record := domain.IncidentAnswer{
		ID:             answerID,
		WorkspaceID:    s.config.WorkspaceID,
		ProjectID:      s.config.ProjectID,
		IncidentID:     request.IncidentID,
		Question:       request.Question,
		Answer:         generated,
		Provider:       s.config.Provider,
		Model:          s.config.Model,
		RetrievalMode:  request.RetrievalMode,
		Evidence:       references,
		ObservationIDs: observationIDs,
		CreatedAt:      createdAt,
	}
	if err := s.answers.PutIncidentAnswer(ctx, record); err != nil {
		return AnswerResult{}, fmt.Errorf("record incident answer provenance: %w", err)
	}
	result := AnswerResult{
		Record:   record,
		Evidence: bundle.Evidence,
	}
	if warning != nil {
		result.Warning = warning
	}
	return result, nil
}

func AnswerPrompt(question string, results []domain.SearchResult) string {
	var b strings.Builder
	b.WriteString("Question:\n")
	b.WriteString(question)
	b.WriteString("\n\nEvidence:\n")
	for i, result := range results {
		fmt.Fprintf(
			&b,
			"\n[%d] %s\n%s\n",
			i+1,
			evidenceLabel(result),
			result.Content,
		)
	}
	return b.String()
}

func evidenceLabel(result domain.SearchResult) string {
	if result.Path != "" && result.StartLine > 0 {
		return fmt.Sprintf("%s:%d-%d", result.Path, result.StartLine, result.EndLine)
	}
	if result.SourceURL != "" {
		return result.SourceURL
	}
	if result.Path != "" {
		return result.Path
	}
	return result.ChunkID
}

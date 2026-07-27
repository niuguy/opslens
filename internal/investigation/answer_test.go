package investigation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/retrieval"
)

func TestAnswerServiceGeneratesAndPersistsProvenance(t *testing.T) {
	now := time.Date(2026, 7, 26, 12, 30, 0, 0, time.FixedZone("test", 3600))
	evidence := []domain.SearchResult{
		{
			ChunkID:      "evidence:incident:incident-1",
			DocumentID:   "incident-1",
			EvidenceKind: domain.EvidenceKindIncident,
			IncidentID:   "incident-1",
			Path:         "incident:incident-1",
			Content:      "Payment requests are failing.",
		},
		{
			ChunkID:      "evidence:observation:capture-1",
			DocumentID:   "capture-1",
			EvidenceKind: domain.EvidenceKindObservation,
			IncidentID:   "incident-1",
			ServiceKey:   "shop/payment",
			Path:         "observation:capture-1",
			Content:      "Connection refused.",
		},
		{
			ChunkID:    "chunk-runbook",
			DocumentID: "runbook",
			Path:       "runbooks/payment.md",
			StartLine:  4,
			EndLine:    8,
			Content:    "Verify PAYMENT_SERVICE_ADDR.",
		},
	}
	vectorWarning := &retrieval.VectorWarning{
		Err:     errors.New("embedding endpoint unavailable"),
		Results: evidence,
	}
	assembler := &stubEvidenceAssembler{
		bundle: Bundle{Evidence: evidence},
		err:    vectorWarning,
	}
	writer := &recordingAnswerWriter{}
	generator := &recordingGenerator{
		answer: "Inspect payment connectivity and PAYMENT_SERVICE_ADDR [2][3].",
	}
	service := NewAnswerService(
		assembler,
		writer,
		generator,
		AnswerServiceConfig{
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Provider:    "openai",
			Model:       "test-model",
			Now:         func() time.Time { return now },
			NewRecordID: func(prefix string, createdAt time.Time) (string, error) {
				if prefix != "answer" || !createdAt.Equal(now.UTC()) {
					t.Fatalf("unexpected ID input: prefix=%q createdAt=%s", prefix, createdAt)
				}
				return "answer-1", nil
			},
		},
	)

	result, err := service.Answer(context.Background(), AnswerRequest{
		IncidentID:    "incident-1",
		Question:      "What should I inspect?",
		RetrievalMode: "hybrid",
		EvidenceLimit: 6,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Warning != vectorWarning {
		t.Fatalf("warning = %v, want %v", result.Warning, vectorWarning)
	}
	if len(result.Evidence) != len(evidence) {
		t.Fatalf("evidence = %+v", result.Evidence)
	}
	if generator.instructions != AnswerSystemPrompt ||
		!strings.Contains(generator.prompt, "[3] runbooks/payment.md:4-8") {
		t.Fatalf("unexpected model request:\n%s\n%s", generator.instructions, generator.prompt)
	}
	if len(writer.answers) != 1 {
		t.Fatalf("persisted answers = %d, want 1", len(writer.answers))
	}
	record := writer.answers[0]
	if record.ID != "answer-1" ||
		record.Provider != "openai" ||
		record.Model != "test-model" ||
		record.Answer != generator.answer ||
		!record.CreatedAt.Equal(now.UTC()) {
		t.Fatalf("unexpected answer record: %+v", record)
	}
	if len(record.Evidence) != 3 ||
		len(record.ObservationIDs) != 1 ||
		record.ObservationIDs[0] != "capture-1" {
		t.Fatalf("unexpected provenance: %+v", record)
	}
}

func TestAnswerServiceDoesNotGenerateWithoutEvidence(t *testing.T) {
	writer := &recordingAnswerWriter{}
	generator := &recordingGenerator{answer: "should not be used"}
	service := NewAnswerService(
		&stubEvidenceAssembler{},
		writer,
		generator,
		AnswerServiceConfig{
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Provider:    "openai",
			Model:       "test-model",
			Now:         time.Now,
			NewRecordID: func(string, time.Time) (string, error) {
				return "answer-1", nil
			},
		},
	)

	_, err := service.Answer(context.Background(), AnswerRequest{
		IncidentID:    "incident-1",
		Question:      "What failed?",
		RetrievalMode: "lexical",
	})
	if err == nil || !strings.Contains(err.Error(), "no relevant evidence") {
		t.Fatalf("error = %v", err)
	}
	if generator.calls != 0 || len(writer.answers) != 0 {
		t.Fatalf("unexpected side effects: generator=%d answers=%d", generator.calls, len(writer.answers))
	}
}

func TestAnswerServiceRejectsEvidenceBeyondContextBudget(t *testing.T) {
	writer := &recordingAnswerWriter{}
	generator := &recordingGenerator{answer: "should not be used"}
	service := NewAnswerService(
		&stubEvidenceAssembler{bundle: Bundle{Evidence: []domain.SearchResult{{
			ChunkID: "observation-large",
			Path:    "observation:large",
			Content: strings.Repeat("bounded observation ", 100),
		}}}},
		writer,
		generator,
		AnswerServiceConfig{
			WorkspaceID:     "workspace",
			ProjectID:       "project",
			Provider:        "openai",
			Model:           "test-model",
			MaxContextBytes: 256,
			Now:             time.Now,
			NewRecordID: func(string, time.Time) (string, error) {
				return "answer-1", nil
			},
		},
	)

	_, err := service.Answer(context.Background(), AnswerRequest{
		IncidentID:    "incident-1",
		Question:      "What failed?",
		RetrievalMode: "lexical",
	})
	if err == nil ||
		!strings.Contains(err.Error(), "incident evidence context") ||
		!strings.Contains(err.Error(), "256-byte limit") ||
		!strings.Contains(err.Error(), "smaller --limit") {
		t.Fatalf("unexpected context-budget error: %v", err)
	}
	if generator.calls != 0 || len(writer.answers) != 0 {
		t.Fatalf(
			"oversized context had side effects: generator=%d answers=%d",
			generator.calls,
			len(writer.answers),
		)
	}
}

func TestAnswerServiceHasNilWarningWhenAssemblySucceeds(t *testing.T) {
	service := NewAnswerService(
		&stubEvidenceAssembler{bundle: Bundle{Evidence: []domain.SearchResult{
			{ChunkID: "chunk-1", Path: "runbook.md", Content: "Inspect the dependency."},
		}}},
		&recordingAnswerWriter{},
		&recordingGenerator{answer: "Inspect the dependency [1]."},
		AnswerServiceConfig{
			WorkspaceID: "workspace",
			ProjectID:   "project",
			Provider:    "openai",
			Model:       "test-model",
			Now:         time.Now,
			NewRecordID: func(string, time.Time) (string, error) {
				return "answer-1", nil
			},
		},
	)

	result, err := service.Answer(context.Background(), AnswerRequest{
		IncidentID:    "incident-1",
		Question:      "What failed?",
		RetrievalMode: "lexical",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Warning != nil {
		t.Fatalf("warning = %#v, want nil", result.Warning)
	}
}

type stubEvidenceAssembler struct {
	bundle Bundle
	err    error
}

func (s *stubEvidenceAssembler) Assemble(
	context.Context,
	string,
	string,
	string,
	int,
) (Bundle, error) {
	return s.bundle, s.err
}

type recordingGenerator struct {
	answer       string
	instructions string
	prompt       string
	calls        int
}

func (g *recordingGenerator) Generate(
	_ context.Context,
	instructions string,
	prompt string,
) (string, error) {
	g.calls++
	g.instructions = instructions
	g.prompt = prompt
	return g.answer, nil
}

type recordingAnswerWriter struct {
	answers []domain.IncidentAnswer
}

func (w *recordingAnswerWriter) PutIncidentAnswer(
	_ context.Context,
	answer domain.IncidentAnswer,
) error {
	w.answers = append(w.answers, answer)
	return nil
}

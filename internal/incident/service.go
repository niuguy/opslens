package incident

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/evidence"
)

const MaxNoteBytes = 64 * 1024

type Store interface {
	Incident(
		context.Context,
		string,
		string,
		string,
	) (domain.Incident, bool, error)
	UpdateIncident(context.Context, domain.Incident) error
	TransitionIncident(context.Context, string, string, string, domain.IncidentStatus, time.Time) (domain.Incident, error)
	AddIncidentNote(context.Context, domain.IncidentNote) (domain.Incident, error)
	IncidentNotes(context.Context, string, string, string) ([]domain.IncidentNote, error)
	CreateIncidentHypothesis(context.Context, domain.IncidentHypothesis) error
	UpdateIncidentHypothesis(context.Context, domain.IncidentHypothesis) error
	IncidentHypothesis(context.Context, string, string, string, string) (domain.IncidentHypothesis, bool, error)
	ReplaceEvidenceProjection(context.Context, domain.EvidenceProjection) error
}

type RecordIDGenerator func(string, time.Time) (string, error)

type Config struct {
	WorkspaceID string
	ProjectID   string
	Now         func() time.Time
	NewRecordID RecordIDGenerator
}

type UpdateRequest struct {
	ID               string
	Title            *string
	Summary          *string
	Severity         *domain.IncidentSeverity
	AffectedServices *[]string
}

type NoteRequest struct {
	IncidentID string
	Kind       domain.IncidentNoteKind
	Body       string
}

type TransitionRequest struct {
	ID     string
	Status domain.IncidentStatus
	At     *time.Time
}

type CreateHypothesisRequest struct {
	IncidentID            string
	Status                domain.HypothesisStatus
	Claim                 string
	Rationale             string
	Confidence            float64
	SupportingEvidence    []domain.EvidenceReference
	ContradictingEvidence []domain.EvidenceReference
	AuthorType            domain.HypothesisAuthorType
	Author                string
}

type UpdateHypothesisRequest struct {
	IncidentID            string
	ID                    string
	Status                *domain.HypothesisStatus
	Claim                 *string
	Rationale             *string
	Confidence            *float64
	SupportingEvidence    *[]domain.EvidenceReference
	ContradictingEvidence *[]domain.EvidenceReference
}

type Result struct {
	Incident domain.Incident `json:"incident"`
	Warnings []string        `json:"warnings,omitempty"`
}

type NoteResult struct {
	Incident domain.Incident     `json:"incident"`
	Note     domain.IncidentNote `json:"note"`
	Warnings []string            `json:"warnings,omitempty"`
}

type HypothesisResult struct {
	Hypothesis domain.IncidentHypothesis `json:"hypothesis"`
}

type Service struct {
	store  Store
	config Config
}

func NewService(store Store, config Config) *Service {
	return &Service{store: store, config: config}
}

func (s *Service) Update(
	ctx context.Context,
	request UpdateRequest,
) (Result, error) {
	if err := s.validate(false); err != nil {
		return Result{}, err
	}
	if request.Title == nil &&
		request.Summary == nil &&
		request.Severity == nil &&
		request.AffectedServices == nil {
		return Result{}, errors.New(
			"at least one incident field must be selected for update",
		)
	}
	incident, err := s.openIncident(ctx, request.ID)
	if err != nil {
		return Result{}, err
	}
	if request.Title != nil {
		incident.Title = strings.TrimSpace(*request.Title)
		if incident.Title == "" {
			return Result{}, errors.New("incident title cannot be empty")
		}
	}
	if request.Summary != nil {
		incident.Summary = strings.TrimSpace(*request.Summary)
	}
	if request.Severity != nil {
		if *request.Severity != "" && !request.Severity.Valid() {
			return Result{}, fmt.Errorf(
				"invalid incident severity %q",
				*request.Severity,
			)
		}
		incident.Severity = *request.Severity
	}
	if request.AffectedServices != nil {
		incident.AffectedServices, err = NormalizeAffectedServices(*request.AffectedServices)
		if err != nil {
			return Result{}, err
		}
	}
	incident.UpdatedAt = s.config.Now().UTC()
	if err := s.store.UpdateIncident(ctx, incident); err != nil {
		return Result{}, err
	}
	result := Result{Incident: incident}
	result.Warnings = s.refreshEvidence(ctx, incident)
	return result, nil
}

func (s *Service) AddNote(
	ctx context.Context,
	request NoteRequest,
) (NoteResult, error) {
	if err := s.validate(true); err != nil {
		return NoteResult{}, err
	}
	request.IncidentID = strings.TrimSpace(request.IncidentID)
	request.Body = strings.TrimSpace(request.Body)
	if request.IncidentID == "" {
		return NoteResult{}, errors.New("incident ID is required")
	}
	if !request.Kind.Valid() {
		return NoteResult{}, fmt.Errorf("invalid incident note kind %q", request.Kind)
	}
	if request.Body == "" {
		return NoteResult{}, errors.New("incident note body is required")
	}
	if !utf8.ValidString(request.Body) {
		return NoteResult{}, errors.New("incident note body must be valid UTF-8")
	}
	if len(request.Body) > MaxNoteBytes {
		return NoteResult{}, errors.New("incident note body exceeds 64 KiB")
	}
	if _, err := s.openIncident(ctx, request.IncidentID); err != nil {
		return NoteResult{}, err
	}
	now := s.config.Now().UTC()
	id, err := s.config.NewRecordID("note", now)
	if err != nil {
		return NoteResult{}, fmt.Errorf("create incident note ID: %w", err)
	}
	note := domain.IncidentNote{
		ID:          id,
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
		IncidentID:  request.IncidentID,
		Kind:        request.Kind,
		Body:        request.Body,
		CreatedAt:   now,
	}
	incident, err := s.store.AddIncidentNote(ctx, note)
	if err != nil {
		return NoteResult{}, err
	}
	result := NoteResult{Incident: incident, Note: note}
	result.Warnings = s.refreshEvidence(ctx, incident)
	return result, nil
}

func (s *Service) Transition(
	ctx context.Context,
	request TransitionRequest,
) (Result, error) {
	if err := s.validate(false); err != nil {
		return Result{}, err
	}
	request.ID = strings.TrimSpace(request.ID)
	if request.ID == "" {
		return Result{}, errors.New("incident ID is required")
	}
	if !request.Status.Valid() {
		return Result{}, fmt.Errorf("invalid incident status %q", request.Status)
	}
	changedAt := s.config.Now().UTC()
	if request.At != nil {
		changedAt = request.At.UTC()
	}
	incident, err := s.store.TransitionIncident(
		ctx,
		s.config.WorkspaceID,
		s.config.ProjectID,
		request.ID,
		request.Status,
		changedAt,
	)
	if err != nil {
		return Result{}, err
	}
	result := Result{Incident: incident}
	result.Warnings = s.refreshEvidence(ctx, incident)
	return result, nil
}

func (s *Service) CreateHypothesis(
	ctx context.Context,
	request CreateHypothesisRequest,
) (HypothesisResult, error) {
	if err := s.validate(true); err != nil {
		return HypothesisResult{}, err
	}
	request.IncidentID = strings.TrimSpace(request.IncidentID)
	request.Claim = strings.TrimSpace(request.Claim)
	request.Rationale = strings.TrimSpace(request.Rationale)
	request.Author = strings.TrimSpace(request.Author)
	if request.Status == "" {
		request.Status = domain.HypothesisStatusCandidate
	}
	if request.AuthorType == "" {
		request.AuthorType = domain.HypothesisAuthorOperator
	}
	if _, err := s.openIncident(ctx, request.IncidentID); err != nil {
		return HypothesisResult{}, err
	}
	now := s.config.Now().UTC()
	id, err := s.config.NewRecordID("hypothesis", now)
	if err != nil {
		return HypothesisResult{}, fmt.Errorf("create hypothesis ID: %w", err)
	}
	hypothesis := domain.IncidentHypothesis{
		ID:                    id,
		WorkspaceID:           s.config.WorkspaceID,
		ProjectID:             s.config.ProjectID,
		IncidentID:            request.IncidentID,
		Version:               1,
		Status:                request.Status,
		Claim:                 request.Claim,
		Rationale:             request.Rationale,
		Confidence:            request.Confidence,
		SupportingEvidence:    append([]domain.EvidenceReference(nil), request.SupportingEvidence...),
		ContradictingEvidence: append([]domain.EvidenceReference(nil), request.ContradictingEvidence...),
		AuthorType:            request.AuthorType,
		Author:                request.Author,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	if err := s.store.CreateIncidentHypothesis(ctx, hypothesis); err != nil {
		return HypothesisResult{}, err
	}
	return HypothesisResult{Hypothesis: hypothesis}, nil
}

func (s *Service) UpdateHypothesis(
	ctx context.Context,
	request UpdateHypothesisRequest,
) (HypothesisResult, error) {
	if err := s.validate(false); err != nil {
		return HypothesisResult{}, err
	}
	request.IncidentID = strings.TrimSpace(request.IncidentID)
	request.ID = strings.TrimSpace(request.ID)
	if request.IncidentID == "" || request.ID == "" {
		return HypothesisResult{}, errors.New("incident and hypothesis IDs are required")
	}
	if request.Status == nil && request.Claim == nil && request.Rationale == nil &&
		request.Confidence == nil && request.SupportingEvidence == nil &&
		request.ContradictingEvidence == nil {
		return HypothesisResult{}, errors.New("at least one hypothesis field must be selected for update")
	}
	if _, err := s.openIncident(ctx, request.IncidentID); err != nil {
		return HypothesisResult{}, err
	}
	hypothesis, found, err := s.store.IncidentHypothesis(
		ctx,
		s.config.WorkspaceID,
		s.config.ProjectID,
		request.IncidentID,
		request.ID,
	)
	if err != nil {
		return HypothesisResult{}, err
	}
	if !found {
		return HypothesisResult{}, fmt.Errorf("incident hypothesis %q was not found", request.ID)
	}
	if request.Status != nil {
		hypothesis.Status = *request.Status
	}
	if request.Claim != nil {
		hypothesis.Claim = strings.TrimSpace(*request.Claim)
	}
	if request.Rationale != nil {
		hypothesis.Rationale = strings.TrimSpace(*request.Rationale)
	}
	if request.Confidence != nil {
		hypothesis.Confidence = *request.Confidence
	}
	if request.SupportingEvidence != nil {
		hypothesis.SupportingEvidence = append(
			[]domain.EvidenceReference(nil),
			(*request.SupportingEvidence)...,
		)
	}
	if request.ContradictingEvidence != nil {
		hypothesis.ContradictingEvidence = append(
			[]domain.EvidenceReference(nil),
			(*request.ContradictingEvidence)...,
		)
	}
	hypothesis.Version++
	hypothesis.UpdatedAt = s.config.Now().UTC()
	if err := s.store.UpdateIncidentHypothesis(ctx, hypothesis); err != nil {
		return HypothesisResult{}, err
	}
	return HypothesisResult{Hypothesis: hypothesis}, nil
}

func (s *Service) validate(requireIDGenerator bool) error {
	if s.store == nil ||
		s.config.Now == nil ||
		strings.TrimSpace(s.config.WorkspaceID) == "" ||
		strings.TrimSpace(s.config.ProjectID) == "" ||
		(requireIDGenerator && s.config.NewRecordID == nil) {
		return errors.New(
			"incident store, scope, clock, and required ID generator are required",
		)
	}
	return nil
}

func (s *Service) openIncident(
	ctx context.Context,
	id string,
) (domain.Incident, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.Incident{}, errors.New("incident ID is required")
	}
	incident, found, err := s.store.Incident(
		ctx,
		s.config.WorkspaceID,
		s.config.ProjectID,
		id,
	)
	if err != nil {
		return domain.Incident{}, err
	}
	if !found {
		return domain.Incident{}, fmt.Errorf("incident %q was not found", id)
	}
	if !incident.Status.Mutable() {
		return domain.Incident{}, fmt.Errorf(
			"incident %q is already %s",
			id,
			incident.Status,
		)
	}
	return incident, nil
}

func (s *Service) refreshEvidence(
	ctx context.Context,
	incident domain.Incident,
) []string {
	notes, err := s.store.IncidentNotes(
		ctx,
		incident.WorkspaceID,
		incident.ProjectID,
		incident.ID,
	)
	if err != nil {
		return []string{fmt.Sprintf("read incident notes for search evidence: %v", err)}
	}
	if err := s.store.ReplaceEvidenceProjection(
		ctx,
		evidence.Incident(incident, notes...),
	); err != nil {
		return []string{fmt.Sprintf("refresh incident search evidence: %v", err)}
	}
	return nil
}

func NormalizeAffectedServices(values []string) ([]string, error) {
	if len(values) > 100 {
		return nil, errors.New("incident cannot reference more than 100 affected services")
	}
	seen := make(map[string]struct{}, len(values))
	services := make([]string, 0, len(values))
	for _, value := range values {
		for _, candidate := range strings.Split(value, ",") {
			service := strings.TrimSpace(candidate)
			if service == "" {
				continue
			}
			if len(service) > 256 {
				return nil, errors.New(
					"incident affected services must be at most 256 bytes",
				)
			}
			if _, exists := seen[service]; exists {
				continue
			}
			seen[service] = struct{}{}
			services = append(services, service)
		}
	}
	if len(services) > 100 {
		return nil, errors.New("incident cannot reference more than 100 affected services")
	}
	return services, nil
}

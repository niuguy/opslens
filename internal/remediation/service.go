package remediation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/evidence"
)

type Store interface {
	RemediationIssue(
		context.Context,
		string,
		string,
		string,
	) (domain.RemediationIssue, bool, error)
	UpdateRemediationIssue(context.Context, domain.RemediationIssue) error
	ReplaceEvidenceProjection(context.Context, domain.EvidenceProjection) error
}

type Config struct {
	WorkspaceID string
	ProjectID   string
	Now         func() time.Time
}

type UpdateRequest struct {
	ID          string
	Kind        *domain.RemediationIssueKind
	Title       *string
	Description *string
}

type CloseRequest struct {
	ID          string
	Description *string
	ClosedAt    *time.Time
}

type Result struct {
	Issue    domain.RemediationIssue `json:"issue"`
	Warnings []string                `json:"warnings,omitempty"`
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
	if err := s.validate(); err != nil {
		return Result{}, err
	}
	if request.Kind == nil && request.Title == nil && request.Description == nil {
		return Result{}, errors.New(
			"at least one remediation issue field must be selected for update",
		)
	}
	issue, err := s.openIssue(ctx, request.ID)
	if err != nil {
		return Result{}, err
	}
	if request.Kind != nil {
		if !request.Kind.Valid() {
			return Result{}, fmt.Errorf("invalid remediation issue kind %q", *request.Kind)
		}
		issue.Kind = *request.Kind
	}
	if request.Title != nil {
		issue.Title = strings.TrimSpace(*request.Title)
		if issue.Title == "" {
			return Result{}, errors.New("remediation issue title cannot be empty")
		}
	}
	if request.Description != nil {
		issue.Description = strings.TrimSpace(*request.Description)
	}
	issue.UpdatedAt = s.config.Now().UTC()
	return s.persist(ctx, issue)
}

func (s *Service) Close(
	ctx context.Context,
	request CloseRequest,
) (Result, error) {
	if err := s.validate(); err != nil {
		return Result{}, err
	}
	issue, err := s.openIssue(ctx, request.ID)
	if err != nil {
		return Result{}, err
	}
	if request.Description != nil {
		issue.Description = strings.TrimSpace(*request.Description)
	}
	closedAt := s.config.Now().UTC()
	if request.ClosedAt != nil {
		closedAt = request.ClosedAt.UTC()
	}
	issue.Status = domain.RemediationIssueStatusClosed
	issue.UpdatedAt = closedAt
	issue.ClosedAt = &closedAt
	return s.persist(ctx, issue)
}

func (s *Service) validate() error {
	if s.store == nil ||
		s.config.Now == nil ||
		strings.TrimSpace(s.config.WorkspaceID) == "" ||
		strings.TrimSpace(s.config.ProjectID) == "" {
		return errors.New(
			"remediation issue store, scope, and clock are required",
		)
	}
	return nil
}

func (s *Service) openIssue(
	ctx context.Context,
	id string,
) (domain.RemediationIssue, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.RemediationIssue{}, errors.New("remediation issue ID is required")
	}
	issue, found, err := s.store.RemediationIssue(
		ctx,
		s.config.WorkspaceID,
		s.config.ProjectID,
		id,
	)
	if err != nil {
		return domain.RemediationIssue{}, err
	}
	if !found {
		return domain.RemediationIssue{}, fmt.Errorf(
			"remediation issue %q was not found",
			id,
		)
	}
	if issue.Status != domain.RemediationIssueStatusOpen {
		return domain.RemediationIssue{}, fmt.Errorf(
			"remediation issue %q is already %s",
			id,
			issue.Status,
		)
	}
	return issue, nil
}

func (s *Service) persist(
	ctx context.Context,
	issue domain.RemediationIssue,
) (Result, error) {
	if err := s.store.UpdateRemediationIssue(ctx, issue); err != nil {
		return Result{}, err
	}
	result := Result{Issue: issue}
	if err := s.store.ReplaceEvidenceProjection(
		ctx,
		evidence.RemediationIssue(issue),
	); err != nil {
		result.Warnings = append(
			result.Warnings,
			fmt.Sprintf("refresh remediation search evidence: %v", err),
		)
	}
	return result, nil
}

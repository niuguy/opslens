package investigation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/evidence"
)

const OutcomeChoicePrompt = `What would you like to record?
1. Keep this investigation as a session only
2. Record an incident
3. Create a remediation issue
4. Record both an incident and a remediation issue

Reply with 1-4, or type a follow-up question to continue investigating.`

type ResolutionStore interface {
	InvestigationSession(
		context.Context,
		string,
		string,
		string,
	) (domain.InvestigationSession, bool, error)
	InvestigationMessages(
		context.Context,
		string,
		string,
		string,
	) ([]domain.InvestigationMessage, error)
	Incident(
		context.Context,
		string,
		string,
		string,
	) (domain.Incident, bool, error)
	ResolveInvestigationSession(context.Context, domain.InvestigationResolution) error
	ReplaceEvidenceProjection(context.Context, domain.EvidenceProjection) error
}

type ResolutionConfig struct {
	WorkspaceID string
	ProjectID   string
	Now         func() time.Time
	NewRecordID RecordIDGenerator
}

type ResolutionRequest struct {
	SessionID      string                      `json:"sessionId"`
	SessionOnly    bool                        `json:"sessionOnly,omitempty"`
	RecordIncident bool                        `json:"recordIncident,omitempty"`
	IssueKind      domain.RemediationIssueKind `json:"issueKind,omitempty"`
	Title          string                      `json:"title,omitempty"`
	Summary        string                      `json:"summary,omitempty"`
	IncidentID     string                      `json:"incidentId,omitempty"`
	IssueID        string                      `json:"issueId,omitempty"`
	IncidentStart  *time.Time                  `json:"incidentStart,omitempty"`
}

type ResolutionResult struct {
	Session  domain.InvestigationSession   `json:"session"`
	Incident *domain.Incident              `json:"incident,omitempty"`
	Issue    *domain.RemediationIssue      `json:"issue,omitempty"`
	Outcomes []domain.InvestigationOutcome `json:"outcomes"`
	Warnings []string                      `json:"warnings,omitempty"`
}

type ResolutionService struct {
	store  ResolutionStore
	config ResolutionConfig
}

func NewResolutionService(
	store ResolutionStore,
	config ResolutionConfig,
) *ResolutionService {
	return &ResolutionService{store: store, config: config}
}

func (s *ResolutionService) Resolve(
	ctx context.Context,
	request ResolutionRequest,
) (ResolutionResult, error) {
	if s.store == nil ||
		s.config.Now == nil ||
		s.config.NewRecordID == nil ||
		strings.TrimSpace(s.config.WorkspaceID) == "" ||
		strings.TrimSpace(s.config.ProjectID) == "" {
		return ResolutionResult{}, errors.New(
			"investigation resolution store, scope, clock, and ID generator are required",
		)
	}
	request.SessionID = strings.TrimSpace(request.SessionID)
	if request.SessionID == "" {
		return ResolutionResult{}, errors.New("investigation session ID is required")
	}
	hasOutcome := request.RecordIncident || request.IssueKind != ""
	if request.SessionOnly == hasOutcome {
		return ResolutionResult{}, errors.New(
			"choose session-only or at least one incident/remediation outcome",
		)
	}
	if request.IssueKind != "" && !request.IssueKind.Valid() {
		return ResolutionResult{}, fmt.Errorf(
			"invalid remediation issue kind %q",
			request.IssueKind,
		)
	}
	session, found, err := s.store.InvestigationSession(
		ctx,
		s.config.WorkspaceID,
		s.config.ProjectID,
		request.SessionID,
	)
	if err != nil {
		return ResolutionResult{}, err
	}
	if !found {
		return ResolutionResult{}, fmt.Errorf(
			"investigation session %q was not found",
			request.SessionID,
		)
	}
	if session.Status != domain.InvestigationSessionActive {
		return ResolutionResult{}, fmt.Errorf(
			"investigation session %q is not active",
			request.SessionID,
		)
	}
	messages, err := s.store.InvestigationMessages(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		return ResolutionResult{}, err
	}
	now := s.config.Now().UTC()
	title := strings.TrimSpace(request.Title)
	if title == "" {
		title = strings.TrimSpace(session.Title)
	}
	if title == "" {
		return ResolutionResult{}, errors.New(
			"resolution title is required because the session has no title",
		)
	}
	summary := strings.TrimSpace(request.Summary)
	if summary == "" {
		summary = latestSessionText(messages, domain.SessionMessageAssistant)
	}
	if summary == "" {
		summary = latestSessionText(messages, domain.SessionMessageUser)
	}
	resolution := domain.InvestigationResolution{
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		CompletedAt: now,
	}
	createdIncident := false
	var linkedIncident *domain.Incident
	if request.RecordIncident {
		requestedID := strings.TrimSpace(request.IncidentID)
		if session.IncidentID != "" &&
			requestedID != "" &&
			requestedID != session.IncidentID {
			return ResolutionResult{}, fmt.Errorf(
				"investigation session %q is already linked to incident %q",
				session.ID,
				session.IncidentID,
			)
		}
		id := requestedID
		if id == "" {
			id = session.IncidentID
		}
		if id != "" {
			existing, found, err := s.store.Incident(
				ctx,
				session.WorkspaceID,
				session.ProjectID,
				id,
			)
			if err != nil {
				return ResolutionResult{}, err
			}
			if found {
				if !existing.Status.Active() {
					return ResolutionResult{}, fmt.Errorf(
						"incident %q is %s; investigations can only attach to active incidents",
						id,
						existing.Status,
					)
				}
				if request.IncidentStart != nil {
					return ResolutionResult{}, errors.New(
						"--start cannot be used when attaching to an existing incident",
					)
				}
				resolution.ExistingIncidentID = id
				linkedIncident = &existing
			} else if session.IncidentID != "" {
				return ResolutionResult{}, fmt.Errorf(
					"linked incident %q was not found",
					session.IncidentID,
				)
			}
		}
		if linkedIncident == nil {
			if id == "" {
				id, err = s.config.NewRecordID("incident", now)
				if err != nil {
					return ResolutionResult{}, fmt.Errorf("create incident ID: %w", err)
				}
			}
			startedAt := session.CreatedAt
			if request.IncidentStart != nil {
				startedAt = request.IncidentStart.UTC()
			}
			resolution.Incident = &domain.Incident{
				ID:              id,
				WorkspaceID:     session.WorkspaceID,
				ProjectID:       session.ProjectID,
				Status:          domain.IncidentStatusInvestigating,
				Title:           title,
				Summary:         summary,
				StartedAt:       startedAt,
				UpdatedAt:       now,
				StatusChangedAt: startedAt,
			}
			linkedIncident = resolution.Incident
			createdIncident = true
		}
	}
	if request.IssueKind != "" {
		id := strings.TrimSpace(request.IssueID)
		if id == "" {
			id, err = s.config.NewRecordID("issue", now)
			if err != nil {
				return ResolutionResult{}, fmt.Errorf(
					"create remediation issue ID: %w",
					err,
				)
			}
		}
		resolution.Issue = &domain.RemediationIssue{
			ID:          id,
			WorkspaceID: session.WorkspaceID,
			ProjectID:   session.ProjectID,
			Kind:        request.IssueKind,
			Status:      domain.RemediationIssueStatusOpen,
			Title:       title,
			Description: summary,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
	}
	if err := s.store.ResolveInvestigationSession(ctx, resolution); err != nil {
		return ResolutionResult{}, err
	}
	completedAt := now
	session.Status = domain.InvestigationSessionCompleted
	session.UpdatedAt = now
	session.CompletedAt = &completedAt
	if linkedIncident != nil {
		session.IncidentID = linkedIncident.ID
	}
	result := ResolutionResult{
		Session:  session,
		Incident: linkedIncident,
		Issue:    resolution.Issue,
		Outcomes: []domain.InvestigationOutcome{},
	}
	if linkedIncident != nil {
		result.Outcomes = append(result.Outcomes, domain.InvestigationOutcome{
			WorkspaceID: session.WorkspaceID,
			ProjectID:   session.ProjectID,
			SessionID:   session.ID,
			Kind:        domain.InvestigationOutcomeIncident,
			OutcomeID:   linkedIncident.ID,
			CreatedAt:   now,
		})
	}
	if createdIncident {
		if err := s.store.ReplaceEvidenceProjection(
			ctx,
			evidence.Incident(*linkedIncident),
		); err != nil {
			result.Warnings = append(
				result.Warnings,
				fmt.Sprintf("refresh incident search evidence: %v", err),
			)
		}
	}
	if resolution.Issue != nil {
		result.Outcomes = append(result.Outcomes, domain.InvestigationOutcome{
			WorkspaceID:    session.WorkspaceID,
			ProjectID:      session.ProjectID,
			SessionID:      session.ID,
			Kind:           domain.InvestigationOutcomeRemediationIssue,
			OutcomeID:      resolution.Issue.ID,
			IssueKind:      string(resolution.Issue.Kind),
			TargetProvider: "local",
			CreatedAt:      now,
		})
		if err := s.store.ReplaceEvidenceProjection(
			ctx,
			evidence.RemediationIssue(*resolution.Issue),
		); err != nil {
			result.Warnings = append(
				result.Warnings,
				fmt.Sprintf("refresh remediation search evidence: %v", err),
			)
		}
	}
	return result, nil
}

func latestSessionText(
	messages []domain.InvestigationMessage,
	role domain.SessionMessageRole,
) string {
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role != role {
			continue
		}
		var parts []string
		for _, content := range messages[index].Content {
			if content.Type == domain.SessionContentText &&
				strings.TrimSpace(content.Text) != "" {
				parts = append(parts, strings.TrimSpace(content.Text))
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	return ""
}

package investigation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

type SessionStarterStore interface {
	StartInvestigationSession(
		context.Context,
		domain.InvestigationSession,
		domain.InvestigationMessage,
	) error
	Incident(
		context.Context,
		string,
		string,
		string,
	) (domain.Incident, bool, error)
}

type SessionStartConfig struct {
	WorkspaceID string
	ProjectID   string
	Provider    string
	Model       string
	IncidentID  string
	Now         func() time.Time
	NewRecordID RecordIDGenerator
}

type SessionStartService struct {
	store  SessionStarterStore
	config SessionStartConfig
}

type SessionInputResult struct {
	Session domain.InvestigationSession `json:"session"`
	Message domain.InvestigationMessage `json:"message"`
	Intake  Intake                      `json:"intake"`
}

type SessionStartResult = SessionInputResult

func NewSessionStartService(
	store SessionStarterStore,
	config SessionStartConfig,
) *SessionStartService {
	return &SessionStartService{store: store, config: config}
}

func (s *SessionStartService) Start(
	ctx context.Context,
	raw string,
	title string,
) (SessionStartResult, error) {
	if s.store == nil ||
		s.config.Now == nil ||
		s.config.NewRecordID == nil ||
		strings.TrimSpace(s.config.WorkspaceID) == "" ||
		strings.TrimSpace(s.config.ProjectID) == "" ||
		strings.TrimSpace(s.config.Provider) == "" ||
		strings.TrimSpace(s.config.Model) == "" {
		return SessionStartResult{}, errors.New(
			"investigation session store, scope, model, clock, and ID generator are required",
		)
	}
	intake, err := NormalizeIntake(raw)
	if err != nil {
		return SessionStartResult{}, err
	}
	incidentID := strings.TrimSpace(s.config.IncidentID)
	if incidentID != "" {
		incident, found, err := s.store.Incident(
			ctx,
			s.config.WorkspaceID,
			s.config.ProjectID,
			incidentID,
		)
		if err != nil {
			return SessionStartResult{}, fmt.Errorf("read incident %q: %w", incidentID, err)
		}
		if !found {
			return SessionStartResult{}, fmt.Errorf("incident %q was not found", incidentID)
		}
		if incident.Status != domain.IncidentStatusOpen {
			return SessionStartResult{}, fmt.Errorf(
				"incident %q is %s; investigations can only attach to open incidents",
				incidentID,
				incident.Status,
			)
		}
	}
	now := s.config.Now().UTC()
	sessionID, err := s.config.NewRecordID("session", now)
	if err != nil {
		return SessionStartResult{}, fmt.Errorf("create investigation session ID: %w", err)
	}
	messageID, err := s.config.NewRecordID("message", now)
	if err != nil {
		return SessionStartResult{}, fmt.Errorf("create investigation message ID: %w", err)
	}
	if strings.TrimSpace(title) == "" {
		title = intake.Title
	}
	session := domain.InvestigationSession{
		ID:          sessionID,
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
		IncidentID:  incidentID,
		Status:      domain.InvestigationSessionActive,
		Title:       strings.TrimSpace(title),
		Provider:    s.config.Provider,
		Model:       s.config.Model,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	message := domain.InvestigationMessage{
		ID:          messageID,
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
		SessionID:   sessionID,
		Sequence:    0,
		Role:        domain.SessionMessageUser,
		Content: []domain.SessionContent{{
			Type: domain.SessionContentText,
			Text: intake.Text,
		}},
		CreatedAt: now,
	}
	if err := s.store.StartInvestigationSession(ctx, session, message); err != nil {
		return SessionStartResult{}, fmt.Errorf("start investigation session: %w", err)
	}
	return SessionStartResult{
		Session: session,
		Message: message,
		Intake:  intake,
	}, nil
}

type SessionFollowUpStore interface {
	InvestigationSession(
		context.Context,
		string,
		string,
		string,
	) (domain.InvestigationSession, bool, error)
	AppendInvestigationUserMessage(
		context.Context,
		domain.InvestigationMessage,
	) (domain.InvestigationSession, domain.InvestigationMessage, error)
}

type SessionFollowUpConfig struct {
	WorkspaceID string
	ProjectID   string
	Provider    string
	Model       string
	Now         func() time.Time
	NewRecordID RecordIDGenerator
}

type SessionFollowUpService struct {
	store  SessionFollowUpStore
	config SessionFollowUpConfig
}

func NewSessionFollowUpService(
	store SessionFollowUpStore,
	config SessionFollowUpConfig,
) *SessionFollowUpService {
	return &SessionFollowUpService{store: store, config: config}
}

func (s *SessionFollowUpService) Append(
	ctx context.Context,
	sessionID string,
	raw string,
) (SessionInputResult, error) {
	sessionID = strings.TrimSpace(sessionID)
	if s.store == nil ||
		s.config.Now == nil ||
		s.config.NewRecordID == nil ||
		strings.TrimSpace(s.config.WorkspaceID) == "" ||
		strings.TrimSpace(s.config.ProjectID) == "" ||
		strings.TrimSpace(s.config.Provider) == "" ||
		strings.TrimSpace(s.config.Model) == "" {
		return SessionInputResult{}, errors.New(
			"investigation follow-up store, scope, model, clock, and ID generator are required",
		)
	}
	if sessionID == "" {
		return SessionInputResult{}, errors.New("investigation session ID is required")
	}
	intake, err := NormalizeIntake(raw)
	if err != nil {
		return SessionInputResult{}, err
	}
	session, found, err := s.store.InvestigationSession(
		ctx,
		s.config.WorkspaceID,
		s.config.ProjectID,
		sessionID,
	)
	if err != nil {
		return SessionInputResult{}, err
	}
	if !found {
		return SessionInputResult{}, fmt.Errorf(
			"investigation session %q was not found",
			sessionID,
		)
	}
	if session.Status != domain.InvestigationSessionActive {
		return SessionInputResult{}, fmt.Errorf(
			"investigation session %q is not active",
			sessionID,
		)
	}
	if session.Provider != s.config.Provider || session.Model != s.config.Model {
		return SessionInputResult{}, fmt.Errorf(
			"investigation session %q uses %s/%s, but the configured agent is %s/%s",
			sessionID,
			session.Provider,
			session.Model,
			s.config.Provider,
			s.config.Model,
		)
	}
	now := s.config.Now().UTC()
	messageID, err := s.config.NewRecordID("message", now)
	if err != nil {
		return SessionInputResult{}, fmt.Errorf(
			"create investigation follow-up message ID: %w",
			err,
		)
	}
	message := domain.InvestigationMessage{
		ID:          messageID,
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Role:        domain.SessionMessageUser,
		Content: []domain.SessionContent{{
			Type: domain.SessionContentText,
			Text: intake.Text,
		}},
		CreatedAt: now,
	}
	session, message, err = s.store.AppendInvestigationUserMessage(ctx, message)
	if err != nil {
		return SessionInputResult{}, fmt.Errorf(
			"append investigation follow-up: %w",
			err,
		)
	}
	return SessionInputResult{
		Session: session,
		Message: message,
		Intake:  intake,
	}, nil
}

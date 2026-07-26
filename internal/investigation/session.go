package investigation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/feng/opslens/internal/domain"
)

type SessionStarterStore interface {
	StartInvestigationSession(
		context.Context,
		domain.InvestigationSession,
		domain.InvestigationMessage,
	) error
}

type SessionStartConfig struct {
	WorkspaceID string
	ProjectID   string
	Provider    string
	Model       string
	Now         func() time.Time
	NewRecordID RecordIDGenerator
}

type SessionStartService struct {
	store  SessionStarterStore
	config SessionStartConfig
}

type SessionStartResult struct {
	Session domain.InvestigationSession `json:"session"`
	Message domain.InvestigationMessage `json:"message"`
	Intake  Intake                      `json:"intake"`
}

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

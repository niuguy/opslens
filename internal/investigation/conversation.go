package investigation

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/model"
)

// ConversationStore is the provider-neutral persistence boundary required by
// an interactive investigation. The same implementation backs one-shot CLI
// turns and a long-lived terminal conversation.
type ConversationStore interface {
	SessionStarterStore
	SessionFollowUpStore
	AgentRunStore
	InvestigationToolExecutions(context.Context, string, string, string) ([]domain.InvestigationToolExecution, error)
}

type ConversationConfig struct {
	WorkspaceID string
	ProjectID   string
	Provider    string
	Model       string
	IncidentID  string
	Runner      RunnerConfig
}

type Conversation struct {
	store  ConversationStore
	agent  model.AgentModel
	tools  []AgentTool
	config ConversationConfig
}

type ConversationTurn struct {
	SessionInputResult
	Run RunResult `json:"run"`
}

type ConversationHistory struct {
	Session    domain.InvestigationSession         `json:"session"`
	Messages   []domain.InvestigationMessage       `json:"messages"`
	Executions []domain.InvestigationToolExecution `json:"toolExecutions"`
}

func NewConversation(
	store ConversationStore,
	agent model.AgentModel,
	tools []AgentTool,
	config ConversationConfig,
) *Conversation {
	return &Conversation{store: store, agent: agent, tools: tools, config: config}
}

// Submit appends one user turn and runs the bounded ReAct cycle until the model
// returns an answer. An empty session ID starts a new durable conversation.
func (c *Conversation) Submit(
	ctx context.Context,
	sessionID string,
	raw string,
	title string,
	events AgentEventSink,
) (ConversationTurn, error) {
	if c == nil || c.store == nil || c.agent == nil {
		return ConversationTurn{}, errors.New("investigation conversation store and agent are required")
	}
	var input SessionInputResult
	var err error
	if strings.TrimSpace(sessionID) == "" {
		input, err = NewSessionStartService(c.store, SessionStartConfig{
			WorkspaceID: c.config.WorkspaceID,
			ProjectID:   c.config.ProjectID,
			Provider:    c.config.Provider,
			Model:       c.config.Model,
			IncidentID:  c.config.IncidentID,
			Now:         c.config.Runner.Now,
			NewRecordID: c.config.Runner.NewRecordID,
		}).Start(ctx, raw, title)
	} else {
		if strings.TrimSpace(title) != "" {
			return ConversationTurn{}, errors.New("title cannot be changed when resuming a session")
		}
		input, err = NewSessionFollowUpService(c.store, SessionFollowUpConfig{
			WorkspaceID: c.config.WorkspaceID,
			ProjectID:   c.config.ProjectID,
			Provider:    c.config.Provider,
			Model:       c.config.Model,
			Now:         c.config.Runner.Now,
			NewRecordID: c.config.Runner.NewRecordID,
		}).Append(ctx, sessionID, raw)
	}
	if err != nil {
		return ConversationTurn{}, err
	}
	runnerConfig := c.config.Runner
	runnerConfig.EventSink = events
	if input.Session.IncidentID != "" {
		incident, found, err := c.store.Incident(
			ctx,
			input.Session.WorkspaceID,
			input.Session.ProjectID,
			input.Session.IncidentID,
		)
		if err != nil {
			return ConversationTurn{SessionInputResult: input}, err
		}
		if !found {
			return ConversationTurn{SessionInputResult: input}, fmt.Errorf(
				"linked incident %q was not found",
				input.Session.IncidentID,
			)
		}
		runnerConfig.Incident = &incident
	}
	run, err := NewRunner(c.agent, c.store, c.tools, runnerConfig).Run(ctx, input.Session)
	if err != nil {
		return ConversationTurn{SessionInputResult: input}, err
	}
	return ConversationTurn{SessionInputResult: input, Run: run}, nil
}

func (c *Conversation) History(
	ctx context.Context,
	sessionID string,
) (ConversationHistory, error) {
	if c == nil || c.store == nil {
		return ConversationHistory{}, errors.New("investigation conversation store is required")
	}
	session, found, err := c.store.InvestigationSession(
		ctx,
		c.config.WorkspaceID,
		c.config.ProjectID,
		strings.TrimSpace(sessionID),
	)
	if err != nil {
		return ConversationHistory{}, err
	}
	if !found {
		return ConversationHistory{}, errors.New("investigation session was not found")
	}
	messages, err := c.store.InvestigationMessages(
		ctx,
		c.config.WorkspaceID,
		c.config.ProjectID,
		session.ID,
	)
	if err != nil {
		return ConversationHistory{}, err
	}
	executions, err := c.store.InvestigationToolExecutions(
		ctx,
		c.config.WorkspaceID,
		c.config.ProjectID,
		session.ID,
	)
	if err != nil {
		return ConversationHistory{}, err
	}
	return ConversationHistory{
		Session:    session,
		Messages:   messages,
		Executions: executions,
	}, nil
}

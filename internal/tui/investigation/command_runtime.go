package investigationtui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/investigation"
)

func (m model) runChatCommand(input chatInput) (tea.Model, tea.Cmd) {
	requireArgs := func(maximum int) error {
		if len(input.args) > maximum {
			return fmt.Errorf("/%s accepts at most %d argument(s)", input.command, maximum)
		}
		return nil
	}
	switch input.command {
	case chatCommandExit:
		if err := requireArgs(0); err != nil {
			return m.commandError(err)
		}
		return m, tea.Quit
	case chatCommandHelp:
		if err := requireArgs(0); err != nil {
			return m.commandError(err)
		}
		m.entries = append(m.entries, transcriptEntry{role: "system", text: chatCommandHelpText()})
		m.input.Reset()
		m.status = "Ready"
		m.refreshViewport()
		return m, nil
	case chatCommandNew:
		if err := requireArgs(0); err != nil {
			return m.commandError(err)
		}
		m.sessionID = ""
		m.title = ""
		m.entries = []transcriptEntry{{
			role: "system",
			text: "Started a blank investigation. The previous session remains saved.",
		}}
		m.outcome = outcomeNone
		m.withIncident = false
		m.resolution = nil
		m.pendingIngest = nil
		m.pendingAction = nil
		m.input.Reset()
		m.input.Placeholder = "Describe the symptom or paste evidence…"
		m.status = "New investigation"
		m.refreshViewport()
		return m, nil
	case chatCommandResume:
		if err := requireArgs(1); err != nil {
			return m.commandError(err)
		}
		id := "latest"
		if len(input.args) == 1 {
			id = input.args[0]
		}
		m.input.Reset()
		m.input.Blur()
		m.busy = true
		m.status = "Loading investigation…"
		return m, func() tea.Msg {
			history, err := m.backend.History(m.ctx, id)
			return historyLoadedMsg{history: history, resume: true, err: err}
		}
	case chatCommandSessions:
		if err := requireArgs(0); err != nil {
			return m.commandError(err)
		}
		m.input.Reset()
		m.input.Blur()
		m.busy = true
		m.status = "Loading investigations…"
		return m, func() tea.Msg {
			sessions, err := m.backend.RecentSessions(m.ctx, 20)
			return sessionsLoadedMsg{sessions: sessions, err: err}
		}
	case chatCommandShow:
		if err := requireArgs(1); err != nil {
			return m.commandError(err)
		}
		id := m.sessionID
		if len(input.args) == 1 {
			id = input.args[0]
		}
		if id == "" {
			id = "latest"
		}
		m.input.Reset()
		m.input.Blur()
		m.busy = true
		m.status = "Loading investigation details…"
		return m, func() tea.Msg {
			history, err := m.backend.History(m.ctx, id)
			return historyLoadedMsg{history: history, err: err}
		}
	case chatCommandRecord:
		if err := requireArgs(0); err != nil {
			return m.commandError(err)
		}
		if m.sessionID == "" {
			return m.commandError(fmt.Errorf("start an investigation before recording an outcome"))
		}
		m.entries = append(m.entries, transcriptEntry{
			role: "system",
			text: investigation.OutcomeChoicePrompt,
		})
		m.outcome = outcomeChoice
		m.input.Reset()
		m.input.Placeholder = "Choose 1-4, or type a follow-up question…"
		m.status = "Choose an investigation outcome"
		m.refreshViewport()
		return m, nil
	case chatCommandDoctor,
		chatCommandStats,
		chatCommandCatalog,
		chatCommandPlaybooks,
		chatCommandIncidents,
		chatCommandIssues:
		maximum := 0
		if input.command == chatCommandPlaybooks ||
			input.command == chatCommandIncidents ||
			input.command == chatCommandIssues {
			maximum = 1
		}
		if err := requireArgs(maximum); err != nil {
			return m.commandError(err)
		}
		m.input.Reset()
		m.input.Blur()
		m.busy = true
		m.status = fmt.Sprintf("Running /%s…", input.command)
		request := LocalCommandRequest{
			Name: string(input.command),
			Args: append([]string(nil), input.args...),
		}
		return m, m.executeLocalCommand(request)
	case chatCommandIngest:
		if err := requireArgs(1); err != nil {
			return m.commandError(err)
		}
		m.input.Reset()
		m.input.Blur()
		m.busy = true
		m.status = "Previewing ingestion selection…"
		request := LocalCommandRequest{
			Name: "ingest-preview",
			Args: append([]string(nil), input.args...),
		}
		return m, m.executeLocalCommand(request)
	case chatCommandNote:
		if m.sessionID == "" {
			return m.commandError(fmt.Errorf("start or resume an investigation before adding a note"))
		}
		if len(input.args) == 0 {
			return m.commandError(fmt.Errorf("usage: /note [observation|decision|mitigation|action] <text>"))
		}
		kind := string(domain.IncidentNoteObservation)
		bodyArgs := input.args
		candidate := domain.IncidentNoteKind(strings.ToLower(input.args[0]))
		if candidate.Valid() {
			kind = string(candidate)
			bodyArgs = input.args[1:]
		}
		body := strings.TrimSpace(strings.Join(bodyArgs, " "))
		if body == "" {
			return m.commandError(fmt.Errorf("incident note text is required"))
		}
		m.input.Reset()
		m.input.Blur()
		m.busy = true
		m.status = "Preparing incident note…"
		request := LocalCommandRequest{
			Name: "note-preview",
			Args: []string{m.sessionID, kind, body},
		}
		return m, m.executeLocalCommand(request)
	case chatCommandClose:
		if len(input.args) != 2 {
			return m.commandError(fmt.Errorf("usage: /close incident|issue <id>"))
		}
		kind := strings.ToLower(input.args[0])
		if kind != "incident" && kind != "issue" {
			return m.commandError(fmt.Errorf("/close type must be incident or issue"))
		}
		m.input.Reset()
		m.input.Blur()
		m.busy = true
		m.status = "Preparing close confirmation…"
		request := LocalCommandRequest{
			Name: "close-preview",
			Args: []string{kind, input.args[1]},
		}
		return m, m.executeLocalCommand(request)
	default:
		return m.commandError(fmt.Errorf("unsupported chat command /%s", input.command))
	}
}

func (m model) executeLocalCommand(request LocalCommandRequest) tea.Cmd {
	return func() tea.Msg {
		output, err := m.backend.ExecuteLocal(m.ctx, request)
		return localCommandFinishedMsg{
			name:    request.Name,
			request: request,
			output:  output,
			err:     err,
		}
	}
}

func (m *model) restoreInputPlaceholder() {
	if m.outcome == outcomeChoice {
		m.input.Placeholder = "Choose 1-4, or type a follow-up question…"
		return
	}
	m.input.Placeholder = "Ask about the incident or paste more evidence…"
}

func (m model) commandError(err error) (tea.Model, tea.Cmd) {
	m.appendCommandError(err)
	m.input.Reset()
	m.refreshViewport()
	return m, nil
}

func (m *model) appendCommandError(err error) {
	m.lastError = err
	m.status = "Command failed"
	m.entries = append(m.entries, transcriptEntry{role: "error", text: err.Error()})
}

func (m *model) loadHistory(history investigation.ConversationHistory) {
	m.sessionID = history.Session.ID
	m.title = history.Session.Title
	m.entries = historyEntries(history)
	m.entries = append(m.entries, transcriptEntry{
		role: "system",
		text: fmt.Sprintf("Resumed investigation %s.", history.Session.ID),
	})
	m.outcome = outcomeNone
	m.withIncident = false
	m.resolution = nil
	m.pendingIngest = nil
	m.pendingAction = nil
	m.input.Reset()
	m.input.Placeholder = "Continue the investigation…"
	m.status = "Investigation resumed"
}

func formatSessionList(sessions []domain.InvestigationSession) string {
	if len(sessions) == 0 {
		return "No saved investigations."
	}
	lines := []string{fmt.Sprintf("Recent investigations (%d)", len(sessions))}
	for _, session := range sessions {
		lines = append(lines, fmt.Sprintf(
			"%s  %s  %s",
			session.ID,
			session.Status,
			session.Title,
		))
	}
	return strings.Join(lines, "\n")
}

func formatHistorySummary(history investigation.ConversationHistory) string {
	return fmt.Sprintf(
		"Investigation %s\nStatus: %s\nTitle: %s\nMessages: %d\nTool executions: %d",
		history.Session.ID,
		history.Session.Status,
		history.Session.Title,
		len(history.Messages),
		len(history.Executions),
	)
}

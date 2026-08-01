package investigationtui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/investigation"
	"github.com/niuguy/opslens/internal/tui/theme"
)

type Backend interface {
	Submit(
		context.Context,
		string,
		string,
		string,
		investigation.AgentEventSink,
	) (investigation.ConversationTurn, error)
	History(context.Context, string) (investigation.ConversationHistory, error)
	Resolve(
		context.Context,
		investigation.ResolutionRequest,
	) (investigation.ResolutionResult, error)
	RecentSessions(context.Context, int) ([]domain.InvestigationSession, error)
	ExecuteLocal(context.Context, LocalCommandRequest) (string, error)
}

type Config struct {
	SessionID   string
	InitialText string
	Title       string
	Input       io.Reader
	Output      io.Writer
}

type Result struct {
	SessionID  string
	Resolution *investigation.ResolutionResult
}

type outcomeStage uint8

const (
	outcomeNone outcomeStage = iota
	outcomeChoice
	outcomeIssueKind
	outcomeResolved
)

type transcriptEntry struct {
	role       string
	text       string
	toolCallID string
	status     domain.ToolExecutionStatus
}

type model struct {
	ctx           context.Context
	backend       Backend
	title         string
	sessionID     string
	initialText   string
	entries       []transcriptEntry
	viewport      viewport.Model
	input         textarea.Model
	width         int
	height        int
	busy          bool
	status        string
	turnCancel    context.CancelFunc
	stream        <-chan streamItem
	lastError     error
	outcome       outcomeStage
	withIncident  bool
	resolution    *investigation.ResolutionResult
	pendingIngest []string
	pendingAction *LocalCommandRequest
	commandChoice int
}

type streamStartedMsg struct {
	stream <-chan streamItem
}

type streamItem struct {
	event *investigation.AgentEvent
	turn  *investigation.ConversationTurn
	err   error
	done  bool
}

type streamItemMsg struct {
	item   streamItem
	stream <-chan streamItem
}

type resolutionFinishedMsg struct {
	result  investigation.ResolutionResult
	request investigation.ResolutionRequest
	err     error
}

type sessionsLoadedMsg struct {
	sessions []domain.InvestigationSession
	err      error
}

type historyLoadedMsg struct {
	history investigation.ConversationHistory
	resume  bool
	err     error
}

type localCommandFinishedMsg struct {
	name    string
	request LocalCommandRequest
	output  string
	err     error
}

func Run(ctx context.Context, backend Backend, config Config) (Result, error) {
	if backend == nil {
		return Result{}, fmt.Errorf("investigation chat backend is required")
	}
	history := investigation.ConversationHistory{}
	var err error
	if strings.TrimSpace(config.SessionID) != "" {
		history, err = backend.History(ctx, config.SessionID)
		if err != nil {
			return Result{}, err
		}
		if history.Session.Status != domain.InvestigationSessionActive {
			return Result{}, fmt.Errorf(
				"investigation session %q is not active",
				history.Session.ID,
			)
		}
	}
	m := newModel(ctx, backend, config, history)
	options := []tea.ProgramOption{tea.WithContext(ctx)}
	if config.Input != nil {
		options = append(options, tea.WithInput(config.Input))
	}
	if config.Output != nil {
		options = append(options, tea.WithOutput(config.Output))
	}
	program := tea.NewProgram(m, options...)
	finalModel, err := program.Run()
	if err != nil {
		return Result{}, err
	}
	final := finalModel.(model)
	return Result{SessionID: final.sessionID, Resolution: final.resolution}, nil
}

func newModel(
	ctx context.Context,
	backend Backend,
	config Config,
	history investigation.ConversationHistory,
) model {
	input := textarea.New()
	input.Placeholder = "Ask about the incident or paste more evidence…"
	input.ShowLineNumbers = false
	input.SetHeight(3)
	input.CharLimit = investigation.MaxIntakeBytes
	input.KeyMap.InsertNewline = key.NewBinding(
		key.WithKeys("ctrl+j"),
		key.WithHelp("ctrl+j", "newline"),
	)
	input.Focus()
	view := viewport.New(viewport.WithWidth(80), viewport.WithHeight(14))
	view.SoftWrap = true
	m := model{
		ctx:         ctx,
		backend:     backend,
		title:       strings.TrimSpace(config.Title),
		sessionID:   strings.TrimSpace(config.SessionID),
		initialText: strings.TrimSpace(config.InitialText),
		viewport:    view,
		input:       input,
		width:       80,
		height:      24,
		status:      "Ready",
	}
	if history.Session.ID != "" {
		m.title = history.Session.Title
		m.entries = historyEntries(history)
	}
	m.refreshViewport()
	return m
}

func (m model) Init() tea.Cmd {
	commands := []tea.Cmd{textarea.Blink}
	if m.initialText != "" {
		commands = append(commands, func() tea.Msg {
			return submitInitialMsg(m.initialText)
		})
	}
	return tea.Batch(commands...)
}

type submitInitialMsg string

func (m model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		m.width = message.Width
		m.height = message.Height
		m.resize()
		m.refreshViewport()
		return m, nil
	case submitInitialMsg:
		return m.submit(string(message))
	case streamStartedMsg:
		m.stream = message.stream
		return m, waitForStream(message.stream)
	case streamItemMsg:
		m.stream = message.stream
		if message.item.event != nil {
			m.applyAgentEvent(*message.item.event)
			m.refreshViewport()
			return m, waitForStream(message.stream)
		}
		if message.item.done {
			m.finishTurn(message.item)
			m.refreshViewport()
			return m, nil
		}
	case resolutionFinishedMsg:
		m.finishResolution(message)
		m.refreshViewport()
		return m, nil
	case sessionsLoadedMsg:
		m.busy = false
		m.input.Focus()
		if message.err != nil {
			m.appendCommandError(message.err)
		} else {
			m.entries = append(m.entries, transcriptEntry{
				role: "system",
				text: formatSessionList(message.sessions),
			})
			m.status = "Ready"
		}
		m.refreshViewport()
		return m, nil
	case historyLoadedMsg:
		m.busy = false
		m.input.Focus()
		if message.err != nil {
			m.appendCommandError(message.err)
		} else if message.resume {
			if message.history.Session.Status != domain.InvestigationSessionActive {
				m.appendCommandError(fmt.Errorf(
					"investigation session %q is %s; only active sessions can be resumed",
					message.history.Session.ID,
					message.history.Session.Status,
				))
			} else {
				m.loadHistory(message.history)
			}
		} else {
			m.entries = append(m.entries, transcriptEntry{
				role: "system",
				text: formatHistorySummary(message.history),
			})
			m.status = "Ready"
		}
		m.refreshViewport()
		return m, nil
	case localCommandFinishedMsg:
		m.busy = false
		m.input.Focus()
		if message.err != nil {
			m.appendCommandError(message.err)
		} else {
			m.entries = append(m.entries, transcriptEntry{
				role: "system",
				text: message.output,
			})
			if message.name == "ingest-preview" {
				m.pendingIngest = append([]string{}, message.request.Args...)
				m.entries = append(m.entries, transcriptEntry{
					role: "system",
					text: `Choose ingestion mode:
1. Lexical-only (no model call)
2. Lexical and embeddings
3. Cancel`,
				})
				m.input.Placeholder = "Choose 1, 2, or 3…"
				m.status = "Confirm ingestion"
			} else if message.name == "note-preview" {
				request := LocalCommandRequest{
					Name: "incident-note",
					Args: append([]string(nil), message.request.Args...),
				}
				m.pendingAction = &request
				m.entries = append(m.entries, transcriptEntry{
					role: "system",
					text: "1. Confirm note\n2. Cancel",
				})
				m.input.Placeholder = "Choose 1 or 2…"
				m.status = "Confirm incident note"
			} else if message.name == "close-preview" {
				request := LocalCommandRequest{
					Name: "close-" + message.request.Args[0],
					Args: []string{message.request.Args[1]},
				}
				m.pendingAction = &request
				m.entries = append(m.entries, transcriptEntry{
					role: "system",
					text: "1. Confirm close\n2. Cancel",
				})
				m.input.Placeholder = "Choose 1 or 2…"
				m.status = "Confirm close"
			} else {
				m.pendingIngest = nil
				m.pendingAction = nil
				m.status = fmt.Sprintf("/%s complete", message.name)
				m.restoreInputPlaceholder()
			}
		}
		m.refreshViewport()
		return m, nil
	case tea.KeyPressMsg:
		keyName := message.Keystroke()
		if keyName == "ctrl+c" {
			if m.busy && m.turnCancel != nil {
				m.status = "Cancelling current investigation…"
				m.turnCancel()
				return m, nil
			}
			return m, tea.Quit
		}
		if m.busy {
			return m, nil
		}
		suggestions := chatCommandSuggestions(m.input.Value())
		if len(suggestions) > 0 {
			switch keyName {
			case "up":
				m.commandChoice = (m.commandChoice - 1 + len(suggestions)) % len(suggestions)
				return m, nil
			case "down":
				m.commandChoice = (m.commandChoice + 1) % len(suggestions)
				return m, nil
			case "tab":
				return m.completeCommand(suggestions), nil
			case "esc":
				m.input.Reset()
				m.commandChoice = 0
				m.resize()
				return m, nil
			}
		}
		if keyName == "enter" {
			if m.outcome == outcomeResolved {
				return m, tea.Quit
			}
			if len(suggestions) > 0 && !exactChatCommand(m.input.Value()) {
				return m.completeCommand(suggestions), nil
			}
			return m.submit(m.input.Value())
		}
	}
	var command tea.Cmd
	if !m.busy {
		before := m.input.Value()
		m.input, command = m.input.Update(message)
		if m.input.Value() != before {
			m.commandChoice = 0
			m.resize()
		}
	} else {
		m.viewport, command = m.viewport.Update(message)
	}
	return m, command
}

func (m model) submit(raw string) (tea.Model, tea.Cmd) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return m, nil
	}
	parsed, err := parseChatInput(raw)
	if err != nil {
		m.appendCommandError(err)
		m.input.Reset()
		m.refreshViewport()
		return m, nil
	}
	if parsed.isCommand {
		return m.runChatCommand(parsed)
	}
	raw = parsed.literal
	switch strings.ToLower(raw) {
	case "exit", "quit":
		return m, tea.Quit
	}
	if m.pendingAction != nil {
		switch raw {
		case "1":
			request := *m.pendingAction
			m.input.Reset()
			m.input.Blur()
			m.busy = true
			m.status = "Applying confirmed change…"
			return m, m.executeLocalCommand(request)
		case "2", "cancel":
			m.pendingAction = nil
			m.input.Reset()
			m.restoreInputPlaceholder()
			m.status = "Change cancelled"
			return m, nil
		default:
			return m.commandError(fmt.Errorf("choose 1 to confirm or 2 to cancel"))
		}
	}
	if m.pendingIngest != nil {
		switch raw {
		case "1", "2":
			name := "ingest-lexical"
			if raw == "2" {
				name = "ingest-embeddings"
			}
			request := LocalCommandRequest{
				Name: name,
				Args: append([]string(nil), m.pendingIngest...),
			}
			m.input.Reset()
			m.input.Blur()
			m.busy = true
			m.status = "Ingesting selected files…"
			return m, m.executeLocalCommand(request)
		case "3", "cancel":
			m.pendingIngest = nil
			m.input.Reset()
			m.restoreInputPlaceholder()
			m.status = "Ingestion cancelled"
			return m, nil
		default:
			return m.commandError(fmt.Errorf("choose ingestion mode 1, 2, or 3"))
		}
	}
	if m.outcome == outcomeChoice {
		switch raw {
		case "1":
			return m.resolve(investigation.ResolutionRequest{SessionOnly: true})
		case "2":
			return m.resolve(investigation.ResolutionRequest{RecordIncident: true})
		case "3":
			return m.chooseIssueKind(false)
		case "4":
			return m.chooseIssueKind(true)
		default:
			if numericChoice(raw) {
				m.entries = append(m.entries, transcriptEntry{
					role: "error",
					text: "Choose 1, 2, 3, or 4—or type a follow-up question.",
				})
				m.input.Reset()
				m.refreshViewport()
				return m, nil
			}
			m.outcome = outcomeNone
			m.input.Placeholder = "Ask about the incident or paste more evidence…"
		}
	}
	if m.outcome == outcomeIssueKind {
		if raw == "5" || strings.EqualFold(raw, "back") {
			m.outcome = outcomeChoice
			m.withIncident = false
			m.entries = append(m.entries, transcriptEntry{
				role: "system",
				text: investigation.OutcomeChoicePrompt,
			})
			m.input.Reset()
			m.input.Placeholder = "Choose 1-4, or type a follow-up question…"
			m.status = "Choose an investigation outcome"
			m.refreshViewport()
			return m, nil
		}
		kind, ok := issueKindChoice(raw)
		if !ok {
			m.entries = append(m.entries, transcriptEntry{
				role: "error",
				text: "Choose issue type 1, 2, 3, or 4; choose 5 to go back.",
			})
			m.input.Reset()
			m.refreshViewport()
			return m, nil
		}
		return m.resolve(investigation.ResolutionRequest{
			RecordIncident: m.withIncident,
			IssueKind:      kind,
		})
	}
	m.entries = append(m.entries, transcriptEntry{role: "user", text: raw})
	m.input.Reset()
	m.input.Blur()
	m.busy = true
	m.lastError = nil
	m.status = "Starting investigation…"
	m.outcome = outcomeNone
	m.refreshViewport()
	turnContext, cancel := context.WithCancel(m.ctx)
	m.turnCancel = cancel
	title := m.title
	if m.sessionID != "" {
		title = ""
	}
	return m, startTurn(
		turnContext,
		m.backend,
		m.sessionID,
		raw,
		title,
	)
}

func (m model) chooseIssueKind(withIncident bool) (tea.Model, tea.Cmd) {
	m.outcome = outcomeIssueKind
	m.withIncident = withIncident
	m.entries = append(m.entries, transcriptEntry{
		role: "system",
		text: `Choose the remediation issue type:
1. Bug
2. Task
3. Follow-up
4. Problem
5. Back`,
	})
	m.input.Reset()
	m.input.Placeholder = "Choose issue type 1-4, or 5 to go back…"
	m.status = "Choose a remediation issue type"
	m.refreshViewport()
	return m, nil
}

func (m model) resolve(request investigation.ResolutionRequest) (tea.Model, tea.Cmd) {
	request.SessionID = m.sessionID
	m.busy = true
	m.input.Reset()
	m.input.Blur()
	m.status = "Recording selected outcome…"
	return m, func() tea.Msg {
		result, err := m.backend.Resolve(m.ctx, request)
		return resolutionFinishedMsg{result: result, request: request, err: err}
	}
}

func (m *model) finishResolution(message resolutionFinishedMsg) {
	m.busy = false
	if message.err != nil {
		m.lastError = message.err
		if message.request.IssueKind != "" {
			m.outcome = outcomeIssueKind
			m.withIncident = message.request.RecordIncident
			m.input.Placeholder = "Choose issue type 1-4, or 5 to go back…"
		} else {
			m.outcome = outcomeChoice
			m.input.Placeholder = "Choose 1-4, or type a follow-up question…"
		}
		m.status = "Could not record outcome; choose again"
		m.entries = append(m.entries, transcriptEntry{
			role: "error",
			text: message.err.Error(),
		})
		m.input.Focus()
		return
	}
	m.resolution = &message.result
	m.outcome = outcomeResolved
	m.status = "Outcome recorded · press Enter to exit"
	m.entries = append(m.entries, transcriptEntry{
		role: "system",
		text: resolutionSummary(message.result),
	})
	m.input.Placeholder = "Press Enter to exit"
	m.input.Focus()
}

func issueKindChoice(raw string) (domain.RemediationIssueKind, bool) {
	switch raw {
	case "1":
		return domain.RemediationIssueBug, true
	case "2":
		return domain.RemediationIssueTask, true
	case "3":
		return domain.RemediationIssueFollowUp, true
	case "4":
		return domain.RemediationIssueProblem, true
	default:
		return "", false
	}
}

func numericChoice(raw string) bool {
	for _, character := range raw {
		if character < '0' || character > '9' {
			return false
		}
	}
	return raw != ""
}

func resolutionSummary(result investigation.ResolutionResult) string {
	parts := []string{"Outcome recorded."}
	if result.Incident != nil {
		parts = append(parts, fmt.Sprintf("Incident: %s", result.Incident.ID))
	}
	if result.Issue != nil {
		parts = append(parts, fmt.Sprintf(
			"Remediation issue: %s (%s)",
			result.Issue.ID,
			result.Issue.Kind,
		))
	}
	if result.Incident == nil && result.Issue == nil {
		parts = append(parts, "Kept as a session only.")
	}
	for _, warning := range result.Warnings {
		parts = append(parts, "Warning: "+warning)
	}
	return strings.Join(parts, "\n")
}

func startTurn(
	ctx context.Context,
	backend Backend,
	sessionID string,
	raw string,
	title string,
) tea.Cmd {
	return func() tea.Msg {
		stream := make(chan streamItem, 32)
		go func() {
			turn, err := backend.Submit(ctx, sessionID, raw, title, func(event investigation.AgentEvent) {
				select {
				case stream <- streamItem{event: &event}:
				case <-ctx.Done():
				}
			})
			stream <- streamItem{turn: &turn, err: err, done: true}
			close(stream)
		}()
		return streamStartedMsg{stream: stream}
	}
}

func waitForStream(stream <-chan streamItem) tea.Cmd {
	return func() tea.Msg {
		item, ok := <-stream
		if !ok {
			return streamItemMsg{item: streamItem{done: true}, stream: stream}
		}
		return streamItemMsg{item: item, stream: stream}
	}
}

func (m *model) finishTurn(item streamItem) {
	if m.turnCancel != nil {
		m.turnCancel()
		m.turnCancel = nil
	}
	m.busy = false
	m.stream = nil
	if item.turn != nil && item.turn.Session.ID != "" {
		m.sessionID = item.turn.Session.ID
		m.title = item.turn.Session.Title
		for index := len(m.entries) - 1; index >= 0; index-- {
			if m.entries[index].role == "user" {
				m.entries[index].text = item.turn.Intake.Text
				break
			}
		}
	}
	if item.err != nil {
		m.lastError = item.err
		if errors.Is(item.err, context.Canceled) || errors.Is(item.err, context.DeadlineExceeded) {
			m.status = "Investigation cancelled; the session is saved"
		} else {
			m.status = "Investigation failed; the session is saved"
			m.entries = append(m.entries, transcriptEntry{
				role: "error",
				text: item.err.Error(),
			})
		}
	} else if item.turn != nil {
		m.entries = append(m.entries, transcriptEntry{
			role: "assistant",
			text: item.turn.Run.Text,
		})
		m.status = fmt.Sprintf(
			"Conclusion ready · choose 1-4 · %d turn(s) · %d tool call(s)",
			item.turn.Run.Turns,
			item.turn.Run.ToolCalls,
		)
		m.outcome = outcomeChoice
		m.entries = append(m.entries, transcriptEntry{
			role: "system",
			text: investigation.OutcomeChoicePrompt,
		})
		m.input.Placeholder = "Choose 1-4, or type a follow-up question…"
	} else {
		m.status = "Ready"
	}
	m.input.Focus()
}

func (m *model) applyAgentEvent(event investigation.AgentEvent) {
	switch event.Type {
	case investigation.AgentEventTurnStarted:
		m.status = fmt.Sprintf("Reasoning · turn %d/%d", event.Turn, event.MaxTurns)
	case investigation.AgentEventFinalSynthesis:
		m.status = fmt.Sprintf("Synthesizing findings · turn %d/%d", event.Turn, event.MaxTurns)
	case investigation.AgentEventToolStarted:
		m.status = "Running " + event.ToolName
		m.entries = append(m.entries, transcriptEntry{
			role:       "tool",
			text:       event.ToolName,
			toolCallID: event.ToolCallID,
			status:     domain.ToolExecutionRunning,
		})
	case investigation.AgentEventToolFinished:
		m.status = fmt.Sprintf("Finished %s · %s", event.ToolName, event.Status)
		for index := len(m.entries) - 1; index >= 0; index-- {
			if m.entries[index].toolCallID == event.ToolCallID {
				m.entries[index].status = event.Status
				break
			}
		}
	case investigation.AgentEventAnswerCompleted:
		m.status = "Finalizing answer…"
	}
}

func (m *model) resize() {
	width := max(30, m.width-4)
	m.input.SetWidth(width)
	m.input.SetHeight(3)
	m.viewport.SetWidth(width)
	m.viewport.SetHeight(max(4, m.height-11))
}

func (m *model) refreshViewport() {
	m.viewport.SetContent(renderEntries(m.entries, max(30, m.viewport.Width())))
	m.viewport.GotoBottom()
}

func (m model) View() tea.View {
	headerTitle := m.title
	if headerTitle == "" {
		headerTitle = "New investigation"
	}
	session := m.sessionID
	if session == "" {
		session = "not saved yet"
	}
	palette := m.commandPaletteView()
	var parts []string
	if palette != "" {
		parts = []string{
			theme.Context.Render("Commands"),
			palette,
			m.input.View(),
			theme.Subtle.Render("Enter select/send · ↑↓ choose · Tab complete · Esc dismiss"),
		}
	} else {
		parts = []string{
			theme.Header(headerTitle, session),
			"",
			m.viewport.View(),
			"",
			theme.Muted.Render(m.status),
			m.input.View(),
			theme.Subtle.Render("Enter send · Ctrl+J newline · Ctrl+C cancel/exit · / commands"),
		}
	}
	content := lipgloss.NewStyle().Padding(1, 2).Width(m.width).Render(strings.Join(parts, "\n"))
	view := tea.NewView(content)
	view.AltScreen = true
	view.WindowTitle = "OpsLens investigation"
	return view
}

func (m model) completeCommand(suggestions []chatCommandSpec) model {
	if len(suggestions) == 0 {
		return m
	}
	choice := m.commandChoice
	if choice < 0 || choice >= len(suggestions) {
		choice = 0
	}
	value := "/" + string(suggestions[choice].name)
	if suggestions[choice].acceptsArgs {
		value += " "
	}
	m.input.SetValue(value)
	m.commandChoice = 0
	m.resize()
	return m
}

func (m model) commandPaletteView() string {
	suggestions := chatCommandSuggestions(m.input.Value())
	if len(suggestions) == 0 {
		return ""
	}
	choice := m.commandChoice
	if choice < 0 || choice >= len(suggestions) {
		choice = 0
	}
	width := max(8, m.width-4)
	lines := make([]string, 0, len(suggestions))
	for index, command := range suggestions {
		prefix := "  "
		style := theme.Muted
		if index == choice {
			prefix = "› "
			style = theme.Agent
		}
		line := fmt.Sprintf("%-24s %s", prefix+command.usage, command.description)
		lines = append(lines, style.Render(clipPaletteLine(line, width)))
	}
	return strings.Join(lines, "\n")
}

func clipPaletteLine(line string, width int) string {
	if width <= 0 || lipgloss.Width(line) <= width {
		return line
	}
	var clipped strings.Builder
	for _, character := range line {
		candidate := clipped.String() + string(character) + "…"
		if lipgloss.Width(candidate) > width {
			break
		}
		clipped.WriteRune(character)
	}
	return strings.TrimRight(clipped.String(), " ") + "…"
}

func renderEntries(entries []transcriptEntry, width int) string {
	var rendered []string
	for _, entry := range entries {
		switch entry.role {
		case "user":
			rendered = append(rendered, theme.User.Render("You")+"\n"+entry.text)
		case "assistant":
			rendered = append(rendered, theme.Agent.Render("Agent")+"\n"+entry.text)
		case "tool":
			marker := "…"
			if entry.status == domain.ToolExecutionSucceeded {
				marker = theme.Success.Render("✓")
			} else if entry.status == domain.ToolExecutionFailed {
				marker = theme.Error.Render("✗")
			}
			rendered = append(rendered, fmt.Sprintf("  %s %s · %s", marker, entry.text, entry.status))
		case "error":
			rendered = append(rendered, theme.Error.Render("Error\n"+entry.text))
		case "system":
			rendered = append(rendered, theme.Muted.Render(entry.text))
		}
	}
	return lipgloss.NewStyle().Width(width).Render(strings.Join(rendered, "\n\n"))
}

func historyEntries(history investigation.ConversationHistory) []transcriptEntry {
	executionByCall := make(map[string]domain.InvestigationToolExecution, len(history.Executions))
	for _, execution := range history.Executions {
		executionByCall[execution.ToolCallID] = execution
	}
	var entries []transcriptEntry
	for _, message := range history.Messages {
		for _, content := range message.Content {
			switch content.Type {
			case domain.SessionContentText:
				role := string(message.Role)
				if role == string(domain.SessionMessageTool) {
					continue
				}
				entries = append(entries, transcriptEntry{role: role, text: content.Text})
			case domain.SessionContentToolCall:
				execution := executionByCall[content.ToolCallID]
				entries = append(entries, transcriptEntry{
					role:       "tool",
					text:       content.ToolName,
					toolCallID: content.ToolCallID,
					status:     execution.Status,
				})
			}
		}
	}
	return entries
}

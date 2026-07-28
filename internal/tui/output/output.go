package output

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
	"github.com/niuguy/opslens/internal/tui/theme"
)

type Kind string

const (
	KindResult Kind = "result"
	KindError  Kind = "error"
)

type Config struct {
	Title  string
	Body   string
	Kind   Kind
	Output io.Writer
}

type model struct {
	title  string
	body   string
	kind   Kind
	width  int
	output io.Writer
	err    error
}

type writtenMsg struct {
	err error
}

func Run(ctx context.Context, config Config) error {
	if config.Output == nil {
		return fmt.Errorf("terminal output writer is required")
	}
	m := newModel(config)
	m.output = config.Output
	if output, ok := config.Output.(*os.File); ok {
		if width, _, err := term.GetSize(output.Fd()); err == nil {
			m.width = width
		}
	}
	program := tea.NewProgram(
		m,
		tea.WithContext(ctx),
		tea.WithInput(nil),
		tea.WithOutput(config.Output),
		tea.WithWindowSize(80, 40),
		tea.WithoutSignalHandler(),
		tea.WithoutRenderer(),
	)
	finalModel, err := program.Run()
	if err != nil {
		return err
	}
	return finalModel.(model).err
}

func newModel(config Config) model {
	return model{
		title: strings.TrimSpace(config.Title),
		body:  strings.TrimSpace(config.Body),
		kind:  config.Kind,
		width: 80,
	}
}

func (m model) Init() tea.Cmd {
	return func() tea.Msg {
		_, err := io.WriteString(m.output, render(m))
		return writtenMsg{err: err}
	}
}

func (m model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		m.width = message.Width
	case writtenMsg:
		m.err = message.err
		return m, tea.Quit
	}
	return m, nil
}

func (m model) View() tea.View {
	return tea.NewView("")
}

func render(m model) string {
	width := max(30, m.width)
	header := theme.Header(m.title)
	if m.kind == KindError {
		header = theme.Header() + theme.Muted.Render(" · ") +
			theme.Error.Bold(true).Render(m.title)
	}
	body := m.body
	if body == "" {
		body = theme.Muted.Render("No output.")
	}
	content := header + "\n\n" + body
	return lipgloss.NewStyle().
		BorderLeft(true).
		BorderStyle(lipgloss.ThickBorder()).
		BorderForeground(theme.AccentColor).
		PaddingLeft(1).
		Width(width).
		Render(content) + "\n"
}

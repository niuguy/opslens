package theme

import (
	"strings"

	"charm.land/lipgloss/v2"
)

var (
	AccentColor  = lipgloss.Color("63")
	InfoColor    = lipgloss.Color("39")
	MutedColor   = lipgloss.Color("244")
	SubtleColor  = lipgloss.Color("241")
	SuccessColor = lipgloss.Color("42")
	ErrorColor   = lipgloss.Color("196")

	App = lipgloss.NewStyle().
		Bold(true).
		Foreground(AccentColor)
	Context = lipgloss.NewStyle().
		Bold(true)
	Muted = lipgloss.NewStyle().
		Foreground(MutedColor)
	Subtle = lipgloss.NewStyle().
		Foreground(SubtleColor)
	Success = lipgloss.NewStyle().
		Foreground(SuccessColor)
	Error = lipgloss.NewStyle().
		Foreground(ErrorColor)
	User = lipgloss.NewStyle().
		Bold(true).
		Foreground(InfoColor)
	Agent = lipgloss.NewStyle().
		Bold(true).
		Foreground(AccentColor)
)

func Header(parts ...string) string {
	header := App.Render("OpsLens")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		header += Muted.Render(" · ") + Context.Render(part)
	}
	return header
}

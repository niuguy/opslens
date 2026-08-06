package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/config"
	"github.com/niuguy/opslens/internal/domain"
	"github.com/spf13/cobra"
)

func newExportCommand() *cobra.Command {
	var format string
	var outputFile string
	var outputJSON bool
	cmd := &cobra.Command{
		Use:   "export <session-id|latest>",
		Short: "Export an investigation to Markdown or JSON for post-mortems and sharing",
		Long: `Export an investigation session and its findings as a self-contained document.
		
The Markdown format produces a post-mortem-style report with metadata, timeline,
evidence citations, tool executions, and recorded outcomes. The JSON format
includes the full structured detail with messages, tool executions, and outcomes.`,
		Example: `  opslens export latest
  opslens export inv-20250801-abc123 -f markdown -o postmortem.md
  opslens export latest --json > investigation.json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format = strings.TrimSpace(format)
			switch format {
			case "markdown", "json":
			default:
				return fmt.Errorf("unsupported export format %q; use markdown or json", format)
			}
			if outputJSON {
				format = "json"
			}
			r, err := openRuntime(cmd.Context())
			if err != nil {
				return err
			}
			defer r.close()
			sessionID, err := resolveInvestigationSessionID(
				cmd.Context(),
				r,
				args[0],
			)
			if err != nil {
				return err
			}
			detail, err := gatherInvestigationDetail(
				cmd.Context(),
				r,
				sessionID,
			)
			if err != nil {
				return err
			}
			export, err := renderExport(format, detail, r.cfg, r.root)
			if err != nil {
				return err
			}
			if outputFile == "" {
				fmt.Fprint(cmd.OutOrStdout(), export)
				return nil
			}
			outputPath := outputFile
			if !filepath.IsAbs(outputPath) {
				outputPath = filepath.Join(r.root, outputPath)
			}
			if err := os.WriteFile(outputPath, []byte(export), 0o644); err != nil {
				return fmt.Errorf("write export file: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Exported investigation %s to %s\n", sessionID, outputPath)
			return nil
		},
	}
	cmd.Flags().StringVarP(&format, "format", "f", "markdown", "export format: markdown or json")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "write to file instead of stdout")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "alias for --format json")
	return cmd
}

func gatherInvestigationDetail(
	ctx context.Context,
	r *runtime,
	sessionID string,
) (investigationDetail, error) {
	session, found, err := r.store.InvestigationSession(
		ctx,
		r.cfg.Catalog.WorkspaceID,
		r.cfg.Catalog.ProjectID,
		sessionID,
	)
	if err != nil {
		return investigationDetail{}, err
	}
	if !found {
		return investigationDetail{}, fmt.Errorf("investigation session %q was not found", sessionID)
	}

	messages, err := r.store.InvestigationMessages(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		return investigationDetail{}, err
	}
	if messages == nil {
		messages = []domain.InvestigationMessage{}
	}

	executions, err := r.store.InvestigationToolExecutions(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		return investigationDetail{}, err
	}
	if executions == nil {
		executions = []domain.InvestigationToolExecution{}
	}

	outcomes, err := r.store.InvestigationOutcomes(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		return investigationDetail{}, err
	}
	if outcomes == nil {
		outcomes = []domain.InvestigationOutcome{}
	}

	detail := investigationDetail{
		Session:        session,
		Messages:       messages,
		ToolExecutions: executions,
		Outcomes:       outcomes,
		Incidents:      []domain.Incident{},
		Issues:         []domain.RemediationIssue{},
	}

	incidentIDs := map[string]struct{}{}
	if session.IncidentID != "" {
		incident, found, err := r.store.Incident(
			ctx,
			session.WorkspaceID,
			session.ProjectID,
			session.IncidentID,
		)
		if err != nil {
			return investigationDetail{}, err
		}
		if found {
			detail.Incidents = append(detail.Incidents, incident)
			incidentIDs[incident.ID] = struct{}{}
		}
	}
	for _, outcome := range outcomes {
		switch outcome.Kind {
		case domain.InvestigationOutcomeIncident:
			if _, exists := incidentIDs[outcome.OutcomeID]; exists {
				continue
			}
			incident, found, err := r.store.Incident(
				ctx,
				session.WorkspaceID,
				session.ProjectID,
				outcome.OutcomeID,
			)
			if err != nil {
				return investigationDetail{}, err
			}
			if found {
				detail.Incidents = append(detail.Incidents, incident)
				incidentIDs[incident.ID] = struct{}{}
			}
		case domain.InvestigationOutcomeRemediationIssue:
			issue, found, err := r.store.RemediationIssue(
				ctx,
				session.WorkspaceID,
				session.ProjectID,
				outcome.OutcomeID,
			)
			if err != nil {
				return investigationDetail{}, err
			}
			if found {
				detail.Issues = append(detail.Issues, issue)
			}
		}
	}

	return detail, nil
}

func renderExport(
	format string,
	detail investigationDetail,
	cfg config.Config,
	root string,
) (string, error) {
	switch format {
	case "markdown":
		return renderMarkdownExport(detail, cfg, root)
	case "json":
		encoded, err := json.MarshalIndent(detail, "", "  ")
		if err != nil {
			return "", err
		}
		return string(encoded) + "\n", nil
	default:
		return "", fmt.Errorf("unsupported export format %q", format)
	}
}

func renderMarkdownExport(
	detail investigationDetail,
	cfg config.Config,
	root string,
) (string, error) {
	var b strings.Builder

	b.WriteString(fmt.Sprintf("# Investigation: %s\n\n", detail.Session.Title))
	b.WriteString(fmt.Sprintf("**Session ID:** `%s`\n", detail.Session.ID))
	b.WriteString(fmt.Sprintf("**Status:** %s\n", detail.Session.Status))
	b.WriteString(fmt.Sprintf("**Created:** %s\n", detail.Session.CreatedAt.Format(time.RFC3339)))
	b.WriteString(fmt.Sprintf("**Updated:** %s\n", detail.Session.UpdatedAt.Format(time.RFC3339)))
	b.WriteString(fmt.Sprintf("**Model:** %s/%s\n", detail.Session.Provider, detail.Session.Model))
	if detail.Session.IncidentID != "" {
		b.WriteString(fmt.Sprintf("**Incident:** `%s`\n", detail.Session.IncidentID))
	}
	b.WriteString(fmt.Sprintf("**Project:** %s (%s)\n\n", cfg.Project.Name, root))

	b.WriteString(fmt.Sprintf(
		"**Summary:** %d messages, %d tool executions, %d outcomes\n\n",
		len(detail.Messages),
		len(detail.ToolExecutions),
		len(detail.Outcomes),
	))

	if len(detail.Incidents) > 0 {
		b.WriteString("## Incidents\n\n")
		for _, incident := range detail.Incidents {
			b.WriteString(fmt.Sprintf("### %s\n\n", incident.Title))
			b.WriteString(fmt.Sprintf("- **ID:** `%s`\n", incident.ID))
			b.WriteString(fmt.Sprintf("- **Severity:** %s\n", incident.Severity))
			b.WriteString(fmt.Sprintf("- **Status:** %s\n", incident.Status))
			if !incident.StartedAt.IsZero() {
				b.WriteString(fmt.Sprintf("- **Start:** %s\n", incident.StartedAt.Format(time.RFC3339)))
			}
			if incident.ClosedAt != nil {
				b.WriteString(fmt.Sprintf("- **Closed:** %s\n", incident.ClosedAt.Format(time.RFC3339)))
			}
			if len(incident.AffectedServices) > 0 {
				b.WriteString(fmt.Sprintf("- **Affected Services:** %s\n",
					strings.Join(incident.AffectedServices, ", ")))
			}
			if strings.TrimSpace(incident.Summary) != "" {
				b.WriteString(fmt.Sprintf("\n%s\n", incident.Summary))
			}
			b.WriteString("\n")
		}
	}

	if len(detail.Issues) > 0 {
		b.WriteString("## Remediation Issues\n\n")
		for _, issue := range detail.Issues {
			b.WriteString(fmt.Sprintf("### %s\n\n", issue.Title))
			b.WriteString(fmt.Sprintf("- **ID:** `%s`\n", issue.ID))
			b.WriteString(fmt.Sprintf("- **Kind:** %s\n", issue.Kind))
			b.WriteString(fmt.Sprintf("- **Status:** %s\n", issue.Status))
			if strings.TrimSpace(issue.Description) != "" {
				b.WriteString(fmt.Sprintf("\n%s\n", issue.Description))
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("## Timeline\n\n")
	for _, message := range detail.Messages {
		timestamp := message.CreatedAt.Format(time.RFC3339)
		switch message.Role {
		case domain.SessionMessageUser:
			b.WriteString(fmt.Sprintf("### [%s] User\n\n", timestamp))
			for _, content := range message.Content {
				if content.Type == domain.SessionContentText {
					b.WriteString(formatMarkdownText(content.Text))
					b.WriteString("\n\n")
				}
			}
		case domain.SessionMessageAssistant:
			b.WriteString(fmt.Sprintf("### [%s] Assistant\n\n", timestamp))
			for _, content := range message.Content {
				switch content.Type {
				case domain.SessionContentText:
					b.WriteString(formatMarkdownText(content.Text))
					b.WriteString("\n\n")
				case domain.SessionContentToolCall:
					b.WriteString(fmt.Sprintf("> **Tool Call:** `%s`\n>\n", content.ToolName))
					if content.Payload != nil {
						var args any
						if err := json.Unmarshal(content.Payload, &args); err == nil {
							formatted, _ := json.MarshalIndent(args, "> ", "  ")
							b.WriteString(fmt.Sprintf("> ```json\n> %s\n> ```\n\n", string(formatted)))
						}
					}
				}
			}
		case domain.SessionMessageTool:
			b.WriteString(fmt.Sprintf("### [%s] Tool Results\n\n", timestamp))
			for _, content := range message.Content {
				status := "completed"
				if content.Error != "" {
					status = fmt.Sprintf("failed: %s", content.Error)
				}
				b.WriteString(fmt.Sprintf("- `%s` %s\n", content.ToolCallID, status))
				if content.Payload != nil && len(content.Payload) > 0 {
					var formatted any
					if err := json.Unmarshal(content.Payload, &formatted); err == nil {
						pretty, _ := json.MarshalIndent(formatted, "  ", "  ")
						if len(pretty) > 4096 {
							pretty = append(pretty[:4093], '.', '.', '.')
						}
						b.WriteString(fmt.Sprintf("  ```json\n  %s\n  ```\n", string(pretty)))
					}
				}
				b.WriteString("\n")
			}
		}
	}

	if len(detail.ToolExecutions) > 0 {
		b.WriteString("## Tool Executions\n\n")
		b.WriteString("| Tool | Status | Duration |\n")
		b.WriteString("|------|--------|----------|\n")
		for _, execution := range detail.ToolExecutions {
			duration := "-"
			if execution.CompletedAt != nil {
				duration = execution.CompletedAt.Sub(execution.StartedAt).Truncate(time.Millisecond).String()
			}
			b.WriteString(fmt.Sprintf(
				"| `%s` | %s | %s |\n",
				execution.ToolName,
				execution.Status,
				duration,
			))
		}
		b.WriteString("\n")
	}

	b.WriteString("---\n\n")
	b.WriteString(fmt.Sprintf(
		"*Exported by OpsLens on %s*\n",
		time.Now().Format(time.RFC3339),
	))

	return b.String(), nil
}

func formatMarkdownText(text string) string {
	text = strings.TrimSpace(text)
	if strings.Contains(text, "```") {
		return text
	}
	return escapeNestedMarkdown(text)
}

func escapeNestedMarkdown(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ">") || strings.HasPrefix(line, "- ") {
			lines[i] = "\\" + line
		}
	}
	return strings.Join(lines, "\n")
}

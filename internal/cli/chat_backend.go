package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/config"
	"github.com/niuguy/opslens/internal/domain"
	evidencepkg "github.com/niuguy/opslens/internal/evidence"
	incidentpkg "github.com/niuguy/opslens/internal/incident"
	"github.com/niuguy/opslens/internal/ingest"
	"github.com/niuguy/opslens/internal/investigation"
	playbookpkg "github.com/niuguy/opslens/internal/playbook"
	remediationpkg "github.com/niuguy/opslens/internal/remediation"
	storepkg "github.com/niuguy/opslens/internal/store"
	investigationtui "github.com/niuguy/opslens/internal/tui/investigation"
)

type investigationChatBackend struct {
	*investigation.Conversation
	resolver     *investigation.ResolutionService
	preflight    func() error
	sessionStore storepkg.InvestigationSessionStore
	workspaceID  string
	projectID    string
	app          *runtime
}

func newInvestigationChatBackend(
	ctx context.Context,
	r *runtime,
	incidentID string,
) (*investigationChatBackend, error) {
	conversation, err := newInvestigationConversation(ctx, r, incidentID)
	if err != nil {
		return nil, err
	}
	return &investigationChatBackend{
		Conversation: conversation,
		resolver:     newInvestigationResolutionService(r),
		preflight: func() error {
			return validateInvestigationAgent(r)
		},
		sessionStore: r.store,
		workspaceID:  r.cfg.Catalog.WorkspaceID,
		projectID:    r.cfg.Catalog.ProjectID,
		app:          r,
	}, nil
}

func (b *investigationChatBackend) RecentSessions(
	ctx context.Context,
	limit int,
) ([]domain.InvestigationSession, error) {
	return b.sessionStore.InvestigationSessions(
		ctx,
		domain.InvestigationSessionFilter{
			WorkspaceID: b.workspaceID,
			ProjectID:   b.projectID,
			Limit:       limit,
		},
	)
}

func (b *investigationChatBackend) ExecuteLocal(
	ctx context.Context,
	request investigationtui.LocalCommandRequest,
) (string, error) {
	switch request.Name {
	case "doctor":
		return b.doctorReport(ctx)
	case "stats":
		stats, err := b.app.store.Stats(ctx)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf(
			"Local index\nDocuments: %d\nChunks: %d\nEmbedded chunks: %d\nSearch evidence: %d",
			stats.Documents,
			stats.Chunks,
			stats.EmbeddedChunks,
			stats.SearchEvidence,
		), nil
	case "catalog":
		return b.catalogReport(ctx)
	case "playbooks":
		return b.playbookReport(request.Args)
	case "incidents":
		return b.incidentReport(ctx, request.Args)
	case "issues":
		return b.issueReport(ctx, request.Args)
	case "ingest-preview":
		return b.ingestPreview(ctx, request.Args)
	case "ingest-lexical":
		return b.ingestRun(ctx, request.Args, false)
	case "ingest-embeddings":
		return b.ingestRun(ctx, request.Args, true)
	case "note-preview":
		return b.notePreview(ctx, request.Args)
	case "incident-note":
		return b.addIncidentNote(ctx, request.Args)
	case "close-preview":
		return b.closePreview(ctx, request.Args)
	case "close-incident":
		return b.closeIncident(ctx, request.Args[0])
	case "close-issue":
		return b.closeIssue(ctx, request.Args[0])
	default:
		return "", fmt.Errorf("unsupported local chat command %q", request.Name)
	}
}

func (b *investigationChatBackend) doctorReport(ctx context.Context) (string, error) {
	r := b.app
	stats, err := r.store.Stats(ctx)
	if err != nil {
		return "", err
	}
	var report strings.Builder
	fmt.Fprintf(&report, "ok  config    %s\n", config.ConfigPath(r.root))
	fmt.Fprintf(
		&report,
		"ok  sqlite    %s (%d documents, %d chunks)\n",
		config.DatabasePath(r.root, r.cfg),
		stats.Documents,
		stats.Chunks,
	)
	provider, err := r.cfg.Provider(r.cfg.Models.Answer.Provider)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(os.Getenv(provider.APIKeyEnvironmentVariable)) == "" {
		fmt.Fprintf(
			&report,
			"warn %-9s %s is not set\n",
			r.cfg.Models.Answer.Provider,
			provider.APIKeyEnvironmentVariable,
		)
		report.WriteString("     lexical search is ready; model-backed investigation requires the API key")
		return report.String(), nil
	}
	checkContext, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	models, err := r.models.Models(checkContext)
	if err != nil {
		fmt.Fprintf(&report, "warn openai    %v", err)
		return report.String(), nil
	}
	fmt.Fprintf(
		&report,
		"ok  %-9s %s (%d accessible models)\n",
		r.cfg.Models.Answer.Provider,
		provider.URL,
		len(models),
	)
	appendChatModelStatus(&report, "embedding", r.cfg.Models.Embedding.Model, models)
	appendChatModelStatus(&report, "answer", r.cfg.Models.Answer.Model, models)
	return strings.TrimSpace(report.String()), nil
}

func appendChatModelStatus(
	report *strings.Builder,
	purpose string,
	configured string,
	available []string,
) {
	for _, candidate := range available {
		if candidate == configured {
			fmt.Fprintf(report, "ok  %-9s %s\n", purpose, configured)
			return
		}
	}
	fmt.Fprintf(report, "warn %-9s %s is not accessible\n", purpose, configured)
}

func (b *investigationChatBackend) catalogReport(ctx context.Context) (string, error) {
	r := b.app
	filter := domain.CatalogFilter{
		WorkspaceID: r.cfg.Catalog.WorkspaceID,
		ProjectID:   r.cfg.Catalog.ProjectID,
	}
	services, err := r.store.Services(ctx, filter)
	if err != nil {
		return "", err
	}
	signals, err := r.store.SignalDefinitions(ctx, filter)
	if err != nil {
		return "", err
	}
	queries, err := r.store.QueryDefinitions(ctx, domain.QueryFilter{
		WorkspaceID: filter.WorkspaceID,
		ProjectID:   filter.ProjectID,
	})
	if err != nil {
		return "", err
	}
	var report strings.Builder
	fmt.Fprintf(
		&report,
		"Optional catalog: %s/%s\nServices: %d  Signals: %d  Queries: %d",
		filter.WorkspaceID,
		filter.ProjectID,
		len(services),
		len(signals),
		len(queries),
	)
	const displayLimit = 20
	for index, service := range services {
		if index >= displayLimit {
			fmt.Fprintf(&report, "\n… %d more services", len(services)-displayLimit)
			break
		}
		fmt.Fprintf(&report, "\nservice  %s", service.Key)
	}
	for index, query := range queries {
		if index >= displayLimit {
			fmt.Fprintf(&report, "\n… %d more queries", len(queries)-displayLimit)
			break
		}
		fmt.Fprintf(
			&report,
			"\nquery    %s  %s  service=%s",
			query.Language,
			query.Name,
			query.ServiceKey,
		)
	}
	if len(services) == 0 && len(signals) == 0 && len(queries) == 0 {
		report.WriteString("\nNo catalog is configured; normal investigation remains available.")
	}
	return report.String(), nil
}

func (b *investigationChatBackend) playbookReport(args []string) (string, error) {
	r := b.app
	path := r.root
	if len(args) == 1 {
		path = args[0]
	}
	playbooks, err := playbookpkg.Discover(r.root, path)
	if err != nil {
		return "", err
	}
	if len(playbooks) == 0 {
		return "No structured playbooks found. Markdown runbooks can still be ingested and searched.", nil
	}
	results := playbookpkg.ValidationResults(playbooks)
	var report strings.Builder
	fmt.Fprintf(&report, "Validated playbooks (%d)", len(results))
	for index, result := range results {
		if index >= 20 {
			fmt.Fprintf(&report, "\n… %d more playbooks", len(results)-20)
			break
		}
		fmt.Fprintf(
			&report,
			"\n%s  %s@%s  queries=%d",
			result.Path,
			result.ID,
			result.Version,
			result.Queries,
		)
	}
	return report.String(), nil
}

func (b *investigationChatBackend) incidentReport(
	ctx context.Context,
	args []string,
) (string, error) {
	r := b.app
	if len(args) == 1 {
		incident, found, err := r.store.Incident(
			ctx,
			r.cfg.Catalog.WorkspaceID,
			r.cfg.Catalog.ProjectID,
			args[0],
		)
		if err != nil {
			return "", err
		}
		if !found {
			return "", fmt.Errorf("incident %q was not found", args[0])
		}
		notes, err := r.store.IncidentNotes(
			ctx,
			incident.WorkspaceID,
			incident.ProjectID,
			incident.ID,
		)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf(
			"Incident %s\nStatus: %s\nSeverity: %s\nTitle: %s\nSummary: %s\nNotes: %d",
			incident.ID,
			incident.Status,
			incident.Severity,
			incident.Title,
			incident.Summary,
			len(notes),
		), nil
	}
	incidents, err := r.store.Incidents(ctx, domain.IncidentFilter{
		WorkspaceID: r.cfg.Catalog.WorkspaceID,
		ProjectID:   r.cfg.Catalog.ProjectID,
	})
	if err != nil {
		return "", err
	}
	if len(incidents) == 0 {
		return "No incidents recorded.", nil
	}
	var report strings.Builder
	fmt.Fprintf(&report, "Incidents (%d)", len(incidents))
	for index, incident := range incidents {
		if index >= 20 {
			fmt.Fprintf(&report, "\n… %d more incidents", len(incidents)-20)
			break
		}
		fmt.Fprintf(
			&report,
			"\n%s  %s  %s  %s",
			incident.ID,
			incident.Status,
			incident.Severity,
			incident.Title,
		)
	}
	return report.String(), nil
}

func (b *investigationChatBackend) issueReport(
	ctx context.Context,
	args []string,
) (string, error) {
	r := b.app
	if len(args) == 1 {
		issue, found, err := r.store.RemediationIssue(
			ctx,
			r.cfg.Catalog.WorkspaceID,
			r.cfg.Catalog.ProjectID,
			args[0],
		)
		if err != nil {
			return "", err
		}
		if !found {
			return "", fmt.Errorf("remediation issue %q was not found", args[0])
		}
		return fmt.Sprintf(
			"Remediation issue %s\nStatus: %s\nKind: %s\nTitle: %s\nDescription: %s",
			issue.ID,
			issue.Status,
			issue.Kind,
			issue.Title,
			issue.Description,
		), nil
	}
	issues, err := r.store.RemediationIssues(ctx, domain.RemediationIssueFilter{
		WorkspaceID: r.cfg.Catalog.WorkspaceID,
		ProjectID:   r.cfg.Catalog.ProjectID,
	})
	if err != nil {
		return "", err
	}
	if len(issues) == 0 {
		return "No remediation issues recorded.", nil
	}
	var report strings.Builder
	fmt.Fprintf(&report, "Remediation issues (%d)", len(issues))
	for index, issue := range issues {
		if index >= 20 {
			fmt.Fprintf(&report, "\n… %d more issues", len(issues)-20)
			break
		}
		fmt.Fprintf(
			&report,
			"\n%s  %s  %s  %s",
			issue.ID,
			issue.Status,
			issue.Kind,
			issue.Title,
		)
	}
	return report.String(), nil
}

func (b *investigationChatBackend) ingestOptions(args []string) ingest.Options {
	r := b.app
	source := r.root
	if len(args) == 1 {
		source = args[0]
		if !filepath.IsAbs(source) {
			source = filepath.Join(r.root, source)
		}
	}
	return ingest.Options{
		ProjectRoot:  r.root,
		Source:       source,
		MaxFileBytes: r.cfg.Ingestion.MaxFileBytes,
		ChunkChars:   r.cfg.Ingestion.ChunkChars,
		OverlapLines: r.cfg.Ingestion.OverlapLines,
		ExcludeDirs:  r.cfg.Ingestion.ExcludeDirs,
		BatchSize:    16,
		WorkspaceID:  r.cfg.Catalog.WorkspaceID,
		ProjectID:    r.cfg.Catalog.ProjectID,
	}
}

func (b *investigationChatBackend) ingestPreview(
	ctx context.Context,
	args []string,
) (string, error) {
	selection, err := ingest.Select(ctx, b.app.store, b.ingestOptions(args))
	if err != nil {
		return "", err
	}
	var report strings.Builder
	const displayLimit = 30
	for index, file := range selection.Files {
		if index >= displayLimit {
			fmt.Fprintf(&report, "… %d more file decisions\n", len(selection.Files)-displayLimit)
			break
		}
		fmt.Fprintf(&report, "%-11s %s", file.Status, file.Path)
		if file.Reason != "" {
			fmt.Fprintf(&report, " (%s)", file.Reason)
		}
		report.WriteByte('\n')
	}
	summary := selection.Report
	fmt.Fprintf(
		&report,
		"Would ingest %d files; %d unchanged; %d skipped (%d sensitive, %d ignored, %d oversized, %d unsupported)",
		summary.Scanned-summary.Unchanged,
		summary.Unchanged,
		summary.Skipped,
		summary.Sensitive,
		summary.Ignored,
		summary.Oversized,
		summary.Unsupported,
	)
	return strings.TrimSpace(report.String()), nil
}

func (b *investigationChatBackend) ingestRun(
	ctx context.Context,
	args []string,
	withEmbeddings bool,
) (string, error) {
	options := b.ingestOptions(args)
	if withEmbeddings {
		options.Embedder = b.app.embedder
	}
	report, err := ingest.Run(ctx, b.app.store, options)
	if err != nil {
		return "", err
	}
	mode := "lexical-only"
	if withEmbeddings {
		mode = "lexical and embeddings"
	}
	return fmt.Sprintf(
		"Ingestion complete (%s)\nScanned: %d  Indexed: %d  Unchanged: %d  Chunks: %d  Skipped: %d",
		mode,
		report.Scanned,
		report.Indexed,
		report.Unchanged,
		report.Chunks,
		report.Skipped,
	), nil
}

func (b *investigationChatBackend) notePreview(
	ctx context.Context,
	args []string,
) (string, error) {
	if len(args) != 3 {
		return "", errors.New("incident note preview requires session, kind, and text")
	}
	session, found, err := b.app.store.InvestigationSession(
		ctx,
		b.workspaceID,
		b.projectID,
		args[0],
	)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("investigation session %q was not found", args[0])
	}
	if session.IncidentID == "" {
		return "", errors.New("the current investigation is not linked to an incident")
	}
	incident, found, err := b.app.store.Incident(
		ctx,
		b.workspaceID,
		b.projectID,
		session.IncidentID,
	)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("linked incident %q was not found", session.IncidentID)
	}
	if !incident.Status.Mutable() {
		return "", fmt.Errorf("incident %q is %s", incident.ID, incident.Status)
	}
	kind := domain.IncidentNoteKind(args[1])
	if !kind.Valid() {
		return "", fmt.Errorf("invalid incident note kind %q", args[1])
	}
	return fmt.Sprintf(
		"Add %s note to incident %s (%s)?\n%s",
		kind,
		incident.ID,
		incident.Title,
		args[2],
	), nil
}

func (b *investigationChatBackend) addIncidentNote(
	ctx context.Context,
	args []string,
) (string, error) {
	session, found, err := b.app.store.InvestigationSession(
		ctx,
		b.workspaceID,
		b.projectID,
		args[0],
	)
	if err != nil {
		return "", err
	}
	if !found || session.IncidentID == "" {
		return "", errors.New("the current investigation is not linked to an incident")
	}
	service := incidentpkg.NewService(
		b.app.store,
		incidentpkg.Config{
			WorkspaceID: b.workspaceID,
			ProjectID:   b.projectID,
			Now:         time.Now,
			NewRecordID: newRecordID,
		},
	)
	result, err := service.AddNote(ctx, incidentpkg.NoteRequest{
		IncidentID: session.IncidentID,
		Kind:       domain.IncidentNoteKind(args[1]),
		Body:       args[2],
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(
		"Incident note recorded\nIncident: %s\nKind: %s\n%s",
		result.Incident.ID,
		result.Note.Kind,
		result.Note.Body,
	), nil
}

func (b *investigationChatBackend) closePreview(
	ctx context.Context,
	args []string,
) (string, error) {
	if len(args) != 2 {
		return "", errors.New("close preview requires a type and ID")
	}
	switch args[0] {
	case "incident":
		incident, found, err := b.app.store.Incident(
			ctx,
			b.workspaceID,
			b.projectID,
			args[1],
		)
		if err != nil {
			return "", err
		}
		if !found {
			return "", fmt.Errorf("incident %q was not found", args[1])
		}
		if !incident.Status.CanTransitionTo(domain.IncidentStatusClosed) &&
			!incident.Status.CanTransitionTo(domain.IncidentStatusResolved) {
			return "", fmt.Errorf("incident %q cannot be closed from %s", incident.ID, incident.Status)
		}
		return fmt.Sprintf("Close incident %s?\n%s", incident.ID, incident.Title), nil
	case "issue":
		issue, found, err := b.app.store.RemediationIssue(
			ctx,
			b.workspaceID,
			b.projectID,
			args[1],
		)
		if err != nil {
			return "", err
		}
		if !found {
			return "", fmt.Errorf("remediation issue %q was not found", args[1])
		}
		if issue.Status != domain.RemediationIssueStatusOpen {
			return "", fmt.Errorf("remediation issue %q is already %s", issue.ID, issue.Status)
		}
		return fmt.Sprintf("Close remediation issue %s?\n%s", issue.ID, issue.Title), nil
	default:
		return "", fmt.Errorf("unsupported close type %q", args[0])
	}
}

func (b *investigationChatBackend) closeIncident(
	ctx context.Context,
	id string,
) (string, error) {
	incident, err := b.app.store.CloseIncident(
		ctx,
		b.workspaceID,
		b.projectID,
		id,
		"",
		time.Now().UTC(),
	)
	if err != nil {
		return "", err
	}
	notes, err := b.app.store.IncidentNotes(
		ctx,
		incident.WorkspaceID,
		incident.ProjectID,
		incident.ID,
	)
	if err != nil {
		return "", err
	}
	if err := b.app.store.ReplaceEvidenceProjection(
		ctx,
		evidencepkg.Incident(incident, notes...),
	); err != nil {
		return "", err
	}
	return fmt.Sprintf("Incident %s closed\n%s", incident.ID, incident.Title), nil
}

func (b *investigationChatBackend) closeIssue(
	ctx context.Context,
	id string,
) (string, error) {
	service := remediationpkg.NewService(
		b.app.store,
		remediationpkg.Config{
			WorkspaceID: b.workspaceID,
			ProjectID:   b.projectID,
			Now:         time.Now,
		},
	)
	result, err := service.Close(ctx, remediationpkg.CloseRequest{ID: id})
	if err != nil {
		return "", err
	}
	var report strings.Builder
	fmt.Fprintf(&report, "Remediation issue %s closed\n%s", result.Issue.ID, result.Issue.Title)
	for _, warning := range result.Warnings {
		fmt.Fprintf(&report, "\nWarning: %s", warning)
	}
	return report.String(), nil
}

func (b *investigationChatBackend) Submit(
	ctx context.Context,
	sessionID string,
	raw string,
	title string,
	events investigation.AgentEventSink,
) (investigation.ConversationTurn, error) {
	if err := b.preflight(); err != nil {
		return investigation.ConversationTurn{}, err
	}
	return b.Conversation.Submit(ctx, sessionID, raw, title, events)
}

func (b *investigationChatBackend) History(
	ctx context.Context,
	sessionID string,
) (investigation.ConversationHistory, error) {
	if strings.EqualFold(strings.TrimSpace(sessionID), "latest") {
		sessions, err := b.sessionStore.InvestigationSessions(
			ctx,
			domain.InvestigationSessionFilter{
				WorkspaceID: b.workspaceID,
				ProjectID:   b.projectID,
				Status:      domain.InvestigationSessionActive,
				Limit:       1,
			},
		)
		if err != nil {
			return investigation.ConversationHistory{}, err
		}
		if len(sessions) == 0 {
			return investigation.ConversationHistory{}, errors.New(
				"no active investigation session was found",
			)
		}
		sessionID = sessions[0].ID
	}
	return b.Conversation.History(ctx, sessionID)
}

func (b *investigationChatBackend) Resolve(
	ctx context.Context,
	request investigation.ResolutionRequest,
) (investigation.ResolutionResult, error) {
	return b.resolver.Resolve(ctx, request)
}

func newInvestigationResolutionService(r *runtime) *investigation.ResolutionService {
	return investigation.NewResolutionService(
		r.store,
		investigation.ResolutionConfig{
			WorkspaceID: r.cfg.Catalog.WorkspaceID,
			ProjectID:   r.cfg.Catalog.ProjectID,
			Now:         time.Now,
			NewRecordID: newRecordID,
		},
	)
}

package sqlite

import (
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestResolveInvestigationSessionCreatesSelectedOutcomesAtomically(t *testing.T) {
	ctx := t.Context()
	store := openMigratedStore(t)
	startedAt := time.Date(2026, 7, 26, 20, 0, 0, 0, time.UTC)
	session := domain.InvestigationSession{
		ID:          "session-resolution",
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Status:      domain.InvestigationSessionActive,
		Title:       "Payment connection refused",
		Provider:    "openai",
		Model:       "agent-model",
		CreatedAt:   startedAt,
		UpdatedAt:   startedAt,
	}
	initial := domain.InvestigationMessage{
		ID:          "message-resolution",
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Role:        domain.SessionMessageUser,
		Content: []domain.SessionContent{{
			Type: domain.SessionContentText,
			Text: "payment connection refused",
		}},
		CreatedAt: startedAt,
	}
	if err := store.StartInvestigationSession(ctx, session, initial); err != nil {
		t.Fatal(err)
	}
	completedAt := startedAt.Add(10 * time.Minute)
	incident := domain.Incident{
		ID:              "incident-resolution",
		WorkspaceID:     session.WorkspaceID,
		ProjectID:       session.ProjectID,
		Status:          domain.IncidentStatusInvestigating,
		Title:           session.Title,
		Summary:         "Inspect PAYMENT_SERVICE_ADDR.",
		StartedAt:       startedAt,
		UpdatedAt:       completedAt,
		StatusChangedAt: startedAt,
	}
	issue := domain.RemediationIssue{
		ID:          "issue-resolution",
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		Kind:        domain.RemediationIssueBug,
		Status:      domain.RemediationIssueStatusOpen,
		Title:       session.Title,
		Description: "Validate service discovery configuration.",
		CreatedAt:   completedAt,
		UpdatedAt:   completedAt,
	}
	if err := store.ResolveInvestigationSession(ctx, domain.InvestigationResolution{
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		CompletedAt: completedAt,
		Incident:    &incident,
		Issue:       &issue,
	}); err != nil {
		t.Fatal(err)
	}
	storedSession, found, err := store.InvestigationSession(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found ||
		storedSession.Status != domain.InvestigationSessionCompleted ||
		storedSession.CompletedAt == nil ||
		!storedSession.CompletedAt.Equal(completedAt) {
		t.Fatalf("unexpected resolved session: %+v", storedSession)
	}
	storedIncident, found, err := store.Incident(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		incident.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found || storedIncident.Summary != incident.Summary {
		t.Fatalf("unexpected resolved incident: %+v", storedIncident)
	}
	storedIssue, found, err := store.RemediationIssue(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		issue.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found ||
		storedIssue.Kind != domain.RemediationIssueBug ||
		storedIssue.Description != issue.Description {
		t.Fatalf("unexpected resolved issue: %+v", storedIssue)
	}
	outcomes, err := store.InvestigationOutcomes(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(outcomes) != 2 ||
		outcomes[0].Kind != domain.InvestigationOutcomeIncident ||
		outcomes[1].Kind != domain.InvestigationOutcomeRemediationIssue ||
		outcomes[1].IssueKind != string(domain.RemediationIssueBug) ||
		outcomes[1].TargetProvider != "local" {
		t.Fatalf("unexpected resolution links: %+v", outcomes)
	}
	storedIssue.Kind = domain.RemediationIssueTask
	storedIssue.Description = "Track the configuration correction."
	storedIssue.UpdatedAt = completedAt.Add(time.Minute)
	if err := store.UpdateRemediationIssue(ctx, storedIssue); err != nil {
		t.Fatal(err)
	}
	outcomes, err = store.InvestigationOutcomes(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if outcomes[1].IssueKind != string(domain.RemediationIssueTask) {
		t.Fatalf("outcome issue kind was not synchronized: %+v", outcomes)
	}
	closedAt := completedAt.Add(2 * time.Minute)
	storedIssue.Status = domain.RemediationIssueStatusClosed
	storedIssue.UpdatedAt = closedAt
	storedIssue.ClosedAt = &closedAt
	if err := store.UpdateRemediationIssue(ctx, storedIssue); err != nil {
		t.Fatal(err)
	}
	closed, found, err := store.RemediationIssue(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		issue.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found ||
		closed.Status != domain.RemediationIssueStatusClosed ||
		closed.ClosedAt == nil ||
		!closed.ClosedAt.Equal(closedAt) {
		t.Fatalf("unexpected closed remediation issue: %+v", closed)
	}
	if err := store.UpdateRemediationIssue(ctx, closed); err == nil {
		t.Fatal("expected closed remediation issue update rejection")
	}
}

func TestResolveInvestigationSessionAttachesExistingIncident(t *testing.T) {
	ctx := t.Context()
	store := openMigratedStore(t)
	now := time.Date(2026, 7, 29, 10, 30, 0, 0, time.UTC)
	incident := domain.Incident{
		ID:              "incident-existing",
		WorkspaceID:     "workspace",
		ProjectID:       "project",
		Status:          domain.IncidentStatusInvestigating,
		Title:           "Checkout unavailable",
		StartedAt:       now.Add(-time.Hour),
		UpdatedAt:       now.Add(-time.Minute),
		StatusChangedAt: now.Add(-time.Hour),
	}
	if err := store.CreateIncident(ctx, incident); err != nil {
		t.Fatal(err)
	}
	session := domain.InvestigationSession{
		ID:          "session-linked",
		WorkspaceID: incident.WorkspaceID,
		ProjectID:   incident.ProjectID,
		IncidentID:  incident.ID,
		Status:      domain.InvestigationSessionActive,
		Title:       "Investigate checkout",
		Provider:    "openai",
		Model:       "agent-model",
		CreatedAt:   now.Add(-30 * time.Minute),
		UpdatedAt:   now.Add(-time.Minute),
	}
	initial := domain.InvestigationMessage{
		ID:          "message-initial",
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Role:        domain.SessionMessageUser,
		Content: []domain.SessionContent{{
			Type: domain.SessionContentText,
			Text: "payment connection refused",
		}},
		CreatedAt: session.CreatedAt,
	}
	if err := store.StartInvestigationSession(ctx, session, initial); err != nil {
		t.Fatal(err)
	}
	if err := store.ResolveInvestigationSession(ctx, domain.InvestigationResolution{
		WorkspaceID:        session.WorkspaceID,
		ProjectID:          session.ProjectID,
		SessionID:          session.ID,
		CompletedAt:        now,
		ExistingIncidentID: incident.ID,
	}); err != nil {
		t.Fatal(err)
	}
	stored, found, err := store.InvestigationSession(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found ||
		stored.Status != domain.InvestigationSessionCompleted ||
		stored.IncidentID != incident.ID {
		t.Fatalf("unexpected resolved session: %+v", stored)
	}
	outcomes, err := store.InvestigationOutcomes(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(outcomes) != 1 ||
		outcomes[0].Kind != domain.InvestigationOutcomeIncident ||
		outcomes[0].OutcomeID != incident.ID {
		t.Fatalf("unexpected existing incident outcome: %+v", outcomes)
	}
	incidents, err := store.Incidents(ctx, domain.IncidentFilter{
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(incidents) != 1 {
		t.Fatalf("existing incident was duplicated: %+v", incidents)
	}
}

func TestResolveInvestigationSessionRollsBackOnOutcomeConflict(t *testing.T) {
	ctx := t.Context()
	store := openMigratedStore(t)
	now := time.Date(2026, 7, 26, 20, 0, 0, 0, time.UTC)
	existing := domain.Incident{
		ID:              "incident-existing",
		WorkspaceID:     "workspace",
		ProjectID:       "project",
		Status:          domain.IncidentStatusInvestigating,
		Title:           "Existing",
		StartedAt:       now,
		UpdatedAt:       now,
		StatusChangedAt: now,
	}
	if err := store.CreateIncident(ctx, existing); err != nil {
		t.Fatal(err)
	}
	session := domain.InvestigationSession{
		ID:          "session-conflict",
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Status:      domain.InvestigationSessionActive,
		Title:       "Conflict",
		Provider:    "openai",
		Model:       "agent-model",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	initial := domain.InvestigationMessage{
		ID:          "message-conflict",
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		Role:        domain.SessionMessageUser,
		Content: []domain.SessionContent{{
			Type: domain.SessionContentText,
			Text: "conflict",
		}},
		CreatedAt: now,
	}
	if err := store.StartInvestigationSession(ctx, session, initial); err != nil {
		t.Fatal(err)
	}
	issue := domain.RemediationIssue{
		ID:          "issue-rolled-back",
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		Kind:        domain.RemediationIssueTask,
		Status:      domain.RemediationIssueStatusOpen,
		Title:       "Must roll back",
		CreatedAt:   now.Add(time.Minute),
		UpdatedAt:   now.Add(time.Minute),
	}
	conflictingIncident := existing
	conflictingIncident.Title = "Conflicting insert"
	conflictingIncident.UpdatedAt = now.Add(time.Minute)
	err := store.ResolveInvestigationSession(ctx, domain.InvestigationResolution{
		WorkspaceID: session.WorkspaceID,
		ProjectID:   session.ProjectID,
		SessionID:   session.ID,
		CompletedAt: now.Add(time.Minute),
		Incident:    &conflictingIncident,
		Issue:       &issue,
	})
	if err == nil {
		t.Fatal("expected incident conflict")
	}
	storedSession, found, lookupErr := store.InvestigationSession(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		session.ID,
	)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if !found || storedSession.Status != domain.InvestigationSessionActive {
		t.Fatalf("session changed despite rollback: %+v", storedSession)
	}
	if _, found, lookupErr := store.RemediationIssue(
		ctx,
		session.WorkspaceID,
		session.ProjectID,
		issue.ID,
	); lookupErr != nil || found {
		t.Fatalf("issue persisted despite rollback: found=%v err=%v", found, lookupErr)
	}
}

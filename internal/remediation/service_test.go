package remediation

import (
	"context"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestServiceUpdatesAndClosesOpenIssue(t *testing.T) {
	createdAt := time.Date(2026, 7, 26, 21, 0, 0, 0, time.UTC)
	currentTime := createdAt.Add(time.Minute)
	store := &recordingStore{issue: domain.RemediationIssue{
		ID:          "issue-1",
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Kind:        domain.RemediationIssueBug,
		Status:      domain.RemediationIssueStatusOpen,
		Title:       "Original",
		Description: "Original description",
		CreatedAt:   createdAt,
		UpdatedAt:   createdAt,
	}}
	service := NewService(store, Config{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         func() time.Time { return currentTime },
	})
	kind := domain.RemediationIssueTask
	title := "Track the configuration fix"
	updated, err := service.Update(t.Context(), UpdateRequest{
		ID:    "issue-1",
		Kind:  &kind,
		Title: &title,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Issue.Kind != domain.RemediationIssueTask ||
		updated.Issue.Title != title ||
		updated.Issue.Description != "Original description" ||
		store.updates != 1 ||
		len(store.projections) != 1 {
		t.Fatalf("unexpected updated issue: %+v", updated)
	}
	currentTime = createdAt.Add(2 * time.Minute)
	description := "Configuration fix was deployed."
	closed, err := service.Close(t.Context(), CloseRequest{
		ID:          "issue-1",
		Description: &description,
	})
	if err != nil {
		t.Fatal(err)
	}
	if closed.Issue.Status != domain.RemediationIssueStatusClosed ||
		closed.Issue.Description != description ||
		closed.Issue.ClosedAt == nil ||
		!closed.Issue.ClosedAt.Equal(currentTime) ||
		store.updates != 2 ||
		len(store.projections) != 2 {
		t.Fatalf("unexpected closed issue: %+v", closed)
	}
	if _, err := service.Close(t.Context(), CloseRequest{ID: "issue-1"}); err == nil {
		t.Fatal("expected already-closed rejection")
	}
}

func TestServiceUpdateRequiresSelectedField(t *testing.T) {
	service := NewService(&recordingStore{}, Config{
		WorkspaceID: "workspace",
		ProjectID:   "project",
		Now:         time.Now,
	})
	if _, err := service.Update(t.Context(), UpdateRequest{ID: "issue-1"}); err == nil {
		t.Fatal("expected empty update rejection")
	}
}

type recordingStore struct {
	issue       domain.RemediationIssue
	updates     int
	projections []domain.EvidenceProjection
}

func (s *recordingStore) RemediationIssue(
	context.Context,
	string,
	string,
	string,
) (domain.RemediationIssue, bool, error) {
	return s.issue, s.issue.ID != "", nil
}

func (s *recordingStore) UpdateRemediationIssue(
	_ context.Context,
	issue domain.RemediationIssue,
) error {
	s.updates++
	s.issue = issue
	return nil
}

func (s *recordingStore) ReplaceEvidenceProjection(
	_ context.Context,
	projection domain.EvidenceProjection,
) error {
	s.projections = append(s.projections, projection)
	return nil
}

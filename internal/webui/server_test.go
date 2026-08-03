package webui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	storesqlite "github.com/niuguy/opslens/internal/store/sqlite"
)

func TestServerServesEmbeddedAppAndReadOnlySnapshot(t *testing.T) {
	server, database := newTestServer(t)
	defer database.Close()
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	response, err := http.Get(httpServer.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `id="root"`) {
		t.Fatalf("unexpected app response: status=%d body=%q", response.StatusCode, body)
	}
	if response.Header.Get("Content-Security-Policy") == "" {
		t.Fatal("expected a content security policy")
	}

	snapshotResponse, err := http.Get(httpServer.URL + "/api/v1/snapshot")
	if err != nil {
		t.Fatal(err)
	}
	defer snapshotResponse.Body.Close()
	var snapshot Snapshot
	if err := json.NewDecoder(snapshotResponse.Body).Decode(&snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Project.Name != "test project" || len(snapshot.Playbooks) != 1 {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}
	if snapshot.Investigations == nil || snapshot.Incidents == nil || snapshot.Issues == nil {
		t.Fatal("snapshot collections must encode as arrays")
	}
	if snapshotResponse.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected API cache policy %q", snapshotResponse.Header.Get("Cache-Control"))
	}
}

func TestServerReturnsInvestigationTrajectory(t *testing.T) {
	server, database := newTestServer(t)
	defer database.Close()
	now := time.Date(2026, time.August, 3, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	if err := database.StartInvestigationSession(ctx, domain.InvestigationSession{
		ID:          "session-1",
		WorkspaceID: "local",
		ProjectID:   "test",
		Status:      domain.InvestigationSessionActive,
		Title:       "Checkout latency",
		Provider:    "openai",
		Model:       "test-model",
		CreatedAt:   now,
		UpdatedAt:   now,
	}, domain.InvestigationMessage{
		ID:          "message-1",
		WorkspaceID: "local",
		ProjectID:   "test",
		SessionID:   "session-1",
		Sequence:    0,
		Role:        domain.SessionMessageUser,
		Content: []domain.SessionContent{{
			Type: domain.SessionContentText,
			Text: "Checkout latency increased",
		}},
		CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	response, err := http.Get(httpServer.URL + "/api/v1/investigations/session-1")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var detail InvestigationDetail
	if err := json.NewDecoder(response.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	if detail.Session.Title != "Checkout latency" || len(detail.Messages) != 1 {
		t.Fatalf("unexpected trajectory: %#v", detail)
	}

	missing, err := http.Get(httpServer.URL + "/api/v1/investigations/missing")
	if err != nil {
		t.Fatal(err)
	}
	defer missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing investigation status = %d, want 404", missing.StatusCode)
	}
}

func TestServerRejectsNonLoopbackHostAndUnknownAPI(t *testing.T) {
	server, database := newTestServer(t)
	defer database.Close()

	request := httptest.NewRequest(http.MethodGet, "http://attacker.example/api/v1/snapshot", nil)
	request.Host = "attacker.example"
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("non-loopback host status = %d, want 403", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/missing", nil)
	response = httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "API endpoint not found") {
		t.Fatalf("unknown API response: status=%d body=%q", response.Code, response.Body.String())
	}
}

func newTestServer(t *testing.T) (*Server, *storesqlite.Store) {
	t.Helper()
	root := t.TempDir()
	database, err := storesqlite.Open(filepath.Join(root, ".opslens", "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(context.Background()); err != nil {
		database.Close()
		t.Fatal(err)
	}
	playbookData := []byte(`apiVersion: opslens.playbook/v1alpha1
kind: InvestigationPlaybook
metadata:
  id: checkout-latency
  title: Checkout latency
  version: "1"
  owners: [sre]
  lastReviewed: "2026-08-03"
spec:
  triggers:
    symptoms: ["Checkout latency increased"]
  investigation:
    - id: inspect-latency
      instruction: Inspect current latency signals.
`)
	if err := os.WriteFile(filepath.Join(root, "checkout.opslens-playbook.yaml"), playbookData, 0o600); err != nil {
		database.Close()
		t.Fatal(err)
	}
	server, err := New(Config{
		ProjectName: "test project",
		ProjectRoot: root,
		WorkspaceID: "local",
		ProjectID:   "test",
		Store:       database,
	})
	if err != nil {
		database.Close()
		t.Fatal(err)
	}
	return server, database
}

package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/playbook"
	storepkg "github.com/niuguy/opslens/internal/store"
)

const maxInvestigationSessions = 250

type Config struct {
	ProjectName string
	ProjectRoot string
	WorkspaceID string
	ProjectID   string
	Store       storepkg.OperationalStore
}

type Server struct {
	config  Config
	handler http.Handler
}

type Project struct {
	Name        string `json:"name"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
}

type Catalog struct {
	Services []domain.Service          `json:"services"`
	Signals  []domain.SignalDefinition `json:"signals"`
	Queries  []domain.QueryDefinition  `json:"queries"`
}

type Snapshot struct {
	Project        Project                       `json:"project"`
	Stats          domain.Stats                  `json:"stats"`
	Investigations []domain.InvestigationSession `json:"investigations"`
	Incidents      []domain.Incident             `json:"incidents"`
	Issues         []domain.RemediationIssue     `json:"issues"`
	Playbooks      []playbook.Playbook           `json:"playbooks"`
	Catalog        Catalog                       `json:"catalog"`
}

type InvestigationDetail struct {
	Session        domain.InvestigationSession         `json:"session"`
	Messages       []domain.InvestigationMessage       `json:"messages"`
	ToolExecutions []domain.InvestigationToolExecution `json:"toolExecutions"`
	Outcomes       []domain.InvestigationOutcome       `json:"outcomes"`
}

func New(config Config) (*Server, error) {
	if config.Store == nil {
		return nil, errors.New("web UI store is required")
	}
	if strings.TrimSpace(config.ProjectRoot) == "" {
		return nil, errors.New("web UI project root is required")
	}
	if strings.TrimSpace(config.WorkspaceID) == "" || strings.TrimSpace(config.ProjectID) == "" {
		return nil, errors.New("web UI workspace and project are required")
	}
	server := &Server{config: config}
	handler, err := server.routes()
	if err != nil {
		return nil, err
	}
	server.handler = handler
	return server, nil
}

func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	server := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	shutdownContext, cancelShutdown := context.WithCancel(context.Background())
	defer cancelShutdown()
	go func() {
		select {
		case <-ctx.Done():
			deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = server.Shutdown(deadline)
		case <-shutdownContext.Done():
		}
	}()
	err := server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) routes() (http.Handler, error) {
	distribution, err := fs.Sub(assets, "assets")
	if err != nil {
		return nil, fmt.Errorf("open embedded web UI: %w", err)
	}
	index, err := fs.ReadFile(distribution, "index.html")
	if err != nil {
		return nil, fmt.Errorf("read embedded web UI index: %w", err)
	}
	files := http.FileServer(http.FS(distribution))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/snapshot", s.handleSnapshot)
	mux.HandleFunc("GET /api/v1/investigations/{id}", s.handleInvestigation)
	mux.HandleFunc("GET /api/v1/health", func(writer http.ResponseWriter, _ *http.Request) {
		writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/", func(writer http.ResponseWriter, _ *http.Request) {
		writeJSON(writer, http.StatusNotFound, map[string]string{"error": "API endpoint not found"})
	})
	mux.HandleFunc("GET /", func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/" {
			writer.Header().Set("Content-Type", "text/html; charset=utf-8")
			writer.Header().Set("Cache-Control", "no-cache")
			_, _ = writer.Write(index)
			return
		}
		if _, statErr := fs.Stat(distribution, strings.TrimPrefix(request.URL.Path, "/")); statErr == nil {
			writer.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			files.ServeHTTP(writer, request)
			return
		}
		writer.Header().Set("Content-Type", "text/html; charset=utf-8")
		writer.Header().Set("Cache-Control", "no-cache")
		_, _ = writer.Write(index)
	})
	return securityHeaders(mux), nil
}

func (s *Server) handleSnapshot(writer http.ResponseWriter, request *http.Request) {
	ctx := request.Context()
	filter := domain.CatalogFilter{
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
	}
	stats, err := s.config.Store.Stats(ctx)
	if err != nil {
		writeError(writer, err)
		return
	}
	investigations, err := s.config.Store.InvestigationSessions(ctx, domain.InvestigationSessionFilter{
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
		Limit:       maxInvestigationSessions,
	})
	if err != nil {
		writeError(writer, err)
		return
	}
	incidents, err := s.config.Store.Incidents(ctx, domain.IncidentFilter{
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
	})
	if err != nil {
		writeError(writer, err)
		return
	}
	issues, err := s.config.Store.RemediationIssues(ctx, domain.RemediationIssueFilter{
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
	})
	if err != nil {
		writeError(writer, err)
		return
	}
	playbooks, err := playbook.Discover(s.config.ProjectRoot, s.config.ProjectRoot)
	if err != nil {
		writeError(writer, err)
		return
	}
	services, err := s.config.Store.Services(ctx, filter)
	if err != nil {
		writeError(writer, err)
		return
	}
	signals, err := s.config.Store.SignalDefinitions(ctx, filter)
	if err != nil {
		writeError(writer, err)
		return
	}
	queries, err := s.config.Store.QueryDefinitions(ctx, domain.QueryFilter{
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
	})
	if err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, Snapshot{
		Project: Project{
			Name:        s.config.ProjectName,
			WorkspaceID: s.config.WorkspaceID,
			ProjectID:   s.config.ProjectID,
		},
		Stats:          stats,
		Investigations: nonNil(investigations),
		Incidents:      nonNil(incidents),
		Issues:         nonNil(issues),
		Playbooks:      nonNil(playbooks),
		Catalog: Catalog{
			Services: nonNil(services),
			Signals:  nonNil(signals),
			Queries:  nonNil(queries),
		},
	})
}

func (s *Server) handleInvestigation(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	if id == "" {
		writeJSON(writer, http.StatusBadRequest, map[string]string{"error": "investigation ID is required"})
		return
	}
	ctx := request.Context()
	session, found, err := s.config.Store.InvestigationSession(
		ctx,
		s.config.WorkspaceID,
		s.config.ProjectID,
		id,
	)
	if err != nil {
		writeError(writer, err)
		return
	}
	if !found {
		writeJSON(writer, http.StatusNotFound, map[string]string{"error": "investigation not found"})
		return
	}
	messages, err := s.config.Store.InvestigationMessages(ctx, session.WorkspaceID, session.ProjectID, id)
	if err != nil {
		writeError(writer, err)
		return
	}
	executions, err := s.config.Store.InvestigationToolExecutions(ctx, session.WorkspaceID, session.ProjectID, id)
	if err != nil {
		writeError(writer, err)
		return
	}
	outcomes, err := s.config.Store.InvestigationOutcomes(ctx, session.WorkspaceID, session.ProjectID, id)
	if err != nil {
		writeError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, InvestigationDetail{
		Session:        session,
		Messages:       nonNil(messages),
		ToolExecutions: nonNil(executions),
		Outcomes:       nonNil(outcomes),
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		writer.Header().Set("Referrer-Policy", "no-referrer")
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		writer.Header().Set("X-Frame-Options", "DENY")
		if !validLoopbackRequestHost(request.Host) {
			writeJSON(writer, http.StatusForbidden, map[string]string{"error": "invalid local UI host"})
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func validLoopbackRequestHost(value string) bool {
	host := value
	if splitHost, _, err := net.SplitHostPort(value); err == nil {
		host = splitHost
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeError(writer http.ResponseWriter, err error) {
	writeJSON(writer, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

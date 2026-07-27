package query

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/niuguy/opslens/internal/domain"
	"github.com/niuguy/opslens/internal/telemetry"
	telemetryjaeger "github.com/niuguy/opslens/internal/telemetry/jaeger"
	telemetryloki "github.com/niuguy/opslens/internal/telemetry/loki"
	telemetryprometheus "github.com/niuguy/opslens/internal/telemetry/prometheus"
	telemetrytempo "github.com/niuguy/opslens/internal/telemetry/tempo"
)

type QueryCatalog interface {
	QueryDefinitions(context.Context, domain.QueryFilter) ([]domain.QueryDefinition, error)
	SignalDefinitions(context.Context, domain.CatalogFilter) ([]domain.SignalDefinition, error)
}

type LiveQueryConfig struct {
	WorkspaceID     string
	ProjectID       string
	PrometheusURL   string
	PrometheusToken string
	LokiURL         string
	LokiAuth        telemetryloki.Authentication
	TempoURL        string
	TempoAuth       telemetrytempo.Authentication
	JaegerURL       string
	JaegerToken     string
}

type LiveQueryRequest struct {
	QueryName  string
	ServiceKey string
	Window     telemetry.TimeWindow
	Step       time.Duration
	Limit      int
}

type LiveQueryService struct {
	catalog QueryCatalog
	config  LiveQueryConfig
}

func NewLiveQueryService(
	catalog QueryCatalog,
	config LiveQueryConfig,
) *LiveQueryService {
	return &LiveQueryService{catalog: catalog, config: config}
}

func (s *LiveQueryService) Prometheus(
	ctx context.Context,
	request LiveQueryRequest,
) (domain.ObservationWindow, error) {
	query, err := s.query(ctx, request, domain.QueryLanguagePromQL)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	source := telemetryprometheus.New(
		s.config.PrometheusURL,
		s.config.PrometheusToken,
		query,
		request.Step,
	)
	return s.capture(ctx, source, request)
}

func (s *LiveQueryService) Loki(
	ctx context.Context,
	request LiveQueryRequest,
) (domain.ObservationWindow, error) {
	query, err := s.query(ctx, request, domain.QueryLanguageLogQL)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	source := telemetryloki.New(
		s.config.LokiURL,
		s.config.LokiAuth,
		query,
		request.Limit,
	)
	return s.capture(ctx, source, request)
}

func (s *LiveQueryService) Tempo(
	ctx context.Context,
	request LiveQueryRequest,
) (domain.ObservationWindow, error) {
	query, err := s.query(ctx, request, domain.QueryLanguageTraceQL)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	source := telemetrytempo.New(
		s.config.TempoURL,
		s.config.TempoAuth,
		query,
		request.Limit,
	)
	return s.capture(ctx, source, request)
}

func (s *LiveQueryService) Jaeger(
	ctx context.Context,
	request LiveQueryRequest,
) (domain.ObservationWindow, error) {
	query, err := s.query(ctx, request, domain.QueryLanguageJaeger)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	source := telemetryjaeger.New(
		s.config.JaegerURL,
		s.config.JaegerToken,
		query,
		request.Limit,
	)
	return s.capture(ctx, source, request)
}

func (s *LiveQueryService) query(
	ctx context.Context,
	request LiveQueryRequest,
	language domain.QueryLanguage,
) (domain.QueryDefinition, error) {
	if s.catalog == nil ||
		strings.TrimSpace(s.config.WorkspaceID) == "" ||
		strings.TrimSpace(s.config.ProjectID) == "" {
		return domain.QueryDefinition{}, errors.New(
			"live telemetry query catalog and scope are required",
		)
	}
	if strings.TrimSpace(request.QueryName) == "" {
		return domain.QueryDefinition{}, errors.New(
			"cataloged telemetry query name or ID is required",
		)
	}
	if strings.TrimSpace(request.ServiceKey) == "" {
		return domain.QueryDefinition{}, errors.New("telemetry service key is required")
	}
	if err := request.Window.Validate(); err != nil {
		return domain.QueryDefinition{}, err
	}
	queries, err := s.catalog.QueryDefinitions(ctx, domain.QueryFilter{
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
		ServiceKey:  request.ServiceKey,
		Language:    language,
	})
	if err != nil {
		return domain.QueryDefinition{}, err
	}
	return SelectCatalogQuery(queries, request.QueryName, language)
}

func (s *LiveQueryService) capture(
	ctx context.Context,
	source telemetry.Source,
	request LiveQueryRequest,
) (domain.ObservationWindow, error) {
	observation, err := source.CaptureWindow(
		ctx,
		request.Window,
		telemetry.Filter{ServiceKey: request.ServiceKey},
	)
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	observation.WorkspaceID = s.config.WorkspaceID
	observation.ProjectID = s.config.ProjectID
	definitions, err := s.catalog.SignalDefinitions(ctx, domain.CatalogFilter{
		WorkspaceID: s.config.WorkspaceID,
		ProjectID:   s.config.ProjectID,
		ServiceKey:  request.ServiceKey,
	})
	if err != nil {
		return domain.ObservationWindow{}, err
	}
	telemetry.AlignCatalog(&observation, definitions)
	return observation, nil
}

func SelectCatalogQuery(
	queries []domain.QueryDefinition,
	name string,
	language domain.QueryLanguage,
) (domain.QueryDefinition, error) {
	var matches []domain.QueryDefinition
	for _, query := range queries {
		if query.ID == name {
			return query, nil
		}
		if query.Name == name {
			matches = append(matches, query)
		}
	}
	switch len(matches) {
	case 0:
		return domain.QueryDefinition{}, fmt.Errorf(
			"%s query %q was not found for the selected service",
			queryLanguageName(language),
			name,
		)
	case 1:
		return matches[0], nil
	default:
		ids := make([]string, 0, len(matches))
		for _, match := range matches {
			ids = append(ids, match.ID)
		}
		return domain.QueryDefinition{}, fmt.Errorf(
			"%s query name %q is ambiguous; pass one matching ID: %s",
			queryLanguageName(language),
			name,
			strings.Join(ids, ", "),
		)
	}
}

func queryLanguageName(language domain.QueryLanguage) string {
	switch language {
	case domain.QueryLanguagePromQL:
		return "PromQL"
	case domain.QueryLanguageLogQL:
		return "LogQL"
	case domain.QueryLanguageTraceQL:
		return "TraceQL"
	case domain.QueryLanguageJaeger:
		return "Jaeger"
	default:
		return string(language)
	}
}

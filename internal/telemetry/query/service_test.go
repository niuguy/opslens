package query

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/feng/opslens/internal/domain"
	"github.com/feng/opslens/internal/telemetry"
)

func TestLiveQueryServiceLokiUsesCatalogAndAlignsScope(t *testing.T) {
	start := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		values := request.URL.Query()
		if request.URL.Path != "/loki/api/v1/query_range" ||
			values.Get("query") != `{service_name="payment"} |= "refused"` ||
			values.Get("limit") != "1000" {
			t.Errorf("unexpected Loki request: %s %v", request.URL.Path, values)
		}
		fmt.Fprint(writer, `{
  "status": "success",
  "data": {
    "resultType": "streams",
    "result": [{
      "stream": {"signal": "payment_connection_refused", "level": "error"},
      "values": [["1785056400000000000", "connection refused"]]
    }]
  }
}`)
	}))
	defer server.Close()

	catalog := &stubQueryCatalog{
		queries: []domain.QueryDefinition{{
			ID:         "query-log-1",
			ServiceKey: "shop/payment",
			Name:       "payment errors",
			Language:   domain.QueryLanguageLogQL,
			Query:      `{service_name="payment"} |= "refused"`,
		}},
		signals: []domain.SignalDefinition{{
			ServiceKey: "shop/payment",
			Kind:       domain.SignalKindLog,
			Name:       "payment_connection_refused",
		}},
	}
	service := NewLiveQueryService(catalog, LiveQueryConfig{
		WorkspaceID: "workspace-a",
		ProjectID:   "checkout",
		LokiURL:     server.URL,
	})
	got, err := service.Loki(context.Background(), LiveQueryRequest{
		QueryName:  "payment errors",
		ServiceKey: "shop/payment",
		Window: telemetry.TimeWindow{
			Start: start,
			End:   start.Add(time.Minute),
		},
		Limit: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.WorkspaceID != "workspace-a" ||
		got.ProjectID != "checkout" ||
		got.Provider != "loki" ||
		got.ServiceKey != "shop/payment" ||
		len(got.RepresentativeLogs) != 1 ||
		len(got.UnmatchedSignals) != 0 {
		t.Fatalf("unexpected observation: %+v", got)
	}
	if catalog.queryFilter.WorkspaceID != "workspace-a" ||
		catalog.queryFilter.ProjectID != "checkout" ||
		catalog.queryFilter.ServiceKey != "shop/payment" ||
		catalog.queryFilter.Language != domain.QueryLanguageLogQL {
		t.Fatalf("unexpected query filter: %+v", catalog.queryFilter)
	}
}

func TestSelectCatalogQuerySupportsIDAndRejectsAmbiguousName(t *testing.T) {
	queries := []domain.QueryDefinition{
		{ID: "query-1", Name: "errors"},
		{ID: "query-2", Name: "errors"},
	}
	got, err := SelectCatalogQuery(
		queries,
		"query-2",
		domain.QueryLanguageLogQL,
	)
	if err != nil || got.ID != "query-2" {
		t.Fatalf("select by ID: got %+v, err %v", got, err)
	}
	_, err = SelectCatalogQuery(
		queries,
		"errors",
		domain.QueryLanguageLogQL,
	)
	if err == nil ||
		!strings.Contains(err.Error(), "ambiguous") ||
		!strings.Contains(err.Error(), "query-1, query-2") {
		t.Fatalf("expected ambiguity error, got %v", err)
	}
}

type stubQueryCatalog struct {
	queries     []domain.QueryDefinition
	signals     []domain.SignalDefinition
	queryFilter domain.QueryFilter
}

func (c *stubQueryCatalog) QueryDefinitions(
	_ context.Context,
	filter domain.QueryFilter,
) ([]domain.QueryDefinition, error) {
	c.queryFilter = filter
	return c.queries, nil
}

func (c *stubQueryCatalog) SignalDefinitions(
	context.Context,
	domain.CatalogFilter,
) ([]domain.SignalDefinition, error) {
	return c.signals, nil
}

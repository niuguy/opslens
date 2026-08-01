package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEmitFailurePublishesLokiEventAndMetric(t *testing.T) {
	var captured lokiPush
	loki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/loki/api/v1/push" {
			t.Fatalf("unexpected Loki request: %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Fatalf("decode Loki request: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer loki.Close()

	g := &generator{
		startedAt: time.Now().UTC().Add(-time.Minute),
		lokiURL:   loki.URL,
		client:    loki.Client(),
	}
	g.emitFailure(context.Background())

	if g.failures.Load() != 1 {
		t.Fatalf("failures = %d, want 1", g.failures.Load())
	}
	if len(captured.Streams) != 1 || captured.Streams[0].Stream["service_name"] != "checkout" {
		t.Fatalf("unexpected Loki stream: %+v", captured.Streams)
	}
	if len(captured.Streams[0].Values) != 1 ||
		!strings.Contains(captured.Streams[0].Values[0][1], "payment request failed") ||
		!strings.Contains(captured.Streams[0].Values[0][1], "connection refused") {
		t.Fatalf("unexpected Loki values: %+v", captured.Streams[0].Values)
	}

	recorder := httptest.NewRecorder()
	g.metrics(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(recorder.Body.String(), "checkout_payment_failures_total") ||
		!strings.Contains(recorder.Body.String(), "} 1") {
		t.Fatalf("unexpected metrics response: %s", recorder.Body.String())
	}
}

func TestRejectedLokiEventDoesNotIncrementMetric(t *testing.T) {
	loki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
	}))
	defer loki.Close()

	g := &generator{lokiURL: loki.URL, client: loki.Client()}
	g.emitFailure(context.Background())
	if g.failures.Load() != 0 {
		t.Fatalf("failures = %d, want 0", g.failures.Load())
	}
}

func TestInvestigationPromptUsesCurrentBoundedWindow(t *testing.T) {
	g := &generator{startedAt: time.Now().UTC().Add(-20 * time.Minute)}
	recorder := httptest.NewRecorder()
	g.investigationPrompt(recorder, httptest.NewRequest(http.MethodGet, "/investigation-prompt", nil))
	body, err := io.ReadAll(recorder.Result().Body)
	if err != nil {
		t.Fatal(err)
	}
	prompt := string(body)
	for _, expected := range []string{
		"service shop/checkout",
		"Search the catalog first",
		"Loki and Prometheus",
		"do not create an incident or issue",
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("prompt missing %q: %s", expected, prompt)
		}
	}
}

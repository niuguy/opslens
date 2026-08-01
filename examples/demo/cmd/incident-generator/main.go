package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const serviceKey = "shop/checkout"

type generator struct {
	startedAt time.Time
	lokiURL   string
	interval  time.Duration
	client    *http.Client
	failures  atomic.Uint64
	sequence  atomic.Uint64
}

type lokiPush struct {
	Streams []lokiStream `json:"streams"`
}

type lokiStream struct {
	Stream map[string]string `json:"stream"`
	Values [][]string        `json:"values"`
}

func main() {
	listenAddress := environment("LISTEN_ADDR", ":8080")
	interval, err := time.ParseDuration(environment("FAILURE_INTERVAL", "1s"))
	if err != nil || interval < 100*time.Millisecond {
		log.Fatalf("FAILURE_INTERVAL must be a duration of at least 100ms")
	}
	g := &generator{
		startedAt: time.Now().UTC(),
		lokiURL:   strings.TrimRight(environment("LOKI_URL", "http://loki:3100"), "/"),
		interval:  interval,
		client:    &http.Client{Timeout: 5 * time.Second},
	}

	ctx, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT,
		syscall.SIGTERM,
	)
	defer stop()
	go g.generate(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", g.health)
	mux.HandleFunc("GET /metrics", g.metrics)
	mux.HandleFunc("GET /scenario", g.scenario)
	mux.HandleFunc("GET /investigation-prompt", g.investigationPrompt)
	server := &http.Server{
		Addr:              listenAddress,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownContext)
	}()
	log.Printf(
		"incident generator listening on %s; Loki=%s; interval=%s",
		listenAddress,
		g.lokiURL,
		g.interval,
	)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func (g *generator) generate(ctx context.Context) {
	ticker := time.NewTicker(g.interval)
	defer ticker.Stop()
	g.emitFailure(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.emitFailure(ctx)
		}
	}
}

func (g *generator) emitFailure(ctx context.Context) {
	sequence := g.sequence.Add(1)
	now := time.Now().UTC()
	line := fmt.Sprintf(
		`level=error service=checkout event=payment_request_failed order_id=demo-%06d error.type=connection_refused payment.address=payment:50051 message="payment request failed: rpc error: code = Unavailable desc = dial tcp payment:50051: connect: connection refused"`,
		sequence,
	)
	payload := lokiPush{Streams: []lokiStream{{
		Stream: map[string]string{
			"environment":  "demo",
			"level":        "error",
			"scenario":     "payment-unreachable",
			"service_name": "checkout",
		},
		Values: [][]string{{strconv.FormatInt(now.UnixNano(), 10), line}},
	}}}
	encoded, err := json.Marshal(payload)
	if err != nil {
		log.Printf("encode Loki event: %v", err)
		return
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		g.lokiURL+"/loki/api/v1/push",
		bytes.NewReader(encoded),
	)
	if err != nil {
		log.Printf("create Loki push: %v", err)
		return
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := g.client.Do(request)
	if err != nil {
		log.Printf("Loki is not ready: %v", err)
		return
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		log.Printf("Loki rejected fixture event: HTTP %s", response.Status)
		return
	}
	g.failures.Add(1)
	log.Print(line)
}

func (g *generator) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = fmt.Fprintln(w, "ok")
}

func (g *generator) metrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = fmt.Fprintln(w, "# HELP checkout_payment_failures_total Checkout payment requests that failed while calling payment.")
	_, _ = fmt.Fprintln(w, "# TYPE checkout_payment_failures_total counter")
	_, _ = fmt.Fprintf(
		w,
		"checkout_payment_failures_total{service_name=\"checkout\",error_type=\"connection_refused\",scenario=\"payment-unreachable\"} %d\n",
		g.failures.Load(),
	)
}

func (g *generator) scenario(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"scenario":    "payment-unreachable",
		"serviceKey":  serviceKey,
		"startedAt":   g.startedAt.Format(time.RFC3339),
		"currentTime": time.Now().UTC().Format(time.RFC3339),
		"failures":    g.failures.Load(),
	})
}

func (g *generator) investigationPrompt(w http.ResponseWriter, _ *http.Request) {
	end := time.Now().UTC().Truncate(time.Second)
	start := g.startedAt.Truncate(time.Second)
	if end.Sub(start) > 15*time.Minute {
		start = end.Add(-15 * time.Minute)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = fmt.Fprintf(
		w,
		"Investigate an active checkout incident for service %s. Customers cannot complete payments. The incident window is %s through %s. Search the catalog first, then use its exact checked-in Loki and Prometheus queries for this window. Correlate representative errors with the failure rate, distinguish observed facts from hypotheses, and do not create an incident or issue without my decision.",
		serviceKey,
		start.Format(time.RFC3339),
		end.Format(time.RFC3339),
	)
}

func environment(name string, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

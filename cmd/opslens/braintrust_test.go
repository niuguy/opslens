package main

import (
	"testing"

	"go.opentelemetry.io/otel"
)

func TestInitBraintrustTracingIsDisabledWithoutAPIKey(t *testing.T) {
	t.Setenv("BRAINTRUST_API_KEY", "")
	before := otel.GetTracerProvider()

	shutdown, err := initBraintrustTracing()
	if err != nil {
		t.Fatalf("initBraintrustTracing() error = %v", err)
	}
	shutdown()

	if got := otel.GetTracerProvider(); got != before {
		t.Fatal("initBraintrustTracing() changed the tracer provider without an API key")
	}
}

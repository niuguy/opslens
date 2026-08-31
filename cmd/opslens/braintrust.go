package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	braintrust "github.com/braintrustdata/braintrust-sdk-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/trace"
)

func initBraintrustTracing() (func(), error) {
	// Keep Braintrust opt-in so normal CLI commands and tests remain quiet when
	// tracing credentials are not configured.
	if strings.TrimSpace(os.Getenv("BRAINTRUST_API_KEY")) == "" {
		return func() {}, nil
	}

	tp := trace.NewTracerProvider()
	otel.SetTracerProvider(tp)

	if _, err := braintrust.New(
		tp,
		braintrust.WithAPIURL("https://api-eu.braintrust.dev"),
		braintrust.WithProjectID("3440522c-6da4-4b0a-baaf-0d7963d7d62d"),
	); err != nil {
		return nil, fmt.Errorf("initialize Braintrust tracing: %w", err)
	}

	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tp.Shutdown(ctx)
	}, nil
}

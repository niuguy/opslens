package model

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const modelTracerName = "github.com/niuguy/opslens/internal/model"

func startModelSpan(
	ctx context.Context,
	name string,
	attributes ...attribute.KeyValue,
) (context.Context, trace.Span) {
	return otel.Tracer(modelTracerName).Start(
		ctx,
		name,
		trace.WithAttributes(attributes...),
	)
}

func finishModelSpan(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}

func setTokenUsage(span trace.Span, usage TokenUsage) {
	span.SetAttributes(
		attribute.Int("llm.usage.input_tokens", usage.InputTokens),
		attribute.Int("llm.usage.output_tokens", usage.OutputTokens),
	)
}

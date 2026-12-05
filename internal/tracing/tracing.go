// Package tracing carries OpenTelemetry trace context across the write
// path. HTTP requests carry it in the traceparent header; commands, outbox
// rows, and deliveries carry it in a traceparent column, so one trace runs
// from the API through the queue database, the processor, the primary
// commit, and delivery. Spans record only IDs, never case data.
//
// Without a configured tracer provider the spans record nothing, but the
// incoming trace context still passes through unchanged.
package tracing

import (
	"context"
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

var propagator = propagation.TraceContext{}

// Tracer is the project's tracer.
func Tracer() trace.Tracer { return otel.Tracer("natcms") }

// FromRequest returns the request's context with its incoming trace context.
func FromRequest(r *http.Request) context.Context {
	return propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
}

// Parent returns the traceparent of ctx's current span, or "" if none.
func Parent(ctx context.Context) string {
	c := propagation.MapCarrier{}
	propagator.Inject(ctx, c)
	return c["traceparent"]
}

// WithParent returns ctx continuing the trace a stored traceparent names.
func WithParent(ctx context.Context, traceparent string) context.Context {
	if traceparent == "" {
		return ctx
	}
	return propagator.Extract(ctx, propagation.MapCarrier{"traceparent": traceparent})
}

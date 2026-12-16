package service

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
)

func (a App) Ready(ctx context.Context) error {
	up, _ := otel.Meter("repasse").Int64Gauge("repasse_dependency_up")
	check := func(name string, fn func(context.Context) error) error {
		child, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		opts := metric.WithAttributes(attribute.String("dependency", name))
		if err := fn(child); err != nil {
			up.Record(ctx, 0, opts)
			return errors.New(name + " unavailable")
		}
		up.Record(ctx, 1, opts)
		return nil
	}
	return errors.Join(check("postgres", a.Store.DB.PingContext), check("sqs", a.Bus.CheckInputs))
}

func (a App) Health() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /live", func(w http.ResponseWriter, r *http.Request) {
		_, span := telemetry.Start(r.Context(), r.Header.Get("traceparent"), "GET /live")
		defer span.End()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, span := telemetry.Start(r.Context(), r.Header.Get("traceparent"), "GET /ready")
		defer span.End()
		if err := a.Ready(ctx); err != nil {
			span.SetStatus(codes.Error, "dependency unavailable")
			http.Error(w, "dependency unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

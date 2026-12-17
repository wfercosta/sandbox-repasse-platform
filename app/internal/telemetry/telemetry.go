package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const exportTimeout = 30 * time.Second

func Init(ctx context.Context, service string) (func(context.Context) error, error) {
	res := resource.NewSchemaless(attribute.String("service.name", service), attribute.String("service.version", "local"), attribute.String("deployment.environment.name", "development"))
	t, err := otlptracehttp.New(ctx, otlptracehttp.WithTimeout(exportTimeout))
	if err != nil {
		return nil, err
	}
	m, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithTimeout(exportTimeout))
	if err != nil {
		return nil, err
	}
	l, err := otlploghttp.New(ctx, otlploghttp.WithTimeout(exportTimeout))
	if err != nil {
		return nil, err
	}
	traces := sdktrace.NewTracerProvider(sdktrace.WithResource(res), sdktrace.WithBatcher(t))
	metrics := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(sdkmetric.NewPeriodicReader(m, sdkmetric.WithInterval(3*time.Second))))
	logs := sdklog.NewLoggerProvider(sdklog.WithResource(res), sdklog.WithProcessor(sdklog.NewBatchProcessor(l)))
	otel.SetTracerProvider(traces)
	otel.SetMeterProvider(metrics)
	handler := otelslog.NewHandler("repasse", otelslog.WithLoggerProvider(logs))
	slog.SetDefault(slog.New(slog.NewMultiHandler(slog.NewJSONHandler(os.Stdout, nil), handler)))
	return func(c context.Context) error {
		return errors.Join(traces.Shutdown(c), metrics.Shutdown(c), logs.Shutdown(c))
	}, nil
}

func Start(ctx context.Context, parent, op string) (context.Context, trace.Span) {
	ctx = propagation.TraceContext{}.Extract(ctx, propagation.MapCarrier{"traceparent": parent})
	return otel.Tracer("repasse").Start(ctx, op)
}

func Flush(shutdown func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := shutdown(ctx); err != nil {
		slog.Warn("telemetry flush failed")
	}
}

func Parent(ctx context.Context) string {
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	return carrier["traceparent"]
}

func Record(ctx context.Context, op, result string, start time.Time, event ...slog.Attr) {
	attrs := metric.WithAttributes(attribute.String("operation", op), attribute.String("result", result))
	meter := otel.Meter("repasse")
	counter, _ := meter.Int64Counter("repasse_operations")
	duration, _ := meter.Float64Histogram("repasse_duration_seconds")
	elapsed := time.Since(start)
	counter.Add(ctx, 1, attrs)
	duration.Record(ctx, elapsed.Seconds(), attrs)
	span := trace.SpanContextFromContext(ctx)
	event = append(event, slog.String("operation", op), slog.String("result", result), slog.Int64("duration_ms", elapsed.Milliseconds()))
	if span.IsValid() {
		event = append(event, slog.String("trace_id", span.TraceID().String()), slog.String("span_id", span.SpanID().String()))
	}
	level := slog.LevelInfo
	if result == "error" || result == "rejected" || result == "conflict" {
		level = slog.LevelWarn
	}
	slog.LogAttrs(ctx, level, "operation", event...)
}

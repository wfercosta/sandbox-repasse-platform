package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"runtime/metrics"
	"sync"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/messaging"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/telemetry"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/worker"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
)

type App struct {
	Store postgres.Store
	Bus   *messaging.Bus
}

func (a App) apply(ctx context.Context, e postgres.Event) error {
	start := time.Now()
	ctx, consumer := telemetry.Start(ctx, e.Traceparent, "sqs.consume")
	defer consumer.End()
	sum := sha256.Sum256([]byte(e.ID))
	event := slog.String("event_ref_hash", hex.EncodeToString(sum[:16]))
	switch e.Kind {
	case "split", "release", "withdraw", "CONFIRMADO", "RECUSADO", "DESCONHECIDO", postgres.FixturePixScheduleConfirmed:
	default:
		consumer.SetStatus(codes.Error, "unrecognized operation")
		telemetry.Record(ctx, "unknown", "rejected", start, event)
		return errors.New("unknown operation")
	}
	ctx, span := telemetry.Start(ctx, "", e.Kind)
	defer span.End()
	e.Traceparent = telemetry.Parent(ctx)
	dbCtx, database := telemetry.Start(ctx, "", "postgres.apply")
	applied, err := a.Store.Apply(dbCtx, e)
	result := "committed"
	switch {
	case errors.Is(err, ledger.ErrConflict), errors.Is(err, postgres.ErrAccountVersion):
		result = "conflict"
	case errors.Is(err, ledger.ErrInvalid), errors.Is(err, ledger.ErrInsufficient):
		result = "rejected"
	case err != nil:
		result = "error"
	case !applied:
		result = "duplicate"
	}
	if err != nil {
		database.SetStatus(codes.Error, result)
		span.SetStatus(codes.Error, result)
		consumer.SetStatus(codes.Error, result)
	}
	database.End()
	telemetry.Record(ctx, e.Kind, result, start, event, slog.String("causation_span_id", consumer.SpanContext().SpanID().String()))
	return err
}

func (a App) observe(ctx context.Context) error {
	recordRuntime(ctx)
	readyErr := a.Ready(ctx)
	var reserved, count, age int64
	err := a.Store.DB.QueryRowContext(ctx, `SELECT
  (SELECT count(*) FROM payout.saque WHERE status_agendamento <> 'RECUSADO'
    AND status_transferencia IN ('PENDENTE','DESCONHECIDA')),
  count(*),
  coalesce(extract(epoch from now()-min(criada_em))::bigint,0)
  FROM public.outbox WHERE publicada_em IS NULL`).Scan(&reserved, &count, &age)
	if err != nil {
		return err
	}
	meter := otel.Meter("repasse")
	pending, _ := meter.Int64Gauge("repasse_pending_withdrawals")
	outbox, _ := meter.Int64Gauge("repasse_outbox_pending")
	oldest, _ := meter.Int64Gauge("repasse_oldest_outbox_seconds")
	pending.Record(ctx, reserved)
	outbox.Record(ctx, count)
	oldest.Record(ctx, age)
	return readyErr
}

func recordRuntime(ctx context.Context) {
	samples := []metrics.Sample{{Name: "/sched/goroutines:goroutines"}, {Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(samples)
	meter := otel.Meter("repasse")
	goroutines, _ := meter.Int64Gauge("repasse_go_goroutines")
	heap, _ := meter.Int64Gauge("repasse_go_heap_bytes")
	goroutines.Record(ctx, int64(samples[0].Value.Uint64()))
	heap.Record(ctx, int64(samples[1].Value.Uint64()))
}

// Run consumes the service inputs. Outbox publication belongs to its own consumer.
func (a App) Run(ctx context.Context) {
	var workers sync.WaitGroup
	for _, queue := range []string{a.Bus.Events, a.Bus.Results} {
		workers.Go(func() {
			worker.Run(ctx, "consume", 20*time.Millisecond, func(task context.Context) error {
				return a.Bus.Consume(task, queue, a.apply)
			})
		})
	}
	workers.Go(func() { worker.Run(ctx, "observe", 3*time.Second, a.observe) })
	workers.Wait()
}

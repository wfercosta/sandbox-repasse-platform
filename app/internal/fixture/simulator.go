// Package fixture runs the external participants of the local exercise.
package fixture

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/messaging"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/telemetry"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/worker"
)

type Simulator struct {
	DB  *sql.DB
	Bus *messaging.Bus
}

// The simulated PSP persists its decision even when the caller loses the response.
func (s Simulator) gateway(ctx context.Context, e postgres.Event) error {
	ctx, span := telemetry.Start(ctx, e.Traceparent, "gateway")
	defer span.End()
	start := time.Now()
	decision := "CONFIRMADO"
	if e.Scenario == "failure" {
		decision = "RECUSADO"
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO fixture.psp_simulado(chave,resultado)
 VALUES ($1,$2) ON CONFLICT DO NOTHING`, e.ID, decision)
	if err != nil {
		return err
	}
	reply := postgres.Event{ID: e.ID, Traceparent: telemetry.Parent(ctx)}
	if e.Scenario == "timeout" {
		// Observe the reservation before resolving the lost response by status lookup.
		var status string
		if err = s.DB.QueryRowContext(ctx, "SELECT status_transferencia FROM payout.saque WHERE chave_idempotencia=$1", e.ID).Scan(&status); err != nil {
			return err
		}
		if status == "PENDENTE" {
			reply.Kind = "DESCONHECIDO"
			if err = s.Bus.Publish(ctx, reply); err != nil {
				return err
			}
			telemetry.Record(ctx, "gateway", "timeout", start)
			if err = wait(ctx, func() (bool, error) {
				err := s.DB.QueryRowContext(ctx, "SELECT status_transferencia FROM payout.saque WHERE chave_idempotencia=$1", e.ID).Scan(&status)
				return status != "PENDENTE", err
			}); err != nil {
				return err
			}
		}
	}
	if err = s.DB.QueryRowContext(ctx, "SELECT resultado FROM fixture.psp_simulado WHERE chave=$1", e.ID).Scan(&reply.Kind); err != nil {
		return err
	}
	if reply.Kind == "CONFIRMADO" {
		scheduled := reply
		scheduled.Kind = postgres.FixturePixScheduleConfirmed
		if err := s.Bus.Publish(ctx, scheduled); err != nil {
			return err
		}
	}
	telemetry.Record(ctx, "gateway", reply.Kind, start)
	return s.Bus.Publish(ctx, reply)
}

func (s Simulator) dispatch(ctx context.Context) error {
	_, err := DispatchOutbox(ctx, s.DB, func(ctx context.Context, e postgres.Event) error {
		start := time.Now()
		ctx, span := telemetry.Start(ctx, e.Traceparent, "publish")
		defer span.End()
		e.Traceparent = telemetry.Parent(ctx)
		if err := s.Bus.Send(ctx, e); err != nil {
			return err
		}
		telemetry.Record(ctx, "publish", "sent", start)
		return nil
	})
	return err
}

// Run drives the outbox and gateway only in the test environment.
func (s Simulator) Run(ctx context.Context) {
	var workers sync.WaitGroup
	workers.Go(func() { worker.Run(ctx, "fixture.outbox", 200*time.Millisecond, s.dispatch) })
	workers.Go(func() {
		worker.Run(ctx, "fixture.gateway", 20*time.Millisecond, func(task context.Context) error {
			return s.Bus.Consume(task, s.Bus.Requests, s.gateway)
		})
	})
	workers.Wait()
}

func wait(ctx context.Context, condition func() (bool, error)) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		done, err := condition()
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if done && err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

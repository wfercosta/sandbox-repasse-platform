//go:build integration || component

package component

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/floci-io/testcontainers-floci-go/flociaws"
	tc "github.com/testcontainers/testcontainers-go"
	pg "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/fixture"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/messaging"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/service"
	"github.com/wfercosta/sandbox-repasse-platform/app/migrations"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func postgresContainer(t *testing.T) (string, *sql.DB) {
	ctx := t.Context()
	container, err := pg.Run(ctx, "docker.io/library/postgres:17.12-alpine3.24", pg.WithUsername("migrator"), pg.WithPassword("local"), pg.WithDatabase("repasse"), pg.BasicWaitStrategies())
	tc.CleanupContainer(t, container)
	check(t, err)
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	check(t, err)
	db, err := sql.Open("pgx", dsn)
	check(t, err)
	t.Cleanup(func() { db.Close() })
	return dsn, db
}

func database(t *testing.T) (postgres.Store, *sql.DB, *sql.DB) {
	ctx := t.Context()
	dsn, db := postgresContainer(t)
	check(t, migrations.Run(ctx, db, true))
	check(t, migrations.Run(ctx, db, true))
	openRole := func(name string) *sql.DB {
		u, err := url.Parse(dsn)
		check(t, err)
		u.User = url.UserPassword(name, "local")
		role, err := sql.Open("pgx", u.String())
		check(t, err)
		t.Cleanup(func() { role.Close() })
		check(t, role.PingContext(ctx))
		return role
	}
	return postgres.Store{DB: openRole("repasse")}, openRole("repasse_fixture"), db
}

func queues(t *testing.T) (*messaging.Bus, string) {
	ctx := t.Context()
	floci, err := flociaws.Run(ctx, "docker.io/floci/floci:2.6.0", flociaws.WithDockerSocket(false))
	tc.CleanupContainer(t, floci)
	check(t, err)
	bus, err := messaging.New(floci.GetEndpoint())
	check(t, err)
	check(t, bus.Setup(ctx))
	return bus, floci.GetEndpoint()
}

func TestConcurrentLedger(t *testing.T) {
	ctx := t.Context()
	store, fixtureDB, _ := database(t)
	pay := ledger.Payment{ID: "x", Total: 125000, Items: []ledger.Item{{ID: "1", Seller: "A", Amount: 125000}}}
	e := postgres.Event{Kind: "split", ID: "x", Payment: &pay}
	race := func(a, b postgres.Event, wantErr error) {
		t.Helper()
		start := make(chan struct{})
		type result struct {
			ok  bool
			err error
		}
		results := make(chan result, 2)
		for _, event := range []postgres.Event{a, b} {
			go func() { <-start; ok, err := store.Apply(ctx, event); results <- result{ok, err} }()
		}
		close(start)
		first, second := <-results, <-results
		if !first.ok {
			first, second = second, first
		}
		if !first.ok || first.err != nil || second.ok || !errors.Is(second.err, wantErr) {
			t.Fatal(first, second)
		}
	}
	race(e, e, nil)
	pay.Total++
	_, err := store.Apply(ctx, e)
	if !errors.Is(err, ledger.ErrConflict) {
		t.Fatal(err)
	}
	now := time.Now()
	_, err = store.Apply(ctx, postgres.Event{Kind: "release", ID: "x", Delivered: now.Add(-200 * time.Hour), Reconciled: now, AsOf: now})
	check(t, err)
	a := postgres.Event{Kind: "withdraw", ID: "a", Seller: "A", Amount: 80000, Scenario: "success"}
	b := a
	b.ID = "b"
	race(a, b, ledger.ErrInsufficient)
	balance, err := store.Balance(ctx, "VENDEDOR:A:DISPONIVEL")
	check(t, err)
	var requests, movements int
	check(t, store.DB.QueryRow("SELECT (SELECT count(*) FROM public.outbox),(SELECT count(*) FROM ledger.movimentacao)").Scan(&requests, &movements))
	if requests != 1 || balance != 30000 || movements != 4 {
		t.Fatal(requests, balance, movements)
	}
	var sent string
	failed := errors.New("publisher crash")
	_, err = fixture.DispatchOutbox(ctx, fixtureDB, func(_ context.Context, e postgres.Event) error { sent = e.ID; return failed })
	if !errors.Is(err, failed) {
		t.Fatal(err)
	}
	_, err = store.DB.ExecContext(ctx, "UPDATE public.outbox SET publicada_em=now()")
	var forbidden interface{ SQLState() string }
	if !errors.As(err, &forbidden) || forbidden.SQLState() != "42501" {
		t.Fatalf("ledger role can publish outbox: %v", err)
	}
	_, err = fixtureDB.ExecContext(ctx, "UPDATE public.outbox SET processamento_ate=now()-interval '1 minute'")
	check(t, err)
	ok, err := fixture.DispatchOutbox(ctx, fixtureDB, func(_ context.Context, e postgres.Event) error {
		if sent == "" || sent != e.ID {
			return fmt.Errorf("retry mismatch")
		}
		return nil
	})
	check(t, err)
	if !ok {
		t.Fatal("message lost")
	}
	unknown := postgres.Event{Kind: "DESCONHECIDO", ID: sent}
	ok, err = store.Apply(ctx, unknown)
	check(t, err)
	if !ok {
		t.Fatal("first unknown reply was not recorded")
	}
	ok, err = store.Apply(ctx, unknown)
	check(t, err)
	if ok {
		t.Fatal("unknown reply was processed twice")
	}
	reserved, err := store.Balance(ctx, ledger.Account("A", "RESERVADO_SAQUE"))
	check(t, err)
	if reserved != 80000 {
		t.Fatalf("unknown reply released funds: %d", reserved)
	}
	race(postgres.Event{Kind: "RECUSADO", ID: sent}, postgres.Event{Kind: "CONFIRMADO", ID: sent}, ledger.ErrConflict)
	var outcomes, replies, linked int
	check(t, store.DB.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM ledger.movimentacao WHERE chave_idempotencia=$1),
 (SELECT count(*) FROM public.inbox WHERE origem IN ('CONFIRMADO','RECUSADO')),
 (SELECT count(*) FROM ledger.movimentacao m
  JOIN ledger.movimentacao reserva ON reserva.id=m.movimentacao_original_id
  WHERE m.chave_idempotencia=$1 AND reserva.chave_idempotencia=$2)`, "outcome:"+sent, "reserve:"+sent).Scan(&outcomes, &replies, &linked))
	reserved, err = store.Balance(ctx, ledger.Account("A", "RESERVADO_SAQUE"))
	check(t, err)
	if outcomes != 1 || replies != 1 || linked != 1 || reserved != 0 {
		t.Fatalf("outcomes=%d replies=%d linked=%d reserved=%d", outcomes, replies, linked, reserved)
	}
}

func TestComponent(t *testing.T) {
	store, fixtureDB, _ := database(t)
	provisioned, endpoint := queues(t)
	simulator := fixture.Simulator{DB: fixtureDB, Bus: provisioned}
	bus, err := messaging.New(endpoint)
	check(t, err)
	check(t, bus.Connect(t.Context()))
	app := service.App{Store: store, Bus: bus}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	var wg sync.WaitGroup
	wg.Go(func() { app.Run(ctx) })
	wg.Go(func() { simulator.Run(ctx) })
	defer wg.Wait()
	defer cancel()
	for _, mode := range []string{"success", "timeout", "failure", "success"} {
		check(t, simulator.Demo(ctx, mode))
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var both int
		check(t, store.DB.QueryRowContext(ctx, `SELECT count(*) FROM payout.saque
			WHERE status_agendamento='CONFIRMADO' AND status_transferencia='CONFIRMADA'`).Scan(&both))
		if both == 2 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("observed %d withdrawals with both fixture stages, want 2", both)
		case <-ticker.C:
		}
	}
	var count int
	check(t, app.Store.DB.QueryRow(`SELECT count(*) FROM (
 SELECT movimentacao_id FROM ledger.lancamento GROUP BY movimentacao_id
 HAVING sum(CASE natureza WHEN 'DEBITO' THEN valor ELSE -valor END)<>0) AS inconsistent`).Scan(&count))
	if count != 0 {
		t.Fatal("unbalanced", count)
	}
	check(t, app.Store.DB.QueryRowContext(ctx, `SELECT count(*) FROM (
		SELECT c.id FROM ledger.conta c LEFT JOIN ledger.lancamento l ON c.id=l.conta_id
		GROUP BY c.id, c.codigo, c.saldo, c.versao
		HAVING c.saldo <> coalesce(sum(CASE WHEN
		  (c.codigo IN ('BANCO','RECEBIVEIS')) = (l.natureza='DEBITO')
		  THEN l.valor ELSE -l.valor END),0)
		  OR c.versao <> count(l.id) OR c.versao <> coalesce(max(l.versao_conta),0)
	) AS inconsistent`).Scan(&count))
	if count != 0 {
		t.Fatal("inconsistent balance or account version", count)
	}
}

func TestAtomicOutboxAndInbox(t *testing.T) {
	store, _, admin := database(t)
	ctx := t.Context()
	payment := ledger.Payment{ID: "p", Total: 10000, Items: []ledger.Item{{ID: "item", Seller: "A", Amount: 10000}}}
	_, err := store.Apply(ctx, postgres.Event{Kind: "split", ID: payment.ID, Payment: &payment})
	check(t, err)
	now := time.Now()
	_, err = store.Apply(ctx, postgres.Event{Kind: "release", ID: payment.ID, Delivered: now.Add(-8 * 24 * time.Hour), Reconciled: now, AsOf: now})
	check(t, err)

	// Fail the last write of the withdrawal so every earlier effect must roll back.
	_, err = admin.ExecContext(ctx, "ALTER TABLE public.outbox ADD CONSTRAINT injected_failure CHECK (correlacao_id <> 'w')")
	check(t, err)
	e := postgres.Event{Kind: "withdraw", ID: "w", Seller: "A", Amount: 1000, Scenario: "success"}
	_, err = store.Apply(ctx, e)
	var rejected interface{ SQLState() string }
	if !errors.As(err, &rejected) || rejected.SQLState() != "23514" {
		t.Fatalf("outbox constraint did not fail: %v", err)
	}

	var effects int
	check(t, admin.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM public.inbox WHERE origem='withdraw' AND mensagem_ref='w') +
		(SELECT count(*) FROM public.outbox WHERE correlacao_id='w') +
		(SELECT count(*) FROM payout.saque WHERE chave_idempotencia='w') +
		(SELECT count(*) FROM ledger.movimentacao WHERE chave_idempotencia='reserve:w') +
		(SELECT count(*) FROM ledger.lancamento l JOIN ledger.movimentacao m ON m.id=l.movimentacao_id
		 WHERE m.chave_idempotencia='reserve:w')`).Scan(&effects))
	var balance, version int64
	check(t, admin.QueryRowContext(ctx, "SELECT saldo, versao FROM ledger.conta WHERE codigo='VENDEDOR:A:DISPONIVEL'").Scan(&balance, &version))
	if effects != 0 || balance != 8800 || version != 1 {
		t.Fatalf("partial withdrawal: effects=%d balance=%d version=%d", effects, balance, version)
	}
	_, err = admin.ExecContext(ctx, "ALTER TABLE public.outbox DROP CONSTRAINT injected_failure")
	check(t, err)
	for _, want := range []bool{true, false} {
		applied, err := store.Apply(ctx, e)
		check(t, err)
		if applied != want {
			t.Fatalf("applied=%t, want %t", applied, want)
		}
	}
	var outbound int
	check(t, admin.QueryRowContext(ctx, `SELECT count(*) FROM public.outbox o
		JOIN payout.saque s ON s.id=o.origem_id
		JOIN ledger.movimentacao reserva ON reserva.id=s.movimentacao_reserva_ref AND reserva.saque_ref=s.id
		JOIN ledger.conta c ON c.id=s.conta_disponivel_ref
		WHERE o.correlacao_id='w' AND s.chave_idempotencia='w'
		  AND o.schema_origem='payout' AND o.tipo_origem='saque' AND o.tipo_mensagem=$1
		  AND o.versao_mensagem=1 AND c.codigo='VENDEDOR:A:DISPONIVEL'`, postgres.PixScheduleCommand).Scan(&outbound))
	if outbound != 1 {
		t.Fatalf("expected one outbox message, got %d", outbound)
	}
}

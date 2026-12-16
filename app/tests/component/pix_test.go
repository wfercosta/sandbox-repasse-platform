//go:build integration

package component

import (
	"errors"
	"testing"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

func TestPixStages(t *testing.T) {
	store, _, db := database(t)
	ctx := t.Context()
	at := time.Date(2026, 3, 1, 14, 0, 0, 0, time.UTC)
	p := ledger.Payment{ID: "order", Items: []ledger.Item{{ID: "item", Seller: "A", Amount: 10000}}, Total: 10000}
	event := func(e postgres.Event) {
		t.Helper()
		applied, err := store.Apply(ctx, e)
		check(t, err)
		if !applied {
			t.Fatal("expected fixture event to apply")
		}
	}
	event(postgres.Event{Kind: "split", ID: "paid", Payment: &p})
	event(postgres.Event{Kind: "release", ID: p.ID, Delivered: at.Add(-7 * 24 * time.Hour), Reconciled: at, AsOf: at})
	reserve := func(ref string, amount ledger.Cents) string {
		t.Helper()
		event(postgres.Event{Kind: "withdraw", ID: ref, Seller: "A", Amount: amount, Scenario: "success"})
		var id string
		check(t, db.QueryRowContext(ctx, "SELECT id FROM payout.saque WHERE chave_idempotencia=$1", ref).Scan(&id))
		return id
	}
	states := func(id, schedule, transfer string) {
		t.Helper()
		var a, b string
		check(t, db.QueryRowContext(ctx, "SELECT status_agendamento,status_transferencia FROM payout.saque WHERE id=$1", id).Scan(&a, &b))
		if a != schedule || b != transfer {
			t.Fatalf("schedule=%s transfer=%s, want %s and %s", a, b, schedule, transfer)
		}
	}
	balances := func(available, reserved ledger.Cents) {
		t.Helper()
		got, err := store.Position(ctx, "A")
		check(t, err)
		if got.Available != available || got.Reserved != reserved {
			t.Fatalf("position=%+v, want available=%d reserved=%d", got, available, reserved)
		}
	}
	record := func(n postgres.PixNotice, expected bool) {
		t.Helper()
		if n.OccurredAt.IsZero() {
			n.OccurredAt = at
		}
		got, err := store.RecordPixNotice(ctx, n)
		check(t, err)
		if got != expected {
			t.Fatalf("record %s = %t, want %t", n.EventRef, got, expected)
		}
	}

	first := reserve("first", 2000)
	states(first, "PENDENTE", "PENDENTE")
	record(postgres.PixNotice{WithdrawalID: first, EventRef: "schedule-timeout", Kind: postgres.PixScheduleUnknown}, true)
	states(first, "DESCONHECIDO", "PENDENTE")
	balances(6800, 2000)
	scheduled := postgres.PixNotice{WithdrawalID: first, EventRef: "scheduled", Kind: postgres.PixScheduleConfirmed,
		Reference: "schedule-reference", OccurredAt: at.Add(time.Minute)}
	record(scheduled, true)
	record(scheduled, false)
	changed := scheduled
	changed.Reference = "inconsistent-schedule"
	if _, err := store.RecordPixNotice(ctx, changed); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("same event reference with changed contents: %v", err)
	}
	states(first, "CONFIRMADO", "PENDENTE")
	balances(6800, 2000)
	record(postgres.PixNotice{WithdrawalID: first, EventRef: "transfer-timeout", Kind: postgres.PixTransferUnknown}, true)
	states(first, "CONFIRMADO", "DESCONHECIDA")
	balances(6800, 2000)
	record(postgres.PixNotice{WithdrawalID: first, EventRef: "settled", Kind: postgres.PixTransferConfirmed, Reference: "transfer-reference"}, true)
	record(postgres.PixNotice{WithdrawalID: first, EventRef: "late-rejection", Kind: postgres.PixTransferRejected}, true)
	states(first, "CONFIRMADO", "CONFIRMADA")
	balances(6800, 0)

	second := reserve("second", 800)
	record(postgres.PixNotice{WithdrawalID: second, EventRef: "bad-configuration",
		Kind: postgres.PixScheduleRejected, ReturnCode: "fixture-rejected"}, true)
	record(postgres.PixNotice{WithdrawalID: second, EventRef: "late-confirmation", Kind: postgres.PixTransferConfirmed}, true)
	states(second, "RECUSADO", "PENDENTE")
	balances(6800, 0)

	third := reserve("third", 400)
	record(postgres.PixNotice{WithdrawalID: third, EventRef: "transfer-first", Kind: postgres.PixTransferConfirmed}, true)
	record(postgres.PixNotice{WithdrawalID: third, EventRef: "schedule-after", Kind: postgres.PixScheduleConfirmed}, true)
	states(third, "CONFIRMADO", "CONFIRMADA")
	balances(6400, 0)

	var history, outcomes int
	check(t, db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM payout.evento_saque WHERE ocorrido_em IS NOT NULL),
		(SELECT count(*) FROM ledger.movimentacao WHERE tipo IN ('LIQUIDACAO_SAQUE','DEVOLUCAO_RESERVA'))`).
		Scan(&history, &outcomes))
	if history != 9 || outcomes != 3 {
		t.Fatalf("history=%d financial outcomes=%d, want 9 and 3", history, outcomes)
	}
	var scheduleRef, transferRef, failureCode string
	check(t, db.QueryRowContext(ctx, `SELECT a.agendamento_ref,a.transferencia_ref,b.codigo_falha_agendamento
		FROM payout.saque a CROSS JOIN payout.saque b WHERE a.id=$1 AND b.id=$2`, first, second).
		Scan(&scheduleRef, &transferRef, &failureCode))
	if scheduleRef != "schedule-reference" || transferRef != "transfer-reference" || failureCode != "fixture-rejected" {
		t.Fatalf("unexpected references %q %q %q", scheduleRef, transferRef, failureCode)
	}
}

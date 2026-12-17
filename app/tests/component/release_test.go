//go:build integration

package component

import (
	"errors"
	"testing"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

func TestAllocationRelease(t *testing.T) {
	store, _, db := database(t)
	ctx := t.Context()
	payment := ledger.Payment{ID: "order", ProviderRef: "psp",
		Items: []ledger.Item{
			{ID: "delivery-first", Seller: "A", Amount: 1000},
			{ID: "reconciliation-first", Seller: "A", Amount: 2000},
			{ID: "pending", Seller: "B", Amount: 1000},
		}, Total: 4000}
	_, err := store.Apply(ctx, postgres.Event{Kind: "split", ID: "confirmed-order", Payment: &payment})
	check(t, err)
	idFor := func(item string) string {
		t.Helper()
		var id string
		check(t, db.QueryRowContext(ctx, `SELECT a.id FROM ledger.alocacao a
			JOIN ledger.pagamento p ON p.id=a.pagamento_id
			WHERE p.provedor_ref=$1 AND p.pagamento_ref=$2 AND a.item_ref=$3`,
			payment.ProviderRef, payment.ID, item).Scan(&id))
		return id
	}

	received := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	conciliatedEarly := received.Add(24 * time.Hour)
	conciliatedLate := received.Add(9 * 24 * time.Hour)
	deliveryFirst, reconciliationFirst, pending := idFor("delivery-first"), idFor("reconciliation-first"), idFor("pending")

	check(t, store.RecordDelivery(ctx, deliveryFirst, received))
	check(t, store.RecordDelivery(ctx, pending, received))
	applied, err := store.ReleaseAllocation(ctx, pending, conciliatedLate)
	check(t, err)
	if applied {
		t.Fatal("delivery alone must leave the allocation pending")
	}
	check(t, store.RecordReconciliation(ctx, deliveryFirst, conciliatedLate))
	check(t, store.RecordReconciliation(ctx, reconciliationFirst, conciliatedEarly))
	check(t, store.RecordDelivery(ctx, reconciliationFirst, received))
	check(t, store.RecordDelivery(ctx, reconciliationFirst, received))
	if err := store.RecordDelivery(ctx, reconciliationFirst, received.Add(time.Hour)); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("inconsistent delivery date: %v", err)
	}

	afterSevenDays := received.Add(7 * 24 * time.Hour)
	for _, before := range []struct {
		id string
		at time.Time
	}{{reconciliationFirst, afterSevenDays.Add(-time.Microsecond)}, {deliveryFirst, afterSevenDays}} {
		applied, err := store.ReleaseAllocation(ctx, before.id, before.at)
		check(t, err)
		if applied {
			t.Fatalf("allocation %s released too early", before.id)
		}
	}

	start := make(chan struct{})
	type result struct {
		applied bool
		err     error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			<-start
			applied, err := store.ReleaseAllocation(ctx, reconciliationFirst, afterSevenDays)
			results <- result{applied: applied, err: err}
		}()
	}
	close(start)
	one, two := <-results, <-results
	check(t, one.err)
	check(t, two.err)
	if one.applied == two.applied {
		t.Fatal("the eligible allocation must be released exactly once")
	}
	available, err := store.Balance(ctx, "VENDEDOR:A:DISPONIVEL")
	check(t, err)
	if available != 1760 {
		t.Fatalf("available before the second allocation: %d", available)
	}

	applied, err = store.ReleaseAllocation(ctx, deliveryFirst, conciliatedLate)
	check(t, err)
	if !applied {
		t.Fatal("the late reconciliation should make its allocation eligible")
	}
	for account, expected := range map[string]ledger.Cents{
		"VENDEDOR:A:DISPONIVEL": 2640, "VENDEDOR:A:A_LIBERAR": 0,
		"VENDEDOR:B:DISPONIVEL": 0, "VENDEDOR:B:A_LIBERAR": 880,
	} {
		got, err := store.Balance(ctx, account)
		check(t, err)
		if got != expected {
			t.Fatalf("account %s: expected %d, got %d", account, expected, got)
		}
	}
	var movements, entries, linked int
	check(t, db.QueryRowContext(ctx, `SELECT count(DISTINCT m.id),count(l.id),count(a.id)
		FROM ledger.movimentacao m JOIN ledger.lancamento l ON m.id=l.movimentacao_id
		LEFT JOIN ledger.alocacao a ON a.id=l.alocacao_id AND a.pagamento_id=m.pagamento_id
			AND a.status='LIBERADA' AND a.liberada_em >= a.elegivel_liberacao_em
		WHERE m.tipo='LIBERACAO_SALDO'`).
		Scan(&movements, &entries, &linked))
	if movements != 2 || entries != 4 || linked != 4 {
		t.Fatalf("releases=%d entries=%d traceable entries=%d", movements, entries, linked)
	}
}

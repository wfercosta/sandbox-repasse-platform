//go:build integration

package component

import (
	"errors"
	"testing"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

func TestRefundItems(t *testing.T) {
	store, _, db := database(t)
	ctx := t.Context()
	p := ledger.Payment{ID: "8812", Freight: 2347, Total: 22347,
		Items: []ledger.Item{
			{ID: "a", Seller: "A", Amount: 2995},
			{ID: "b", Seller: "A", Amount: 2995},
			{ID: "c", Seller: "B", Amount: 14010},
		}}
	event := func(e postgres.Event) {
		t.Helper()
		applied, err := store.Apply(ctx, e)
		check(t, err)
		if !applied {
			t.Fatal("expected first delivery to be applied")
		}
	}
	balance := func(account string, want ledger.Cents) {
		t.Helper()
		got, err := store.Balance(ctx, account)
		check(t, err)
		if got != want {
			t.Fatalf("%s = %d, want %d", account, got, want)
		}
	}
	event(postgres.Event{Kind: "split", ID: "confirmed", Payment: &p})
	var payment, firstItem string
	check(t, db.QueryRowContext(ctx, `SELECT p.id,a.id FROM ledger.pagamento p
		JOIN ledger.alocacao a ON a.pagamento_id=p.id WHERE a.item_ref='a'`).
		Scan(&payment, &firstItem))
	delivered := time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC)
	check(t, store.RecordDelivery(ctx, firstItem, delivered))
	first := postgres.ItemRefund{ID: "refund-a", PaymentID: payment, Items: []string{"a"}, OccurredAt: delivered.Add(time.Hour)}
	for _, want := range []bool{true, false} {
		applied, err := store.RefundItems(ctx, first)
		check(t, err)
		if applied != want {
			t.Fatalf("applied=%t, want %t", applied, want)
		}
	}
	conflict := first
	conflict.IncludeFreight = true
	if _, err := store.RefundItems(ctx, conflict); !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("changed request with same refund ID: %v", err)
	}
	balance("RECEBIVEIS", 19352)
	balance("VENDEDOR:A:A_LIBERAR", 2636)
	balance("MARKETPLACE", 2040)
	balance("TRANSPORTADORA", 2347)

	cutoff := delivered.Add(7 * 24 * time.Hour)
	event(postgres.Event{Kind: "release", ID: p.ID, Delivered: delivered, Reconciled: cutoff, AsOf: cutoff})
	balance("RECEBIVEIS", 0)
	balance("BANCO", 19352)
	balance("VENDEDOR:A:DISPONIVEL", 2636)

	rest := postgres.ItemRefund{ID: "refund-rest", PaymentID: payment, IncludeFreight: true,
		Items: []string{"c", "b"}, OccurredAt: cutoff}
	late := rest
	late.OccurredAt = cutoff.Add(time.Microsecond)
	if _, err := store.RefundItems(ctx, late); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("refund after the seventh day: %v", err)
	}

	// The first refund after release is unable to debit the seller. All
	// balances and allocation states must roll back with its inbox entry.
	event(postgres.Event{Kind: "withdraw", ID: "held-funds", Seller: "A", Amount: 2500, Scenario: "failure"})
	if _, err := store.RefundItems(ctx, rest); !errors.Is(err, ledger.ErrInsufficient) {
		t.Fatalf("refund while funds are reserved: %v", err)
	}
	balance("BANCO", 19352)
	balance("MARKETPLACE", 2040)
	balance("TRANSPORTADORA", 2347)
	var pending int
	check(t, db.QueryRowContext(ctx, "SELECT count(*) FROM ledger.alocacao WHERE item_ref IN ('b','c') AND status='LIBERADA'").Scan(&pending))
	if pending != 2 {
		t.Fatalf("failed refund modified allocation states: %d", pending)
	}

	event(postgres.Event{Kind: "RECUSADO", ID: "held-funds"})
	applied, err := store.RefundItems(ctx, rest)
	check(t, err)
	if !applied {
		t.Fatal("eligible refund did not apply after funds returned")
	}
	rest.Items = []string{"b", "c"}
	applied, err = store.RefundItems(ctx, rest)
	check(t, err)
	if applied {
		t.Fatal("reordered replay posted another refund")
	}
	for _, account := range []string{"RECEBIVEIS", "BANCO", "MARKETPLACE", "TRANSPORTADORA",
		"VENDEDOR:A:DISPONIVEL", "VENDEDOR:B:DISPONIVEL", "VENDEDOR:A:RESERVADO_SAQUE"} {
		balance(account, 0)
	}
	var postings, linked, reversed int
	check(t, db.QueryRowContext(ctx, `SELECT count(l.id),count(a.id),count(DISTINCT a.id)
		FROM ledger.movimentacao m
		JOIN ledger.movimentacao original ON original.id=m.movimentacao_original_id
		  AND original.pagamento_id=m.pagamento_id AND original.tipo='SPLIT'
		JOIN ledger.lancamento l ON l.movimentacao_id=m.id
		LEFT JOIN ledger.alocacao a ON a.id=l.alocacao_id AND a.pagamento_id=m.pagamento_id
		WHERE m.tipo='ESTORNO' AND m.pagamento_id=$1 AND m.ocorrida_em IS NOT NULL`, payment).
		Scan(&postings, &linked, &reversed))
	if postings != 11 || linked != postings || reversed != 4 {
		t.Fatalf("refund postings=%d linked=%d reversed allocations=%d", postings, linked, reversed)
	}
}

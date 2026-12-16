//go:build integration

package component

import (
	"errors"
	"testing"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

func TestProviderPaymentIdentity(t *testing.T) {
	store, _, db := database(t)
	ctx := t.Context()
	p := ledger.Payment{
		ID: "ref", ProviderRef: "PSP-A", OrderRef: "order",
		Items: []ledger.Item{{ID: "x", Seller: "A", Amount: 300}, {ID: "y", Seller: "A", Amount: 600}},
		Total: 1000, Freight: 100,
	}
	reordered := p
	reordered.Items = []ledger.Item{p.Items[1], p.Items[0]}
	start := make(chan struct{})
	type result struct {
		applied bool
		err     error
	}
	results := make(chan result, 2)
	for i, input := range []ledger.Payment{p, reordered} {
		go func() {
			<-start
			applied, err := store.Apply(ctx, postgres.Event{Kind: "split", ID: []string{"event-1", "event-2"}[i], Payment: &input})
			results <- result{applied: applied, err: err}
		}()
	}
	close(start)
	first, second := <-results, <-results
	check(t, first.err)
	check(t, second.err)
	if first.applied == second.applied {
		t.Fatalf("exactly one financial split expected, got %t and %t", first.applied, second.applied)
	}

	conflict := p
	conflict.Items = []ledger.Item{{ID: "x", Seller: "B", Amount: 300}, p.Items[1]}
	_, err := store.Apply(ctx, postgres.Event{Kind: "split", ID: "new-event-conflict", Payment: &conflict})
	if !errors.Is(err, ledger.ErrConflict) {
		t.Fatalf("same provider payment with different data: %v", err)
	}

	other := p
	other.ProviderRef = "PSP-B"
	applied, err := store.Apply(ctx, postgres.Event{Kind: "split", ID: "event-3", Payment: &other})
	check(t, err)
	if !applied {
		t.Fatal("payment reference from a distinct provider must be independent")
	}

	var payments, movements, inbox, allocations int
	check(t, db.QueryRowContext(ctx, `SELECT
	  (SELECT count(*) FROM ledger.pagamento WHERE pagamento_ref='ref'),
	  (SELECT count(*) FROM ledger.movimentacao m JOIN ledger.pagamento p ON p.id=m.pagamento_id WHERE p.pagamento_ref='ref' AND m.tipo='SPLIT'),
	  (SELECT count(*) FROM public.inbox WHERE consumidor='contas' AND origem='split'),
	  (SELECT count(*) FROM ledger.alocacao a JOIN ledger.pagamento p ON p.id=a.pagamento_id
	     JOIN ledger.conta c ON c.id=a.conta_destino_id WHERE p.pagamento_ref='ref' AND c.codigo='VENDEDOR:A:A_LIBERAR')`).
		Scan(&payments, &movements, &inbox, &allocations))
	amount, err := store.Balance(ctx, "VENDEDOR:A:A_LIBERAR")
	check(t, err)
	if payments != 2 || movements != 2 || inbox != 3 || allocations != 4 || amount != 1584 {
		t.Fatalf("payments=%d movements=%d inbox=%d allocations=%d balance=%d", payments, movements, inbox, allocations, amount)
	}
}

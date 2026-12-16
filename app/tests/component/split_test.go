//go:build integration

package component

import (
	"testing"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

func TestTraceableSplit(t *testing.T) {
	store, _, db := database(t)
	ctx := t.Context()
	p := ledger.Payment{ID: "8812", ProviderRef: "psp", Freight: 2347, Total: 22347,
		Items: []ledger.Item{
			{ID: "b", Seller: "A", Amount: 2995},
			{ID: "a", Seller: "A", Amount: 2995},
			{ID: "c", Seller: "B", Amount: 14010},
		}}
	event := postgres.Event{Kind: "split", ID: "notification", Payment: &p}
	for _, want := range []bool{true, false} {
		applied, err := store.Apply(ctx, event)
		check(t, err)
		if applied != want {
			t.Fatalf("applied=%t, want %t", applied, want)
		}
	}
	var allocated, debits, credits ledger.Cents
	check(t, db.QueryRowContext(ctx, `SELECT
		(SELECT sum(a.valor_liquido) FROM ledger.alocacao a JOIN ledger.pagamento p ON p.id=a.pagamento_id
		  WHERE p.provedor_ref='psp' AND p.pagamento_ref='8812'),
		sum(l.valor) FILTER (WHERE l.natureza='DEBITO'),
		sum(l.valor) FILTER (WHERE l.natureza='CREDITO')
		FROM ledger.lancamento l JOIN ledger.movimentacao m ON m.id=l.movimentacao_id
		JOIN ledger.pagamento p ON p.id=m.pagamento_id
		WHERE p.provedor_ref='psp' AND p.pagamento_ref='8812' AND m.tipo='SPLIT'`).
		Scan(&allocated, &debits, &credits))
	if allocated != p.Total || debits != p.Total || credits != p.Total {
		t.Fatalf("allocated=%d debits=%d credits=%d, want %d", allocated, debits, credits, p.Total)
	}

	type credit struct {
		net, fee ledger.Cents
		version  int64
	}
	expected := map[string]credit{
		"a": {2635, 360, 1}, "b": {2636, 359, 2}, "c": {12329, 1681, 1},
		"MARKETPLACE": {2400, 0, 1}, "TRANSPORTADORA": {2347, 0, 1},
	}
	rows, err := db.QueryContext(ctx, `SELECT coalesce(a.item_ref,c.codigo),l.valor,a.valor_comissao,l.versao_conta
		FROM ledger.lancamento l JOIN ledger.movimentacao m ON m.id=l.movimentacao_id
		JOIN ledger.alocacao a ON a.id=l.alocacao_id AND a.pagamento_id=m.pagamento_id
		JOIN ledger.conta c ON c.id=a.conta_destino_id AND c.id=l.conta_id
		JOIN ledger.pagamento p ON p.id=m.pagamento_id
		WHERE p.provedor_ref='psp' AND p.pagamento_ref='8812' AND m.tipo='SPLIT'
		  AND l.natureza='CREDITO' AND l.valor=a.valor_liquido`)
	check(t, err)
	defer rows.Close()
	for rows.Next() {
		var key string
		var got credit
		check(t, rows.Scan(&key, &got.net, &got.fee, &got.version))
		if want, found := expected[key]; !found || got != want {
			t.Fatalf("%s credit %+v, expected %+v", key, got, want)
		}
		delete(expected, key)
	}
	check(t, rows.Err())
	if len(expected) != 0 {
		t.Fatalf("missing linked credits: %v", expected)
	}
}

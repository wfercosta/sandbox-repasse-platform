package postgres

import (
	"context"
	"database/sql"
	"sort"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
)

// allocateSplit records both the order items and the aggregate recipients.
// Only the order items need delivery and reconciliation to become available.
func allocateSplit(ctx context.Context, tx *sql.Tx, paymentID string, p *ledger.Payment, fees map[string]ledger.Cents,
	snapshots map[string][]byte) ([]posting, error) {
	items := append([]ledger.Item(nil), p.Items...)
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	accounts := make([]string, 0, len(items)+3)
	accounts = append(accounts, "RECEBIVEIS")
	var commission ledger.Cents
	for _, item := range items {
		commission += fees[item.ID]
		accounts = append(accounts, ledger.Account(item.Seller, "A_LIBERAR"))
	}
	if commission > 0 {
		accounts = append(accounts, "MARKETPLACE")
	}
	if p.Freight > 0 {
		accounts = append(accounts, "TRANSPORTADORA")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ledger.conta(codigo)
		SELECT DISTINCT codigo FROM unnest($1::text[]) AS c(codigo) ORDER BY codigo
		ON CONFLICT DO NOTHING`, accounts); err != nil {
		return nil, err
	}
	entries := make([]posting, 0, len(items)+3)
	entries = append(entries, posting{account: "RECEBIVEIS", delta: p.Total})
	for _, item := range items {
		account := ledger.Account(item.Seller, "A_LIBERAR")
		fee := fees[item.ID]
		var id string
		err := tx.QueryRowContext(ctx, `INSERT INTO ledger.alocacao
			(pagamento_id,item_ref,vendedor,valor_bruto,valor_comissao,conta_destino_id,status,parametros_aplicados)
			VALUES ($1,$2,$3,$4,$5,(SELECT id FROM ledger.conta WHERE codigo=$6),'A_LIBERAR',$7)
			RETURNING id`, paymentID, item.ID, item.Seller, item.Amount, fee, account, snapshots[item.Seller]).Scan(&id)
		if err != nil {
			return nil, err
		}
		entries = append(entries, posting{account, item.Amount - fee, id})
	}
	for _, aggregate := range []posting{
		{account: "MARKETPLACE", delta: commission},
		{account: "TRANSPORTADORA", delta: p.Freight},
	} {
		if aggregate.delta == 0 {
			continue
		}
		err := tx.QueryRowContext(ctx, `INSERT INTO ledger.alocacao
			(pagamento_id,conta_destino_id,valor_bruto,valor_comissao)
			VALUES ($1,(SELECT id FROM ledger.conta WHERE codigo=$2),$3,0) RETURNING id`,
			paymentID, aggregate.account, aggregate.delta).Scan(&aggregate.allocation)
		if err != nil {
			return nil, err
		}
		entries = append(entries, aggregate)
	}
	return entries, nil
}

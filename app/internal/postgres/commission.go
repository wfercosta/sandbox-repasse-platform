package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
)

type commissionSelection struct {
	rates    map[string]ledger.CommissionRate
	snapshot map[string][]byte
}

// loadCommissions selects the applicable rule for all sellers in a single
// database snapshot. The existing fixture without a confirmation instant uses
// the original global definition to keep its recorded assumptions replayable.
func loadCommissions(ctx context.Context, tx *sql.Tx, p *ledger.Payment) (commissionSelection, error) {
	sellerSet := make(map[string]struct{}, len(p.Items))
	for _, item := range p.Items {
		sellerSet[item.Seller] = struct{}{}
	}
	sellers := make([]string, 0, len(sellerSet))
	for seller := range sellerSet {
		sellers = append(sellers, seller)
	}
	result := commissionSelection{
		rates:    make(map[string]ledger.CommissionRate, len(sellers)),
		snapshot: make(map[string][]byte, len(sellers)),
	}
	rows, err := tx.QueryContext(ctx, `SELECT vendedores.seller,parametro.valor::text,
		jsonb_build_object('codigo',parametro.codigo,'versao_definicao',definicao.versao,
			'versao_valor',parametro.versao,'escopo',parametro.escopo,'valor',parametro.valor)
		FROM unnest($1::text[]) AS vendedores(seller)
		CROSS JOIN LATERAL (
			SELECT * FROM ledger.parametro r WHERE r.codigo='COMISSAO_TRAMO' AND r.status='PUBLICADO'
			AND (r.escopo='GLOBAL' OR r.seller_ref=vendedores.seller)
			AND CASE WHEN $2::timestamptz IS NULL
				THEN r.escopo='GLOBAL' AND r.vigente_de='-infinity'::timestamptz
				ELSE r.vigente_de <= $2 AND (r.vigente_ate IS NULL OR $2 < r.vigente_ate)
			END
			ORDER BY (r.escopo='SELLER') DESC LIMIT 1
		) AS parametro
		JOIN ledger.definicao_parametro definicao ON definicao.id=parametro.definicao_id`, sellers, p.ConfirmedAt)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var seller, raw string
		var applied []byte
		if err := rows.Scan(&seller, &raw, &applied); err != nil {
			return result, err
		}
		rate, err := ledger.ParseCommissionPercent(raw)
		if err != nil {
			return result, err
		}
		result.rates[seller] = rate
		result.snapshot[seller] = applied
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if len(result.rates) != len(sellers) {
		return result, fmt.Errorf("commission has no applicable parameter")
	}
	return result, nil
}

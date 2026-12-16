package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
)

// ItemRefund is an internal request for one or more complete order items.
// The order may be partially refunded by selecting a subset of its items.
type ItemRefund struct {
	ID             string
	PaymentID      string
	Items          []string
	IncludeFreight bool
	OccurredAt     time.Time
}

func (s Store) RefundItems(ctx context.Context, request ItemRefund) (bool, error) {
	if request.ID == "" || request.PaymentID == "" || len(request.Items) == 0 || request.OccurredAt.IsZero() {
		return false, ledger.ErrInvalid
	}
	request.Items = slices.Clone(request.Items)
	slices.Sort(request.Items)
	for i, item := range request.Items {
		if item == "" || i > 0 && request.Items[i-1] == item {
			return false, ledger.ErrInvalid
		}
	}
	request.OccurredAt = request.OccurredAt.UTC().Truncate(time.Microsecond)
	data, err := json.Marshal(request)
	if err != nil {
		return false, err
	}
	return retryAccountVersion(ctx, func() (bool, error) { return s.refundItems(ctx, request, data) })
}

func (s Store) refundItems(ctx context.Context, request ItemRefund, data []byte) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	if claimed, err := claimInbox(ctx, tx, "estorno-item", request.ID, data); err != nil || !claimed {
		return false, err
	}
	// Serialize with settlement while permitting foreign keys from posting
	// transactions that already locked an allocation.
	var payment string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM ledger.pagamento WHERE id=$1 FOR NO KEY UPDATE`,
		request.PaymentID).Scan(&payment); err != nil {
		return false, err
	}
	var originalKey string
	var settled bool
	if err := tx.QueryRowContext(ctx, `SELECT m.chave_idempotencia, EXISTS (
		SELECT 1 FROM ledger.movimentacao s WHERE s.pagamento_id=m.pagamento_id AND s.tipo='LIQUIDACAO_PSP')
		FROM ledger.movimentacao m WHERE m.pagamento_id=$1 AND m.tipo='SPLIT'`, payment).
		Scan(&originalKey, &settled); err != nil {
		return false, err
	}
	settlementAccount := "RECEBIVEIS"
	if settled {
		settlementAccount = "BANCO"
	}

	entries := make([]posting, 0, len(request.Items)*3+2)
	for _, item := range request.Items {
		entry, err := refundItem(ctx, tx, payment, item, settlementAccount, request.OccurredAt)
		if err != nil {
			return false, err
		}
		entries = append(entries, entry...)
	}
	if request.IncludeFreight {
		freight, err := refundFreight(ctx, tx, payment, settlementAccount)
		if err != nil {
			return false, err
		}
		entries = append(entries, freight...)
	}
	op := movement{
		key: "refund:" + request.ID, kind: "ESTORNO", correlation: request.ID,
		originalKey: originalKey, payment: payment, occurredAt: &request.OccurredAt,
	}
	if err := postEntries(ctx, tx, op, entries); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func refundItem(ctx context.Context, tx *sql.Tx, payment, item, settlementAccount string, at time.Time) ([]posting, error) {
	var id, seller, account, status string
	var delivered sql.NullTime
	var gross, fee ledger.Cents
	err := tx.QueryRowContext(ctx, `SELECT a.id,a.vendedor,c.codigo,a.status,
		a.entrega_confirmada_em,a.valor_bruto,a.valor_comissao
		FROM ledger.alocacao a JOIN ledger.conta c ON c.id=a.conta_destino_id
		WHERE a.pagamento_id=$1 AND a.item_ref=$2 FOR UPDATE OF a`, payment, item).
		Scan(&id, &seller, &account, &status, &delivered, &gross, &fee)
	if err != nil {
		return nil, err
	}
	if status != "A_LIBERAR" && status != "LIBERADA" {
		return nil, ledger.ErrConflict
	}
	if !ledger.InRefundWindow(delivered.Time, at) {
		return nil, ledger.ErrInvalid
	}
	if status == "LIBERADA" {
		account = ledger.Account(seller, "DISPONIVEL")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ledger.alocacao SET status='ESTORNADA' WHERE id=$1`, id); err != nil {
		return nil, err
	}
	return []posting{
		{account: account, delta: -(gross - fee), allocation: id},
		{account: "MARKETPLACE", delta: -fee, allocation: id},
		{account: settlementAccount, delta: -gross, allocation: id},
	}, nil
}

func refundFreight(ctx context.Context, tx *sql.Tx, payment, settlementAccount string) ([]posting, error) {
	var id string
	var amount ledger.Cents
	var refunded bool
	err := tx.QueryRowContext(ctx, `SELECT a.id,a.valor_liquido, EXISTS (
		SELECT 1 FROM ledger.lancamento l JOIN ledger.movimentacao m ON m.id=l.movimentacao_id
		WHERE l.alocacao_id=a.id AND l.conta_id=a.conta_destino_id AND m.tipo='ESTORNO')
		FROM ledger.alocacao a JOIN ledger.conta c ON c.id=a.conta_destino_id
		WHERE a.pagamento_id=$1 AND a.item_ref IS NULL AND c.codigo='TRANSPORTADORA'
		FOR UPDATE OF a`, payment).Scan(&id, &amount, &refunded)
	if err != nil {
		return nil, err
	}
	if refunded {
		return nil, ledger.ErrConflict
	}
	return []posting{
		{account: "TRANSPORTADORA", delta: -amount, allocation: id},
		{account: settlementAccount, delta: -amount, allocation: id},
	}, nil
}

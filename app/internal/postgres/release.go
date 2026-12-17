package postgres

import (
	"context"
	"database/sql"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
)

// RecordDelivery records an internal allocation's delivery date. Mapping an
// external event to an allocation belongs to the integration adapter.
func (s Store) RecordDelivery(ctx context.Context, allocationID string, at time.Time) error {
	if at.IsZero() {
		return ledger.ErrInvalid
	}
	return s.recordMilestones(ctx, allocationID, at, time.Time{})
}

func (s Store) RecordReconciliation(ctx context.Context, allocationID string, at time.Time) error {
	if at.IsZero() {
		return ledger.ErrInvalid
	}
	return s.recordMilestones(ctx, allocationID, time.Time{}, at)
}

func (s Store) recordMilestones(ctx context.Context, allocationID string, delivered, reconciled time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := recordMilestones(ctx, tx, allocationID, delivered, reconciled); err != nil {
		return err
	}
	return tx.Commit()
}

func recordMilestones(ctx context.Context, tx *sql.Tx, allocationID string, delivered, reconciled time.Time) error {
	var delivery, reconciliation sql.NullTime
	err := tx.QueryRowContext(ctx, `SELECT entrega_confirmada_em,conciliada_em
		FROM ledger.alocacao WHERE id=$1 AND item_ref IS NOT NULL FOR UPDATE`, allocationID).Scan(&delivery, &reconciliation)
	if err != nil {
		return err
	}
	if err := setMilestone(&delivery, delivered); err != nil {
		return err
	}
	if err := setMilestone(&reconciliation, reconciled); err != nil {
		return err
	}
	var eligible sql.NullTime
	if delivery.Valid && reconciliation.Valid {
		eligible = sql.NullTime{Time: ledger.EligibilityDate(delivery.Time, reconciliation.Time), Valid: true}
	}
	_, err = tx.ExecContext(ctx, `UPDATE ledger.alocacao
		SET entrega_confirmada_em=$2,conciliada_em=$3,elegivel_liberacao_em=$4 WHERE id=$1`,
		allocationID, delivery, reconciliation, eligible)
	return err
}

func setMilestone(current *sql.NullTime, at time.Time) error {
	if at.IsZero() {
		return nil
	}
	at = at.Truncate(time.Microsecond)
	if current.Valid && !current.Time.Equal(at) {
		return ledger.ErrConflict
	}
	*current = sql.NullTime{Time: at, Valid: true}
	return nil
}

// ReleaseAllocation evaluates one allocation at the supplied financial instant.
// A replay returns false. The allocation lock separates it from competing
// release attempts before any account balance changes.
func (s Store) ReleaseAllocation(ctx context.Context, allocationID string, asOf time.Time) (bool, error) {
	if asOf.IsZero() {
		return false, ledger.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	applied, err := releaseAllocation(ctx, tx, allocationID, asOf)
	if err != nil || !applied {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func releaseAllocation(ctx context.Context, tx *sql.Tx, allocationID string, asOf time.Time) (bool, error) {
	var status, seller, paymentID, ref, account string
	var eligible sql.NullTime
	var net ledger.Cents
	err := tx.QueryRowContext(ctx, `SELECT a.status,a.vendedor,p.id,p.pagamento_ref,c.codigo,
		a.elegivel_liberacao_em,a.valor_liquido
		FROM ledger.alocacao a JOIN ledger.pagamento p ON p.id=a.pagamento_id
		JOIN ledger.conta c ON c.id=a.conta_destino_id
		WHERE a.id=$1 AND a.item_ref IS NOT NULL FOR UPDATE OF a`, allocationID).
		Scan(&status, &seller, &paymentID, &ref, &account, &eligible, &net)
	if err != nil {
		return false, err
	}
	if status != "A_LIBERAR" || !eligible.Valid || asOf.Before(eligible.Time) {
		return false, nil
	}
	if net > 0 {
		op := movement{key: "release-item:" + allocationID, kind: "LIBERACAO_SALDO",
			correlation: ref, payment: paymentID, allocation: allocationID, occurredAt: &asOf}
		if err := post(ctx, tx, op, map[string]ledger.Cents{
			account:                              -net,
			ledger.Account(seller, "DISPONIVEL"): net,
		}); err != nil {
			return false, err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE ledger.alocacao SET status='LIBERADA',liberada_em=$2 WHERE id=$1`, allocationID, asOf)
	return err == nil, err
}

// release handles the existing fixture message. It records both local
// milestones and books the simulated bank settlement before releasing items.
func release(ctx context.Context, tx *sql.Tx, e Event) error {
	if !ledger.Eligible(e.Delivered, e.Reconciled, e.AsOf) {
		return ledger.ErrInvalid
	}
	var paymentID string
	err := tx.QueryRowContext(ctx, `UPDATE ledger.pagamento SET liberado=true
		WHERE provedor_ref=$1 AND pagamento_ref=$2 AND NOT liberado RETURNING id`,
		fixtureProvider, e.ID).Scan(&paymentID)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM ledger.alocacao
		WHERE pagamento_id=$1 AND item_ref IS NOT NULL ORDER BY vendedor, item_ref FOR UPDATE`, paymentID)
	if err != nil {
		return err
	}
	var allocations []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		allocations = append(allocations, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var receivable ledger.Cents
	err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(CASE l.natureza WHEN 'DEBITO' THEN l.valor ELSE -l.valor END),0)
		FROM ledger.lancamento l JOIN ledger.movimentacao m ON m.id=l.movimentacao_id
		JOIN ledger.conta c ON c.id=l.conta_id
		WHERE m.pagamento_id=$1 AND c.codigo='RECEBIVEIS'`, paymentID).Scan(&receivable)
	if err != nil {
		return err
	}
	if receivable < 0 {
		return ledger.ErrInvalid
	}
	if receivable > 0 {
		op := movement{key: "settlement:" + e.ID, kind: "LIQUIDACAO_PSP",
			correlation: e.ID, payment: paymentID, occurredAt: &e.Reconciled}
		if err := post(ctx, tx, op, map[string]ledger.Cents{"RECEBIVEIS": -receivable, "BANCO": receivable}); err != nil {
			return err
		}
	}
	for _, id := range allocations {
		if err := recordMilestones(ctx, tx, id, e.Delivered, e.Reconciled); err != nil {
			return err
		}
		if _, err := releaseAllocation(ctx, tx, id, e.AsOf); err != nil {
			return err
		}
	}
	return nil
}

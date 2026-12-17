package postgres

import (
	"context"
	"database/sql"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
)

type SellerPosition struct {
	ToRelease ledger.Cents
	Available ledger.Cents
	Blocked   ledger.Cents
	Reserved  ledger.Cents
}

// Position reads all four buckets from one database snapshot. Authorization
// and external response formatting belong at the integration boundary.
func (s Store) Position(ctx context.Context, seller string) (SellerPosition, error) {
	var position SellerPosition
	if seller == "" {
		return position, ledger.ErrInvalid
	}
	err := s.DB.QueryRowContext(ctx, `SELECT
		coalesce(max(saldo) FILTER (WHERE codigo=$1),0),
		coalesce(max(saldo) FILTER (WHERE codigo=$2),0),
		coalesce(max(saldo) FILTER (WHERE codigo=$3),0),
		coalesce(max(saldo) FILTER (WHERE codigo=$4),0)
		FROM ledger.conta WHERE codigo IN ($1,$2,$3,$4)`,
		ledger.Account(seller, "A_LIBERAR"), ledger.Account(seller, "DISPONIVEL"),
		ledger.Account(seller, "BLOQUEADO"), ledger.Account(seller, "RESERVADO_SAQUE")).
		Scan(&position.ToRelease, &position.Available, &position.Blocked, &position.Reserved)
	return position, err
}

type StatementEntry struct {
	ID            string
	Version       int64
	Direction     string
	Amount        ledger.Cents
	MovementID    string
	Operation     string
	OccurredAt    *time.Time
	RecordedAt    time.Time
	ProviderRef   string
	PaymentRef    string
	OrderRef      string
	ItemRef       string
	WithdrawalRef string
}

// Statement reads immutable entries after a version for one account. The
// caller can pass the last returned version to continue without overlap.
func (s Store) Statement(ctx context.Context, account string, after int64, limit int) ([]StatementEntry, error) {
	if account == "" || after < 0 || limit <= 0 {
		return nil, ledger.ErrInvalid
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT l.id,l.versao_conta,l.natureza,l.valor,
		m.id,m.tipo,m.ocorrida_em,m.registrada_em,coalesce(p.provedor_ref,''),
		coalesce(p.pagamento_ref,''),coalesce(p.pedido_ref,''),coalesce(a.item_ref,''),
		coalesce(m.saque_ref::text,'')
		FROM ledger.lancamento l JOIN ledger.conta c ON c.id=l.conta_id
		JOIN ledger.movimentacao m ON m.id=l.movimentacao_id
		LEFT JOIN ledger.pagamento p ON p.id=m.pagamento_id
		LEFT JOIN ledger.alocacao a ON a.id=l.alocacao_id
		WHERE c.codigo=$1 AND l.versao_conta>$2
		ORDER BY l.versao_conta LIMIT $3`, account, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []StatementEntry
	for rows.Next() {
		var entry StatementEntry
		var occurred sql.NullTime
		if err := rows.Scan(&entry.ID, &entry.Version, &entry.Direction, &entry.Amount,
			&entry.MovementID, &entry.Operation, &occurred, &entry.RecordedAt,
			&entry.ProviderRef, &entry.PaymentRef, &entry.OrderRef, &entry.ItemRef,
			&entry.WithdrawalRef); err != nil {
			return nil, err
		}
		if occurred.Valid {
			entry.OccurredAt = &occurred.Time
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

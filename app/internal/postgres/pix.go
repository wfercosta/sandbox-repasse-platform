package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
)

type PixNoticeKind string

const FixturePixScheduleConfirmed = "fixture-schedule-confirmed"

const (
	PixScheduleConfirmed PixNoticeKind = "AGENDAMENTO_CONFIRMADO"
	PixScheduleRejected  PixNoticeKind = "AGENDAMENTO_RECUSADO"
	PixScheduleUnknown   PixNoticeKind = "AGENDAMENTO_DESCONHECIDO"
	PixTransferConfirmed PixNoticeKind = "TRANSFERENCIA_CONFIRMADA"
	PixTransferRejected  PixNoticeKind = "TRANSFERENCIA_REJEITADA"
	PixTransferUnknown   PixNoticeKind = "TRANSFERENCIA_DESCONHECIDA"
)

// PixNotice is normalized inside the service, independently of topic names and
// message envelopes used by the financial gateway.
type PixNotice struct {
	EventRef     string
	WithdrawalID string
	Kind         PixNoticeKind
	Reference    string
	ReturnCode   string
	OccurredAt   time.Time
}

func (s Store) RecordPixNotice(ctx context.Context, notice PixNotice) (bool, error) {
	if notice.EventRef == "" || notice.WithdrawalID == "" || notice.OccurredAt.IsZero() {
		return false, ledger.ErrInvalid
	}
	switch notice.Kind {
	case PixScheduleConfirmed, PixScheduleRejected, PixScheduleUnknown,
		PixTransferConfirmed, PixTransferRejected, PixTransferUnknown:
	default:
		return false, ledger.ErrInvalid
	}
	notice.OccurredAt = notice.OccurredAt.UTC().Truncate(time.Microsecond)
	data, err := json.Marshal(notice)
	if err != nil {
		return false, err
	}
	return retryAccountVersion(ctx, func() (bool, error) {
		return s.recordPixNotice(ctx, notice, data)
	})
}

func (s Store) recordPixNotice(ctx context.Context, notice PixNotice, data []byte) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if claimed, err := claimInbox(ctx, tx, "retorno-pix", notice.EventRef, data); err != nil || !claimed {
		return false, err
	}
	withdrawal, err := lockWithdrawal(ctx, tx, notice.WithdrawalID, "")
	if err != nil {
		return false, err
	}
	if err := applyPixNotice(ctx, tx, withdrawal, notice, &notice.OccurredAt); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

type withdrawalState struct {
	id, key, seller, reserveKey string
	schedule, transfer          string
	amount                      ledger.Cents
}

func (w withdrawalState) terminal() bool {
	return w.schedule == "RECUSADO" || w.transfer == "CONFIRMADA" || w.transfer == "REJEITADA"
}

func lockWithdrawal(ctx context.Context, tx *sql.Tx, id, key string) (withdrawalState, error) {
	var w withdrawalState
	err := tx.QueryRowContext(ctx, `SELECT s.id,s.chave_idempotencia,s.vendedor,s.valor,
		s.status_agendamento,s.status_transferencia,m.chave_idempotencia
		FROM payout.saque s JOIN ledger.movimentacao m ON m.id=s.movimentacao_reserva_ref
		WHERE s.id=NULLIF($1,'')::uuid OR s.chave_idempotencia=NULLIF($2,'')
		FOR UPDATE OF s`, id, key).
		Scan(&w.id, &w.key, &w.seller, &w.amount, &w.schedule, &w.transfer, &w.reserveKey)
	return w, err
}

func applyPixNotice(ctx context.Context, tx *sql.Tx, w withdrawalState, notice PixNotice, at *time.Time) error {
	// A new notice is part of the immutable history even when the financial
	// effect has already closed. Only the first definitive outcome posts.
	if _, err := tx.ExecContext(ctx, `INSERT INTO payout.evento_saque(saque_id,evento_ref,tipo,codigo_retorno,ocorrido_em)
		VALUES ($1,$2,$3,NULLIF($4,''),$5)`, w.id, notice.EventRef, notice.Kind, notice.ReturnCode, at); err != nil {
		return err
	}
	switch notice.Kind {
	case PixScheduleUnknown:
		if !w.terminal() && w.schedule == "PENDENTE" {
			_, err := tx.ExecContext(ctx, "UPDATE payout.saque SET status_agendamento='DESCONHECIDO' WHERE id=$1", w.id)
			return err
		}
	case PixScheduleConfirmed:
		if w.schedule == "PENDENTE" || w.schedule == "DESCONHECIDO" {
			_, err := tx.ExecContext(ctx, `UPDATE payout.saque
				SET status_agendamento='CONFIRMADO',agendamento_ref=NULLIF($2,'') WHERE id=$1`, w.id, notice.Reference)
			return err
		}
	case PixScheduleRejected:
		if !w.terminal() && w.schedule != "CONFIRMADO" {
			if _, err := tx.ExecContext(ctx, `UPDATE payout.saque SET status_agendamento='RECUSADO',
				codigo_falha_agendamento=NULLIF($2,'') WHERE id=$1`, w.id, notice.ReturnCode); err != nil {
				return err
			}
			return postPixOutcome(ctx, tx, w, false, at)
		}
	case PixTransferUnknown:
		if !w.terminal() && w.transfer == "PENDENTE" {
			_, err := tx.ExecContext(ctx, "UPDATE payout.saque SET status_transferencia='DESCONHECIDA' WHERE id=$1", w.id)
			return err
		}
	case PixTransferConfirmed, PixTransferRejected:
		if !w.terminal() {
			confirmed := notice.Kind == PixTransferConfirmed
			status := "REJEITADA"
			if confirmed {
				status = "CONFIRMADA"
			}
			if _, err := tx.ExecContext(ctx, `UPDATE payout.saque SET status_transferencia=$2,
				transferencia_ref=NULLIF($3,'') WHERE id=$1`, w.id, status, notice.Reference); err != nil {
				return err
			}
			return postPixOutcome(ctx, tx, w, confirmed, at)
		}
	}
	return nil
}

func postPixOutcome(ctx context.Context, tx *sql.Tx, w withdrawalState, confirmed bool, at *time.Time) error {
	amounts := map[string]ledger.Cents{ledger.Account(w.seller, "RESERVADO_SAQUE"): -w.amount}
	op := movement{
		key: "outcome:" + w.key, kind: "DEVOLUCAO_RESERVA", correlation: w.key,
		originalKey: w.reserveKey, withdrawal: w.id, occurredAt: at,
	}
	if confirmed {
		amounts["BANCO"] = -w.amount
		op.kind = "LIQUIDACAO_SAQUE"
	} else {
		amounts[ledger.Account(w.seller, "DISPONIVEL")] = w.amount
	}
	return post(ctx, tx, op, amounts)
}

// settle adapts only the local fixture response envelopes.
func settle(ctx context.Context, tx *sql.Tx, e Event) error {
	w, err := lockWithdrawal(ctx, tx, "", e.ID)
	if err != nil {
		return err
	}
	if w.terminal() && e.Kind != FixturePixScheduleConfirmed {
		return ledger.ErrConflict
	}
	kind := PixTransferUnknown
	namespace := "fixture-transfer:"
	switch e.Kind {
	case FixturePixScheduleConfirmed:
		kind = PixScheduleConfirmed
		namespace = "fixture-schedule:"
	case "CONFIRMADO":
		kind = PixTransferConfirmed
	case "RECUSADO":
		kind = PixTransferRejected
	}
	notice := PixNotice{
		EventRef:     namespace + w.id + ":" + e.Kind,
		WithdrawalID: w.id, Kind: kind,
	}
	return applyPixNotice(ctx, tx, w, notice, nil)
}

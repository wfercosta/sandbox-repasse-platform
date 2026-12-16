package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"go.opentelemetry.io/otel"
)

type Event struct {
	Kind                        string
	ID                          string
	Payment                     *ledger.Payment `json:",omitempty"`
	Seller                      string          `json:",omitempty"`
	Amount                      ledger.Cents    `json:",omitempty"`
	Scenario                    string          `json:",omitempty"`
	PixConfigurationID          string          `json:",omitempty"`
	Delivered, Reconciled, AsOf time.Time
	Traceparent                 string `json:",omitempty"`
}

type Store struct{ DB *sql.DB }

var ErrAccountVersion = errors.New("account version changed")

const PixScheduleCommand = "gateway-financeiro-cmd-agendar-transferencia-pix"

// Only the local fixture omits the provider in its existing messages.
const fixtureProvider = "fixture"

func (s Store) Balance(ctx context.Context, account string) (ledger.Cents, error) {
	var amount ledger.Cents
	err := s.DB.QueryRowContext(ctx, "SELECT saldo FROM ledger.conta WHERE codigo=$1", account).Scan(&amount)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return amount, err
}

// Apply commits the inbox entry and the complete business effect together.
func (s Store) Apply(ctx context.Context, e Event) (bool, error) {
	return retryAccountVersion(ctx, func() (bool, error) { return s.apply(ctx, e) })
}

func retryAccountVersion(ctx context.Context, operation func() (bool, error)) (bool, error) {
	conflicts, _ := otel.Meter("repasse").Int64Counter("repasse_account_version_conflicts")
	for attempt := 0; attempt < 3; attempt++ {
		applied, err := operation()
		if !errors.Is(err, ErrAccountVersion) {
			return applied, err
		}
		conflicts.Add(ctx, 1)
		if err := ctx.Err(); err != nil {
			return false, err
		}
	}
	return false, ErrAccountVersion
}

func (s Store) apply(ctx context.Context, e Event) (bool, error) {
	if e.ID == "" {
		return false, ledger.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	canonical := e
	canonical.Traceparent = ""
	data, err := json.Marshal(canonical)
	if err != nil {
		return false, err
	}
	if claimed, err := claimInbox(ctx, tx, e.Kind, e.ID, data); err != nil || !claimed {
		return false, err
	}
	applied := true
	switch e.Kind {
	case "split":
		applied, err = split(ctx, tx, e)
	case "release":
		err = release(ctx, tx, e)
	case "withdraw":
		err = reserve(ctx, tx, e)
	case "CONFIRMADO", "RECUSADO", "DESCONHECIDO", FixturePixScheduleConfirmed:
		err = settle(ctx, tx, e)
	default:
		return false, ledger.ErrInvalid
	}
	if err != nil {
		return false, fmt.Errorf("%s: %w", e.Kind, err)
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return applied, nil
}

func claimInbox(ctx context.Context, tx *sql.Tx, origin, ref string, data []byte) (bool, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO public.inbox(consumidor,origem,mensagem_ref,conteudo)
 VALUES ('contas',$1,$2,$3) ON CONFLICT DO NOTHING`, origin, ref, data)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n > 0 {
		return n > 0, err
	}
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT conteudo=$3::jsonb FROM public.inbox
  WHERE consumidor='contas' AND origem=$1 AND mensagem_ref=$2`, origin, ref, data).Scan(&same)
	if err != nil {
		return false, err
	}
	if !same {
		return false, ledger.ErrConflict
	}
	return false, nil
}

type movement struct {
	key         string
	kind        string
	correlation string
	originalKey string
	withdrawal  string
	payment     string
	allocation  string
	occurredAt  *time.Time
}

type posting struct {
	account    string
	delta      ledger.Cents
	allocation string
}

// Amounts are signed account deltas. Assets increase with debits.
func post(ctx context.Context, tx *sql.Tx, operation movement, deltas map[string]ledger.Cents) error {
	entries := make([]posting, 0, len(deltas))
	for account, delta := range deltas {
		entries = append(entries, posting{account, delta, operation.allocation})
	}
	return postEntries(ctx, tx, operation, entries)
}

func postEntries(ctx context.Context, tx *sql.Tx, operation movement, entries []posting) error {
	var movementID string
	err := tx.QueryRowContext(ctx, `INSERT INTO ledger.movimentacao
	(chave_idempotencia, tipo, correlacao_id, movimentacao_original_id, saque_ref, pagamento_id, ocorrida_em)
	SELECT $1,$2,$3,original.id,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,$7
	FROM (VALUES (1)) AS input(n)
	LEFT JOIN ledger.movimentacao original ON original.chave_idempotencia=$4
	WHERE $4='' OR original.id IS NOT NULL
	RETURNING id`, operation.key, operation.kind, operation.correlation, operation.originalKey, operation.withdrawal,
		operation.payment, operation.occurredAt).Scan(&movementID)
	if err != nil {
		return err
	}
	// Each credit has its own account version, including multiple items for
	// the same seller. Keep the order stable within an account.
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].account < entries[j].account })
	for _, entry := range entries {
		name, amount := entry.account, entry.delta
		if amount == 0 {
			continue
		}
		if amount == math.MinInt64 {
			return ledger.ErrInvalid
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO ledger.conta(codigo) VALUES ($1) ON CONFLICT DO NOTHING", name); err != nil {
			return err
		}
		var accountID string
		var version, balance int64
		if err := tx.QueryRowContext(ctx, "SELECT id,saldo,versao FROM ledger.conta WHERE codigo=$1", name).Scan(&accountID, &balance, &version); err != nil {
			return err
		}
		delta := int64(amount)
		if delta > 0 && balance > math.MaxInt64-delta || delta < 0 && balance < math.MinInt64-delta || version == math.MaxInt64 {
			return ledger.ErrInvalid
		}
		next := balance + delta
		if next < 0 && name != "BANCO" {
			return ledger.ErrInsufficient
		}
		err := tx.QueryRowContext(ctx, `UPDATE ledger.conta SET saldo=$2,versao=versao+1
   WHERE id=$1 AND versao=$3 RETURNING versao`, accountID, next, version).Scan(&version)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAccountVersion
		}
		if err != nil {
			return err
		}
		nature := "CREDITO"
		asset := name == "RECEBIVEIS" || name == "BANCO"
		if (amount > 0) == asset {
			nature = "DEBITO"
		}
		if amount < 0 {
			amount = -amount
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO ledger.lancamento(movimentacao_id,conta_id,valor,natureza,versao_conta,alocacao_id)
   VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid)`, movementID, accountID, amount, nature, version, entry.allocation); err != nil {
			return err
		}
	}
	var balanced bool
	err = tx.QueryRowContext(ctx, `SELECT count(*)>=2 AND sum(CASE natureza WHEN 'DEBITO' THEN valor ELSE -valor END)=0
 FROM ledger.lancamento WHERE movimentacao_id=$1`, movementID).Scan(&balanced)
	if err != nil {
		return err
	}
	if !balanced {
		return errors.New("unbalanced entries")
	}
	return nil
}

func split(ctx context.Context, tx *sql.Tx, e Event) (bool, error) {
	p := e.Payment
	if p == nil {
		return false, ledger.ErrInvalid
	}
	if err := p.Validate(); err != nil {
		return false, err
	}
	provider := p.ProviderRef
	if provider == "" {
		provider = fixtureProvider
	}
	var paymentID string
	err := tx.QueryRowContext(ctx, `INSERT INTO ledger.pagamento(provedor_ref,pagamento_ref,pedido_ref,valor,confirmado_em)
 VALUES ($1,$2,NULLIF($3,''),$4,$5) ON CONFLICT (provedor_ref,pagamento_ref) DO NOTHING RETURNING id`,
		provider, p.ID, p.OrderRef, p.Total, p.ConfirmedAt).Scan(&paymentID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, compareConfirmedPayment(ctx, tx, provider, p)
	}
	if err != nil {
		return false, err
	}

	commission, err := loadCommissions(ctx, tx, p)
	if err != nil {
		return false, err
	}
	fees, err := p.FeesWithRates(commission.rates)
	if err != nil {
		return false, err
	}
	entries, err := allocateSplit(ctx, tx, paymentID, p, fees, commission.snapshot)
	if err != nil {
		return false, err
	}
	op := movement{key: "split:" + paymentID, kind: "SPLIT", correlation: e.ID, payment: paymentID}
	err = postEntries(ctx, tx, op, entries)
	return err == nil, err
}

// A distinct message can report the same payment. The financial split is
// written once and comparison ignores the order in which items were received.
func compareConfirmedPayment(ctx context.Context, tx *sql.Tx, provider string, p *ledger.Payment) error {
	items := make(map[string][]any, len(p.Items))
	for _, item := range p.Items {
		items[item.ID] = []any{item.Seller, item.Amount}
	}
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT p.valor=$3 AND p.pedido_ref IS NOT DISTINCT FROM NULLIF($4,'')
  AND p.confirmado_em IS NOT DISTINCT FROM $6::timestamptz
  AND (SELECT jsonb_object_agg(item_ref,jsonb_build_array(vendedor,valor_bruto))
    FROM ledger.alocacao WHERE pagamento_id=p.id AND item_ref IS NOT NULL)=$5::jsonb
 FROM ledger.pagamento p WHERE p.provedor_ref=$1 AND p.pagamento_ref=$2`,
		provider, p.ID, p.Total, p.OrderRef, data, p.ConfirmedAt).Scan(&same)
	if err != nil {
		return err
	}
	if !same {
		return ledger.ErrConflict
	}
	return nil
}

func reserve(ctx context.Context, tx *sql.Tx, e Event) error {
	if e.Amount <= 0 || e.Seller == "" || (e.Scenario != "success" && e.Scenario != "failure" && e.Scenario != "timeout") {
		return ledger.ErrInvalid
	}
	// The previous demo envelopes lack a configuration ID. For a request
	// carrying one, validate seller and validity before any financial effect.
	var configID sql.NullString
	if e.PixConfigurationID != "" {
		err := tx.QueryRowContext(ctx, `SELECT id FROM payout.configuracao_pix
			WHERE id=$1 AND seller_ref=$2 AND ativa_desde<=now()
			  AND (inativa_desde IS NULL OR now()<inativa_desde)`, e.PixConfigurationID, e.Seller).Scan(&configID)
		if errors.Is(err, sql.ErrNoRows) {
			return ledger.ErrInvalid
		}
		if err != nil {
			return err
		}
	}
	var withdrawalID string
	if err := tx.QueryRowContext(ctx, "SELECT gen_random_uuid()").Scan(&withdrawalID); err != nil {
		return err
	}
	op := movement{key: "reserve:" + e.ID, kind: "RESERVA_SAQUE", correlation: e.ID, withdrawal: withdrawalID}
	if err := post(ctx, tx, op, map[string]ledger.Cents{
		ledger.Account(e.Seller, "DISPONIVEL"): -e.Amount, ledger.Account(e.Seller, "RESERVADO_SAQUE"): e.Amount,
	}); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO payout.saque
	(id,chave_idempotencia,vendedor,valor,conta_disponivel_ref,movimentacao_reserva_ref,configuracao_pix_id)
	VALUES ($1,$2,$3,$4,(SELECT id FROM ledger.conta WHERE codigo=$5),
	   (SELECT id FROM ledger.movimentacao WHERE chave_idempotencia=$6),$7)`,
		withdrawalID, e.ID, e.Seller, e.Amount, ledger.Account(e.Seller, "DISPONIVEL"), op.key, configID)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.outbox
	(schema_origem,tipo_origem,origem_id,tipo_mensagem,versao_mensagem,correlacao_id,payload)
	VALUES ('payout','saque',$1,$2,1,$3,$4)`, withdrawalID, PixScheduleCommand, e.ID, payload)
	return err
}

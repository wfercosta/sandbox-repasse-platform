package fixture

import (
	"context"
	"fmt"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/telemetry"
	"golang.org/x/sync/errgroup"
)

// Demo uses a fixed namespace per scenario. Replaying it checks the original balances.
func (s Simulator) Demo(ctx context.Context, scenario string) error {
	if scenario != "success" && scenario != "timeout" && scenario != "failure" {
		return ledger.ErrInvalid
	}
	ctx, span := telemetry.Start(ctx, "", "demo")
	defer span.End()
	id := "8812-" + scenario
	sellerA, sellerB := "A-"+scenario, "B-"+scenario
	p := ledger.Payment{ID: id, Items: []ledger.Item{{ID: "1", Seller: sellerA, Amount: 5990}, {ID: "2", Seller: sellerB, Amount: 14010}}, Freight: 2347, Total: 22347}
	event := postgres.Event{ID: id, Kind: "split", Payment: &p, Traceparent: telemetry.Parent(ctx)}
	var duplicates errgroup.Group
	for range 2 {
		duplicates.Go(func() error { return s.Bus.Publish(ctx, event) })
	}
	if err := duplicates.Wait(); err != nil {
		return err
	}
	db := s.DB
	exists := func(key string) error {
		return wait(ctx, func() (bool, error) {
			var ok bool
			err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM ledger.movimentacao WHERE chave_idempotencia=$1)", key).Scan(&ok)
			return ok, err
		})
	}
	if err := wait(ctx, func() (bool, error) {
		var ok bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM ledger.movimentacao m JOIN ledger.pagamento p ON p.id=m.pagamento_id
			WHERE m.tipo='SPLIT' AND p.provedor_ref='fixture' AND p.pagamento_ref=$1)`, id).Scan(&ok)
		return ok, err
	}); err != nil {
		return fmt.Errorf("split: %w", err)
	}
	for account, want := range map[string]int{"MARKETPLACE": 2400, "TRANSPORTADORA": 2347, ledger.Account(sellerA, "A_LIBERAR"): 5271, ledger.Account(sellerB, "A_LIBERAR"): 12329} {
		var got int
		err := db.QueryRowContext(ctx, `SELECT coalesce(sum(l.valor),0)::bigint FROM ledger.lancamento l
			JOIN ledger.movimentacao m ON m.id=l.movimentacao_id
			JOIN ledger.conta c ON c.id=l.conta_id
			JOIN ledger.pagamento p ON p.id=m.pagamento_id
			WHERE m.tipo='SPLIT' AND p.provedor_ref='fixture' AND p.pagamento_ref=$1 AND c.codigo=$2`, id, account).Scan(&got)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("split %s: %d != %d", account, got, want)
		}
	}
	delivered := time.Date(2026, 1, 6, 14, 0, 0, 0, time.UTC)
	release := postgres.Event{ID: id, Kind: "release", Delivered: delivered, Reconciled: delivered.Add(48 * time.Hour), AsOf: delivered.Add(7 * 24 * time.Hour), Traceparent: event.Traceparent}
	if err := s.Bus.Publish(ctx, release); err != nil {
		return err
	}
	if err := wait(ctx, func() (bool, error) {
		var ok bool
		err := db.QueryRowContext(ctx, `SELECT count(*) > 0 AND bool_and(a.status='LIBERADA')
			FROM ledger.alocacao a JOIN ledger.pagamento p ON p.id=a.pagamento_id
			WHERE p.provedor_ref='fixture' AND p.pagamento_ref=$1 AND a.item_ref IS NOT NULL`, id).Scan(&ok)
		return ok, err
	}); err != nil {
		return fmt.Errorf("release: %w", err)
	}
	request := postgres.Event{ID: id, Kind: "withdraw", Seller: sellerA, Amount: 2000, Scenario: scenario, Traceparent: event.Traceparent}
	if err := s.Bus.Publish(ctx, request); err != nil {
		return err
	}
	if err := exists("outcome:" + id); err != nil {
		return fmt.Errorf("Pix: %w", err)
	}
	expected := ledger.Cents(3271)
	if scenario == "failure" {
		expected = 5271
	}
	for seller, want := range map[string]ledger.Cents{sellerA: expected, sellerB: 12329} {
		position, err := (postgres.Store{DB: s.DB}).Position(ctx, seller)
		if err != nil {
			return err
		}
		if position != (postgres.SellerPosition{Available: want}) {
			return fmt.Errorf("%s: unexpected position %+v, expected %d available", seller, position, want)
		}
	}
	var results, unknown int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM fixture.psp_simulado WHERE chave=$1),
 (SELECT count(*) FROM payout.evento_saque e JOIN payout.saque s ON s.id=e.saque_id
  WHERE s.chave_idempotencia=$1 AND e.tipo='TRANSFERENCIA_DESCONHECIDA')`, id).Scan(&results, &unknown); err != nil {
		return err
	}
	if results != 1 || scenario == "timeout" && unknown != 1 {
		return fmt.Errorf("unexpected PSP history: %d decisions, %d timeouts", results, unknown)
	}
	fmt.Printf("OK pedido=%s disponivel_A=%d disponivel_B=12329 reserva=0 centavos trace_id=%s\n", id, expected, span.SpanContext().TraceID())
	return nil
}

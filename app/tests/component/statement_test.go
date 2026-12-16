//go:build integration

package component

import (
	"testing"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

func TestPositionAndStatement(t *testing.T) {
	store, _, db := database(t)
	ctx := t.Context()
	payment := ledger.Payment{
		ID: "payment", ProviderRef: "psp", OrderRef: "order",
		Items: []ledger.Item{{ID: "line", Seller: "A", Amount: 10000}}, Total: 10000,
	}
	submit := func(e postgres.Event) {
		t.Helper()
		applied, err := store.Apply(ctx, e)
		check(t, err)
		if !applied {
			t.Fatal("expected the first operation to change the ledger")
		}
	}
	position := func(seller string, want postgres.SellerPosition) {
		t.Helper()
		got, err := store.Position(ctx, seller)
		check(t, err)
		if got != want {
			t.Fatalf("position %+v, want %+v", got, want)
		}
	}
	submit(postgres.Event{Kind: "split", ID: "payment-event", Payment: &payment})
	position("A", postgres.SellerPosition{ToRelease: 8800})
	position("other", postgres.SellerPosition{})
	var allocationID string
	check(t, db.QueryRowContext(ctx, "SELECT id FROM ledger.alocacao WHERE item_ref='line'").Scan(&allocationID))
	now := time.Date(2026, 2, 1, 14, 0, 0, 0, time.UTC)
	check(t, store.RecordDelivery(ctx, allocationID, now.Add(-7*24*time.Hour)))
	check(t, store.RecordReconciliation(ctx, allocationID, now))
	released, err := store.ReleaseAllocation(ctx, allocationID, now)
	check(t, err)
	if !released {
		t.Fatal("allocation did not release at its eligibility date")
	}

	submit(postgres.Event{Kind: "withdraw", ID: "withdrawal", Seller: "A", Amount: 2000, Scenario: "success"})
	position("A", postgres.SellerPosition{Available: 6800, Reserved: 2000})
	submit(postgres.Event{Kind: "CONFIRMADO", ID: "withdrawal"})
	position("A", postgres.SellerPosition{Available: 6800})
	var withdrawalID string
	check(t, db.QueryRowContext(ctx, "SELECT id FROM payout.saque WHERE chave_idempotencia='withdrawal'").Scan(&withdrawalID))

	account := ledger.Account("A", "DISPONIVEL")
	page, err := store.Statement(ctx, account, 0, 1)
	check(t, err)
	if len(page) != 1 {
		t.Fatalf("expected one entry on the first page, got %d", len(page))
	}
	entry := page[0]
	if entry.ID == "" || entry.MovementID == "" || entry.Version != 1 || entry.Direction != "CREDITO" ||
		entry.Amount != 8800 || entry.Operation != "LIBERACAO_SALDO" || entry.RecordedAt.IsZero() ||
		entry.ProviderRef != "psp" || entry.PaymentRef != "payment" || entry.OrderRef != "order" || entry.ItemRef != "line" {
		t.Fatalf("first statement entry: %+v", entry)
	}

	page, err = store.Statement(ctx, account, entry.Version, 1)
	check(t, err)
	if len(page) != 1 || page[0].Version != 2 || page[0].Direction != "DEBITO" ||
		page[0].Operation != "RESERVA_SAQUE" || page[0].Amount != 2000 || page[0].WithdrawalRef != withdrawalID {
		t.Fatalf("second statement page: %+v", page)
	}
	page, err = store.Statement(ctx, account, page[0].Version, 1)
	check(t, err)
	if len(page) != 0 {
		t.Fatalf("unexpected entries at end of statement: %+v", page)
	}
}

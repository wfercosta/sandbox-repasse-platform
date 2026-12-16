//go:build integration

package component

import (
	"errors"
	"testing"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

func TestPixDestination(t *testing.T) {
	store, _, admin := database(t)
	ctx := t.Context()
	now := time.Now().UTC()
	add := func(seller, destination string, from time.Time, until *time.Time) string {
		t.Helper()
		var id string
		check(t, admin.QueryRowContext(ctx, `INSERT INTO payout.configuracao_pix
			(seller_ref,destino_ref,ativa_desde,inativa_desde) VALUES ($1,$2,$3,$4) RETURNING id`,
			seller, destination, from, until).Scan(&id))
		return id
	}
	end := now.Add(-time.Hour)
	start := now.Add(-3 * time.Hour)
	foreign := add("B", "fixture-b", start, nil)
	expired := add("A", "fixture-a-expired", start, &end)
	future := add("A", "fixture-a-future", now.Add(time.Hour), nil)
	original := add("A", "fixture-a-destination-reference", start, nil)

	p := ledger.Payment{ID: "payment", Items: []ledger.Item{{ID: "item", Seller: "A", Amount: 10000}}, Total: 10000}
	_, err := store.Apply(ctx, postgres.Event{Kind: "split", ID: "paid", Payment: &p})
	check(t, err)
	_, err = store.Apply(ctx, postgres.Event{Kind: "release", ID: p.ID, Delivered: now.Add(-8 * 24 * time.Hour), Reconciled: now, AsOf: now})
	check(t, err)

	request := postgres.Event{Kind: "withdraw", ID: "pix", Seller: "A", Amount: 2000, Scenario: "success"}
	for _, id := range []string{foreign, expired, future} {
		request.PixConfigurationID = id
		if _, err := store.Apply(ctx, request); !errors.Is(err, ledger.ErrInvalid) {
			t.Fatalf("configuration %s: %v", id, err)
		}
	}
	position, err := store.Position(ctx, "A")
	check(t, err)
	if position.Available != 8800 || position.Reserved != 0 {
		t.Fatalf("invalid configurations affected the balance: %+v", position)
	}
	request.PixConfigurationID = original
	ok, err := store.Apply(ctx, request)
	check(t, err)
	if !ok {
		t.Fatal("valid configuration must reserve funds after rejected requests rolled back")
	}
	_, err = admin.ExecContext(ctx, "UPDATE payout.configuracao_pix SET inativa_desde=now() WHERE id=$1", original)
	check(t, err)
	replacement := add("A", "fixture-a-new-destination-reference", start, nil)
	request.ID = "pix-after-rotation"
	if _, err := store.Apply(ctx, request); !errors.Is(err, ledger.ErrInvalid) {
		t.Fatalf("withdrawal reused inactive configuration: %v", err)
	}
	request.PixConfigurationID = replacement
	ok, err = store.Apply(ctx, request)
	check(t, err)
	if !ok {
		t.Fatal("replacement configuration must be usable")
	}

	var first, second string
	var leaked bool
	check(t, admin.QueryRowContext(ctx, `SELECT
		(SELECT configuracao_pix_id FROM payout.saque WHERE chave_idempotencia='pix'),
		(SELECT configuracao_pix_id FROM payout.saque WHERE chave_idempotencia='pix-after-rotation'),
		EXISTS(SELECT 1 FROM public.outbox WHERE payload::text LIKE '%destination-reference%')`).
		Scan(&first, &second, &leaked))
	if first != original || second != replacement || leaked {
		t.Fatalf("unexpected snapshot: first=%s second=%s leaked=%t", first, second, leaked)
	}
}

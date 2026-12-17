//go:build integration

package component

import (
	"errors"
	"testing"
	"time"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/ledger"
	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

func TestVersionedCommission(t *testing.T) {
	store, _, admin := database(t)
	ctx := t.Context()
	start := time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	addDefinition := func(code string, version int, kind string, override bool) string {
		t.Helper()
		var id string
		check(t, admin.QueryRowContext(ctx, `INSERT INTO ledger.definicao_parametro
			(codigo,versao,categoria,nome,descricao,tipo_valor,esquema_valor,
			 permite_sobrescrita_seller,registrado_por_ref,motivo_alteracao)
			VALUES ($1,$2,'teste',$1,$1,$3,'{}',$4,'test','fixture') RETURNING id`,
			code, version, kind, override).Scan(&id))
		return id
	}
	addValue := func(definition, scope string, seller any, raw string, from time.Time, until *time.Time) error {
		_, err := admin.ExecContext(ctx, `INSERT INTO ledger.parametro
			(definicao_id,versao,escopo,seller_ref,valor,status,vigente_de,vigente_ate,motivo_alteracao,registrado_por_ref)
			VALUES ($1,1,$2,$3,$4,'PUBLICADO',$5,$6,'fixture','test')`,
			definition, scope, seller, raw, from, until)
		return err
	}
	expectSQLState := func(err error, want string) {
		t.Helper()
		var failure interface{ SQLState() string }
		if !errors.As(err, &failure) || failure.SQLState() != want {
			t.Fatalf("wanted SQLSTATE %s, got %v", want, err)
		}
	}
	second := addDefinition("COMISSAO_TRAMO", 2, "DECIMAL", true)
	third := addDefinition("COMISSAO_TRAMO", 3, "DECIMAL", true)
	check(t, addValue(second, "SELLER", "A", "12.5", start, &end))
	expectSQLState(addValue(third, "SELLER", "A", "15", start.Add(time.Hour), nil), "23P01")
	check(t, addValue(third, "SELLER", "A", "15", end, nil))

	object := addDefinition("OBJETO_TESTE", 1, "OBJETO", false)
	expectSQLState(addValue(object, "SELLER", "A", `{"dias":30}`, start, nil), "23514")
	expectSQLState(addValue(object, "GLOBAL", nil, "30", start, nil), "23514")
	check(t, addValue(object, "GLOBAL", nil, `{"dias":30}`, start, nil))

	submit := func(ref string, at time.Time, appliedFirst bool) {
		t.Helper()
		payment := ledger.Payment{ID: ref, ProviderRef: "psp", ConfirmedAt: &at, Total: 2008,
			Items: []ledger.Item{
				{ID: "a", Seller: "A", Amount: 502},
				{ID: "b", Seller: "A", Amount: 502},
				{ID: "c", Seller: "B", Amount: 1004},
			}}
		got, err := store.Apply(ctx, postgres.Event{Kind: "split", ID: ref + "-event", Payment: &payment})
		check(t, err)
		if got != appliedFirst {
			t.Fatalf("%s applied=%t, want %t", ref, got, appliedFirst)
		}
	}
	checkRate := func(ref, seller, scope string, definition int, rate string, commission int64) {
		t.Helper()
		var matched bool
		check(t, admin.QueryRowContext(ctx, `SELECT bool_and(a.parametros_aplicados->>'escopo'=$3
			AND (a.parametros_aplicados->>'versao_definicao')::integer=$4
			AND (a.parametros_aplicados->>'valor')::numeric=$5::text::numeric)
			AND sum(a.valor_comissao)=$6
			FROM ledger.alocacao a JOIN ledger.pagamento p ON p.id=a.pagamento_id
			WHERE p.provedor_ref='psp' AND p.pagamento_ref=$1 AND a.vendedor=$2`,
			ref, seller, scope, definition, rate, commission).Scan(&matched))
		if !matched {
			t.Fatalf("%s seller %s: did not apply %s %s%% (definition %d)", ref, seller, scope, rate, definition)
		}
	}

	submit("before", start.Add(-time.Microsecond), true)
	submit("during", start, true)
	submit("next", end, true)
	submit("during", start, false)
	checkRate("before", "A", "GLOBAL", 1, "12", 120)
	checkRate("during", "A", "SELLER", 2, "12.5", 126)
	checkRate("during", "B", "GLOBAL", 1, "12", 120)
	checkRate("next", "A", "SELLER", 3, "15", 151)
}

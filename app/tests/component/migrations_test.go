//go:build integration

package component

import (
	"os"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/wfercosta/sandbox-repasse-platform/app/migrations"
)

func TestLedgerIdentifiersUpgrade(t *testing.T) {
	ctx := t.Context()
	_, db := postgresContainer(t)
	previous, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../migrations"))
	check(t, err)
	_, err = previous.UpTo(ctx, 4)
	check(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO ledger.conta (codigo,saldo,versao) VALUES
		  ('RECEBIVEIS',1000,1),('MARKETPLACE',120,1),('VENDEDOR:A:A_LIBERAR',0,2),
		  ('VENDEDOR:A:DISPONIVEL',780,2),('VENDEDOR:A:RESERVADO_SAQUE',100,1);
		INSERT INTO ledger.movimentacao (chave_idempotencia, registrada_em)
		  VALUES ('split:referencia:legada','2026-01-01T09:00:00Z'),
		         ('release:referencia:legada','2026-01-10T09:00:00Z'),
		         ('reserve:withdrawal','2026-01-10T10:00:00Z');
		INSERT INTO ledger.pagamento (id,valor,liberado) VALUES ('referencia:legada',1000,true);
		INSERT INTO ledger.alocacao (pagamento_id,item_ref,vendedor,valor_bruto,valor_comissao)
		  VALUES ('referencia:legada','item','A',1000,120);
		INSERT INTO public.inbox (consumidor,origem,mensagem_ref,conteudo) VALUES
		  ('contas','release','referencia:legada','{"Delivered":"2026-01-03T09:00:00Z","Reconciled":"2026-01-05T09:00:00Z","AsOf":"2026-01-10T09:00:00Z"}');
		INSERT INTO ledger.lancamento (movimentacao_id,conta_id,valor,natureza,versao_conta) VALUES
		  ('split:referencia:legada','RECEBIVEIS',1000,'DEBITO',1),
		  ('split:referencia:legada','MARKETPLACE',120,'CREDITO',1),
		  ('split:referencia:legada','VENDEDOR:A:A_LIBERAR',880,'CREDITO',1),
		  ('release:referencia:legada','VENDEDOR:A:A_LIBERAR',880,'DEBITO',2),
		  ('release:referencia:legada','VENDEDOR:A:DISPONIVEL',880,'CREDITO',1),
		  ('reserve:withdrawal','VENDEDOR:A:DISPONIVEL',100,'DEBITO',2),
		  ('reserve:withdrawal','VENDEDOR:A:RESERVADO_SAQUE',100,'CREDITO',1);
		INSERT INTO payout.saque (id,vendedor,valor,status) VALUES ('withdrawal','A',100,'DESCONHECIDO');
		INSERT INTO payout.evento_saque (saque_id,tipo) VALUES ('withdrawal','DESCONHECIDO');
		INSERT INTO public.outbox (origem_id,payload,tentativas) VALUES
		  ('withdrawal','{"ID":"withdrawal","Kind":"withdraw","Seller":"A","Amount":100,"Scenario":"timeout"}',2)
	`)
	check(t, err)
	check(t, migrations.Run(ctx, db, true))
	check(t, migrations.Run(ctx, db, true))

	var matched int
	err = db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM ledger.lancamento l
		JOIN ledger.conta c ON c.id=l.conta_id
		JOIN ledger.movimentacao m ON m.id=l.movimentacao_id
		JOIN ledger.pagamento p ON p.id=m.pagamento_id
		JOIN ledger.alocacao a ON a.pagamento_id=p.id
		WHERE m.chave_idempotencia='split:referencia:legada' AND m.tipo='SPLIT'
		  AND m.correlacao_id='referencia:legada' AND m.registrada_em='2026-01-01T09:00:00Z'
		  AND p.provedor_ref='fixture' AND p.pagamento_ref='referencia:legada'
		  AND p.liberado AND a.valor_liquido=880 AND a.status='LIBERADA'
		  AND a.entrega_confirmada_em='2026-01-03T09:00:00Z'
		  AND a.conciliada_em='2026-01-05T09:00:00Z'
		  AND a.elegivel_liberacao_em='2026-01-10T09:00:00Z'
		  AND a.liberada_em='2026-01-10T09:00:00Z'
		  AND l.versao_conta=1
		  AND CASE c.codigo
		    WHEN 'RECEBIVEIS' THEN l.natureza='DEBITO' AND l.valor=1000
		    WHEN 'MARKETPLACE' THEN l.natureza='CREDITO' AND l.valor=120
		    WHEN 'VENDEDOR:A:A_LIBERAR' THEN l.natureza='CREDITO' AND l.valor=880
		    ELSE false
		  END
	`).Scan(&matched)
	check(t, err)
	if matched != 3 {
		t.Fatalf("retained %d of 3 historical postings", matched)
	}
	var allocated int
	err = db.QueryRowContext(ctx, `SELECT sum(a.valor_liquido) FROM ledger.alocacao a
	  JOIN ledger.pagamento p ON p.id=a.pagamento_id WHERE p.pagamento_ref='referencia:legada'`).
		Scan(&allocated)
	check(t, err)
	if allocated != 1000 {
		t.Fatalf("historical aggregate allocations do not close: %d", allocated)
	}
	var linked bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1
		FROM public.outbox o JOIN payout.saque s ON s.id=o.origem_id
		JOIN ledger.movimentacao m ON m.id=s.movimentacao_reserva_ref AND m.saque_ref=s.id
		JOIN payout.evento_saque e ON e.saque_id=s.id
		WHERE s.chave_idempotencia='withdrawal' AND s.status_agendamento='PENDENTE'
		  AND s.status_transferencia='DESCONHECIDA' AND s.valor=100
		  AND m.chave_idempotencia='reserve:withdrawal' AND o.correlacao_id='withdrawal'
		  AND o.tentativas=2 AND o.payload->>'ID'='withdrawal' AND e.tipo='TRANSFERENCIA_DESCONHECIDA'
	)`).Scan(&linked)
	check(t, err)
	if !linked {
		t.Fatal("migration lost the historical withdrawal, reservation, reply or pending message")
	}
}

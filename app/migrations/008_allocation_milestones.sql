-- +goose Up
ALTER TABLE ledger.alocacao
  ADD COLUMN entrega_confirmada_em timestamptz,
  ADD COLUMN conciliada_em timestamptz,
  ADD COLUMN elegivel_liberacao_em timestamptz,
  ADD COLUMN liberada_em timestamptz,
  ADD COLUMN status text NOT NULL DEFAULT 'A_LIBERAR'
    CHECK (status IN ('A_LIBERAR', 'LIBERADA', 'ESTORNADA'));
ALTER TABLE ledger.lancamento
  ADD COLUMN alocacao_id uuid REFERENCES ledger.alocacao(id);

-- Recover only the milestones actually recorded by the old demo.
UPDATE ledger.alocacao a
SET status = 'LIBERADA',
    entrega_confirmada_em = (i.conteudo->>'Delivered')::timestamptz,
    conciliada_em = (i.conteudo->>'Reconciled')::timestamptz,
    elegivel_liberacao_em = CASE
      WHEN i.conteudo ? 'Delivered' AND i.conteudo ? 'Reconciled' THEN
        greatest((i.conteudo->>'Delivered')::timestamptz + interval '168 hours',
                 (i.conteudo->>'Reconciled')::timestamptz)
      END,
    liberada_em = m.registrada_em
FROM ledger.pagamento p
LEFT JOIN public.inbox i ON i.consumidor='contas' AND i.origem='release' AND i.mensagem_ref=p.pagamento_ref
LEFT JOIN ledger.movimentacao m ON m.pagamento_id=p.id AND m.tipo='LIBERACAO_SALDO'
WHERE a.pagamento_id=p.id AND p.provedor_ref='fixture' AND p.liberado;

GRANT UPDATE (entrega_confirmada_em, conciliada_em, elegivel_liberacao_em, liberada_em, status)
  ON ledger.alocacao TO repasse;

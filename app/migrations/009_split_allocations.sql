-- +goose Up
-- Commission and freight have no order item or seller release lifecycle.
ALTER TABLE ledger.alocacao
  ALTER COLUMN item_ref DROP NOT NULL,
  ALTER COLUMN vendedor DROP NOT NULL,
  ALTER COLUMN status DROP NOT NULL,
  ALTER COLUMN status DROP DEFAULT,
  ADD CHECK ((item_ref IS NULL) = (vendedor IS NULL)),
  ADD CHECK ((item_ref IS NULL) = (status IS NULL));
CREATE UNIQUE INDEX alocacao_agregado_destino
  ON ledger.alocacao(pagamento_id, conta_destino_id) WHERE item_ref IS NULL;
CREATE INDEX lancamentos_alocacao
  ON ledger.lancamento(alocacao_id) WHERE alocacao_id IS NOT NULL;

-- Preserve the historic journal. Aggregate allocations can be reconstructed
-- from the actual credits, even when individual historic credits cannot.
INSERT INTO ledger.alocacao(pagamento_id, conta_destino_id, valor_bruto, valor_comissao)
SELECT m.pagamento_id, l.conta_id, sum(l.valor)::bigint, 0
FROM ledger.movimentacao m
JOIN ledger.lancamento l ON l.movimentacao_id = m.id
JOIN ledger.conta c ON c.id = l.conta_id
WHERE m.tipo = 'SPLIT' AND m.pagamento_id IS NOT NULL AND l.natureza = 'CREDITO'
  AND c.codigo IN ('MARKETPLACE','TRANSPORTADORA')
GROUP BY m.pagamento_id, l.conta_id;

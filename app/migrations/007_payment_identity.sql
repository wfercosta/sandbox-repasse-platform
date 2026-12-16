-- +goose Up
ALTER TABLE ledger.pagamento
  ADD COLUMN uuid_ref uuid NOT NULL DEFAULT gen_random_uuid(),
  ADD COLUMN provedor_ref text NOT NULL DEFAULT 'fixture',
  ADD COLUMN pedido_ref text,
  ADD COLUMN confirmado_em timestamptz,
  ADD COLUMN moeda text NOT NULL DEFAULT 'BRL';
ALTER TABLE ledger.pagamento ALTER COLUMN provedor_ref DROP DEFAULT;
ALTER TABLE ledger.alocacao
  ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid(),
  ADD COLUMN pagamento_uuid uuid,
  ADD COLUMN conta_destino_id uuid REFERENCES ledger.conta(id),
  ADD COLUMN valor_liquido bigint GENERATED ALWAYS AS (valor_bruto - valor_comissao) STORED;
ALTER TABLE ledger.movimentacao ADD COLUMN pagamento_id uuid;

UPDATE ledger.alocacao a
SET pagamento_uuid = p.uuid_ref, conta_destino_id = c.id
FROM ledger.pagamento p, ledger.conta c
WHERE p.id = a.pagamento_id AND c.codigo = 'VENDEDOR:' || a.vendedor || ':A_LIBERAR';
UPDATE ledger.movimentacao m SET pagamento_id = p.uuid_ref
FROM ledger.pagamento p
WHERE m.correlacao_id = p.id AND m.tipo IN ('SPLIT', 'LIBERACAO_SALDO', 'LIQUIDACAO_PSP');

ALTER TABLE ledger.alocacao
  DROP CONSTRAINT alocacao_pkey,
  DROP CONSTRAINT alocacao_pagamento_id_fkey,
  DROP COLUMN pagamento_id;
ALTER TABLE ledger.pagamento DROP CONSTRAINT pagamento_pkey;
ALTER TABLE ledger.pagamento RENAME COLUMN id TO pagamento_ref;
ALTER TABLE ledger.pagamento RENAME COLUMN uuid_ref TO id;
ALTER TABLE ledger.pagamento
  ADD PRIMARY KEY (id),
  ADD UNIQUE (provedor_ref, pagamento_ref);
ALTER TABLE ledger.alocacao RENAME COLUMN pagamento_uuid TO pagamento_id;
ALTER TABLE ledger.alocacao
  ALTER COLUMN pagamento_id SET NOT NULL,
  ALTER COLUMN conta_destino_id SET NOT NULL,
  ADD PRIMARY KEY (id),
  ADD UNIQUE (pagamento_id, item_ref),
  ADD FOREIGN KEY (pagamento_id) REFERENCES ledger.pagamento(id);
ALTER TABLE ledger.movimentacao
  ADD FOREIGN KEY (pagamento_id) REFERENCES ledger.pagamento(id);
CREATE INDEX movimentacoes_pagamento ON ledger.movimentacao(pagamento_id);

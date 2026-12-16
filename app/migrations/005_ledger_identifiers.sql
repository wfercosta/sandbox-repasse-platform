-- +goose Up
-- Backfill internal identifiers without changing historical amounts or versions.
ALTER TABLE ledger.conta ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE ledger.movimentacao
  ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid(),
  ADD COLUMN tipo text,
  ADD COLUMN correlacao_id text,
  ADD COLUMN ocorrida_em timestamptz,
  ADD COLUMN movimentacao_original_id uuid;
ALTER TABLE ledger.lancamento
  ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid(),
  ADD COLUMN conta_uuid uuid,
  ADD COLUMN movimentacao_uuid uuid;

UPDATE ledger.lancamento l
SET conta_uuid = c.id, movimentacao_uuid = m.id
FROM ledger.conta c, ledger.movimentacao m
WHERE l.conta_id = c.codigo AND l.movimentacao_id = m.chave_idempotencia;

-- Historic rows were created through the local exercise's operation keys.
UPDATE ledger.movimentacao
SET correlacao_id = substring(chave_idempotencia FROM position(':' IN chave_idempotencia) + 1),
    tipo = CASE split_part(chave_idempotencia, ':', 1)
      WHEN 'split' THEN 'SPLIT'
      WHEN 'settlement' THEN 'LIQUIDACAO_PSP'
      WHEN 'release' THEN 'LIBERACAO_SALDO'
      WHEN 'reserve' THEN 'RESERVA_SAQUE'
      WHEN 'outcome' THEN CASE (SELECT status FROM payout.saque
        WHERE id = substring(chave_idempotencia FROM position(':' IN chave_idempotencia) + 1))
        WHEN 'CONFIRMADO' THEN 'LIQUIDACAO_SAQUE'
        WHEN 'RECUSADO' THEN 'DEVOLUCAO_RESERVA' END
    END;
UPDATE ledger.movimentacao m
SET movimentacao_original_id = anterior.id
FROM ledger.movimentacao anterior
WHERE m.tipo IN ('LIQUIDACAO_SAQUE', 'DEVOLUCAO_RESERVA')
  AND anterior.chave_idempotencia = 'reserve:' || m.correlacao_id;

ALTER TABLE ledger.lancamento
  DROP CONSTRAINT lancamento_pkey,
  DROP CONSTRAINT lancamento_conta_id_fkey,
  DROP CONSTRAINT lancamento_movimentacao_id_fkey,
  DROP COLUMN conta_id,
  DROP COLUMN movimentacao_id;

ALTER TABLE ledger.conta
  DROP CONSTRAINT conta_pkey,
  ADD PRIMARY KEY (id),
  ADD UNIQUE (codigo);
ALTER TABLE ledger.movimentacao
  DROP CONSTRAINT movimentacao_pkey,
  ADD PRIMARY KEY (id),
  ADD UNIQUE (chave_idempotencia),
  ALTER COLUMN tipo SET NOT NULL,
  ALTER COLUMN correlacao_id SET NOT NULL,
  ADD CHECK (tipo IN ('SPLIT','LIQUIDACAO_PSP','LIBERACAO_SALDO','RESERVA_SAQUE',
    'LIQUIDACAO_SAQUE','DEVOLUCAO_RESERVA','RETENCAO','DESBLOQUEIO','ESTORNO','CHARGEBACK','AJUSTE_CONCILIACAO')),
  ADD FOREIGN KEY (movimentacao_original_id) REFERENCES ledger.movimentacao(id);

ALTER TABLE ledger.lancamento RENAME COLUMN conta_uuid TO conta_id;
ALTER TABLE ledger.lancamento RENAME COLUMN movimentacao_uuid TO movimentacao_id;
ALTER TABLE ledger.lancamento
  ALTER COLUMN conta_id SET NOT NULL,
  ALTER COLUMN movimentacao_id SET NOT NULL,
  ADD PRIMARY KEY (id),
  ADD UNIQUE (conta_id, versao_conta),
  ADD FOREIGN KEY (conta_id) REFERENCES ledger.conta(id),
  ADD FOREIGN KEY (movimentacao_id) REFERENCES ledger.movimentacao(id);
CREATE INDEX lancamentos_operacao ON ledger.lancamento(movimentacao_id);

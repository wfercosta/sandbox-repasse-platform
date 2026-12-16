-- +goose Up
ALTER TABLE payout.saque
  ADD COLUMN uuid_ref uuid NOT NULL DEFAULT gen_random_uuid(),
  ADD COLUMN conta_disponivel_ref uuid,
  ADD COLUMN movimentacao_reserva_ref uuid;
ALTER TABLE payout.evento_saque
  ADD COLUMN saque_uuid uuid;
ALTER TABLE ledger.movimentacao ADD COLUMN saque_ref uuid;
ALTER TABLE public.outbox
  ADD COLUMN origem_uuid uuid,
  ADD COLUMN schema_origem text,
  ADD COLUMN tipo_mensagem text,
  ADD COLUMN versao_mensagem integer,
  ADD COLUMN correlacao_id text,
  ADD COLUMN tipo_origem text,
  ADD COLUMN proxima_tentativa_em timestamptz,
  ADD COLUMN ultimo_erro text;

UPDATE payout.saque s
SET conta_disponivel_ref = c.id, movimentacao_reserva_ref = m.id
FROM ledger.conta c, ledger.movimentacao m
WHERE c.codigo = 'VENDEDOR:' || s.vendedor || ':DISPONIVEL'
  AND m.chave_idempotencia = 'reserve:' || s.id;
UPDATE payout.evento_saque e SET saque_uuid = s.uuid_ref FROM payout.saque s WHERE e.saque_id = s.id;
UPDATE ledger.movimentacao m SET saque_ref = s.uuid_ref FROM payout.saque s
WHERE m.chave_idempotencia IN ('reserve:' || s.id, 'outcome:' || s.id);
UPDATE public.outbox o
SET origem_uuid = s.uuid_ref,
    schema_origem = 'payout',
    tipo_mensagem = 'gateway-financeiro-cmd-agendar-transferencia-pix',
    versao_mensagem = 1,
    correlacao_id = o.origem_id,
    tipo_origem = 'saque'
FROM payout.saque s WHERE o.origem_id = s.id;

ALTER TABLE payout.evento_saque
  DROP CONSTRAINT evento_saque_pkey,
  DROP CONSTRAINT evento_saque_saque_id_fkey,
  DROP COLUMN saque_id;
ALTER TABLE payout.saque DROP CONSTRAINT saque_pkey;
ALTER TABLE payout.saque RENAME COLUMN id TO chave_idempotencia;
ALTER TABLE payout.saque RENAME COLUMN uuid_ref TO id;
ALTER TABLE payout.saque
  ADD PRIMARY KEY (id),
  ADD UNIQUE (chave_idempotencia),
  ADD UNIQUE (movimentacao_reserva_ref),
  ALTER COLUMN conta_disponivel_ref SET NOT NULL,
  ALTER COLUMN movimentacao_reserva_ref SET NOT NULL;

ALTER TABLE payout.evento_saque RENAME COLUMN saque_uuid TO saque_id;
ALTER TABLE payout.evento_saque
  ALTER COLUMN saque_id SET NOT NULL,
  ADD PRIMARY KEY (saque_id, tipo),
  ADD FOREIGN KEY (saque_id) REFERENCES payout.saque(id);

ALTER TABLE public.outbox DROP COLUMN origem_id;
ALTER TABLE public.outbox RENAME COLUMN origem_uuid TO origem_id;
ALTER TABLE public.outbox
  ALTER COLUMN origem_id SET NOT NULL,
  ALTER COLUMN schema_origem SET NOT NULL,
  ALTER COLUMN tipo_mensagem SET NOT NULL,
  ALTER COLUMN versao_mensagem SET NOT NULL,
  ALTER COLUMN correlacao_id SET NOT NULL,
  ALTER COLUMN tipo_origem SET NOT NULL,
  ADD CHECK (schema_origem IN ('ledger', 'payout', 'conciliacao')),
  ADD CHECK (versao_mensagem > 0);
CREATE INDEX outbox_origem ON public.outbox (schema_origem, tipo_origem, origem_id);

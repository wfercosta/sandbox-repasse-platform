-- +goose Up
ALTER TABLE payout.saque
  ADD COLUMN status_agendamento text NOT NULL DEFAULT 'PENDENTE'
    CHECK (status_agendamento IN ('PENDENTE','CONFIRMADO','RECUSADO','DESCONHECIDO')),
  ADD COLUMN status_transferencia text NOT NULL DEFAULT 'PENDENTE'
    CHECK (status_transferencia IN ('PENDENTE','CONFIRMADA','REJEITADA','DESCONHECIDA')),
  ADD COLUMN agendamento_ref text,
  ADD COLUMN codigo_falha_agendamento text,
  ADD COLUMN transferencia_ref text,
  ADD COLUMN solicitado_em timestamptz;
UPDATE payout.saque s
SET status_transferencia = CASE s.status
      WHEN 'CONFIRMADO' THEN 'CONFIRMADA'
      WHEN 'RECUSADO' THEN 'REJEITADA'
      WHEN 'DESCONHECIDO' THEN 'DESCONHECIDA'
      ELSE 'PENDENTE'
    END,
    solicitado_em = m.registrada_em
FROM ledger.movimentacao m
WHERE m.id=s.movimentacao_reserva_ref;
ALTER TABLE payout.saque
  DROP COLUMN status,
  ALTER COLUMN solicitado_em SET DEFAULT now(),
  ALTER COLUMN solicitado_em SET NOT NULL;

ALTER TABLE payout.evento_saque
  DROP CONSTRAINT evento_saque_pkey,
  ADD COLUMN id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  ADD COLUMN evento_ref text UNIQUE,
  ADD COLUMN codigo_retorno text,
  ADD COLUMN ocorrido_em timestamptz;
UPDATE payout.evento_saque
SET evento_ref='fixture-transfer:' || saque_id::text || ':' || tipo,
    tipo=CASE tipo
      WHEN 'CONFIRMADO' THEN 'TRANSFERENCIA_CONFIRMADA'
      WHEN 'RECUSADO' THEN 'TRANSFERENCIA_REJEITADA'
      WHEN 'DESCONHECIDO' THEN 'TRANSFERENCIA_DESCONHECIDA'
    END;
ALTER TABLE payout.evento_saque ALTER COLUMN evento_ref SET NOT NULL;
CREATE INDEX eventos_saque_historico ON payout.evento_saque(saque_id, registrado_em, id);

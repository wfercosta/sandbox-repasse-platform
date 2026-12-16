-- +goose Up
CREATE TABLE payout.saque (
  id text PRIMARY KEY,
  vendedor text NOT NULL,
  valor bigint NOT NULL CHECK (valor > 0),
  status text NOT NULL CHECK (status IN ('RESERVADO','DESCONHECIDO','CONFIRMADO','RECUSADO'))
);
CREATE TABLE payout.evento_saque (
  saque_id text REFERENCES payout.saque,
  tipo text NOT NULL,
  registrado_em timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (saque_id,tipo)
);
-- The simulator keeps its own durable record of the PSP's decision.
CREATE TABLE payout.psp_simulado (
  chave text PRIMARY KEY,
  resultado text NOT NULL CHECK (resultado IN ('CONFIRMADO','RECUSADO'))
);
GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA payout TO repasse;
GRANT UPDATE ON payout.saque TO repasse;

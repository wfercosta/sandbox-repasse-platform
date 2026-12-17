-- +goose Up
CREATE SCHEMA ledger;
CREATE SCHEMA payout;
CREATE SCHEMA conciliacao;
-- Dedicated user for the disposable local database.
CREATE ROLE repasse LOGIN PASSWORD 'local';
GRANT USAGE ON SCHEMA ledger, payout, conciliacao TO repasse;

CREATE TABLE public.inbox (
  consumidor text NOT NULL,
  origem text NOT NULL,
  mensagem_ref text NOT NULL,
  conteudo jsonb NOT NULL,
  processada_em timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (consumidor, origem, mensagem_ref)
);

CREATE TABLE public.outbox (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  origem_id text NOT NULL UNIQUE,
  payload jsonb NOT NULL,
  criada_em timestamptz NOT NULL DEFAULT now(),
  publicada_em timestamptz,
  tentativas integer NOT NULL DEFAULT 0,
  processamento_ate timestamptz,
  token_processamento uuid
);
CREATE INDEX outbox_pendente ON public.outbox(criada_em) WHERE publicada_em IS NULL;
GRANT SELECT, INSERT ON public.inbox TO repasse;
GRANT SELECT, INSERT, UPDATE ON public.outbox TO repasse;

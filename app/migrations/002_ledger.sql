-- +goose Up
CREATE TABLE ledger.conta (
  codigo text PRIMARY KEY,
  saldo bigint NOT NULL DEFAULT 0,
  versao bigint NOT NULL DEFAULT 0,
  CHECK (saldo >= 0 OR codigo = 'BANCO')
);
CREATE TABLE ledger.pagamento (
  id text PRIMARY KEY,
  valor bigint NOT NULL CHECK (valor > 0),
  liberado boolean NOT NULL DEFAULT false
);
CREATE TABLE ledger.alocacao (
  pagamento_id text REFERENCES ledger.pagamento,
  item_ref text NOT NULL,
  vendedor text NOT NULL,
  valor_bruto bigint NOT NULL CHECK (valor_bruto > 0),
  valor_comissao bigint NOT NULL CHECK (valor_comissao BETWEEN 0 AND valor_bruto),
  PRIMARY KEY (pagamento_id, item_ref)
);
CREATE TABLE ledger.movimentacao (
  chave_idempotencia text PRIMARY KEY,
  registrada_em timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE ledger.lancamento (
  movimentacao_id text REFERENCES ledger.movimentacao,
  conta_id text REFERENCES ledger.conta,
  valor bigint NOT NULL CHECK (valor > 0),
  natureza text NOT NULL CHECK (natureza IN ('DEBITO','CREDITO')),
  versao_conta bigint NOT NULL,
  PRIMARY KEY (conta_id, versao_conta)
);
CREATE INDEX lancamentos_operacao ON ledger.lancamento(movimentacao_id);
GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA ledger TO repasse;
GRANT UPDATE ON ledger.conta, ledger.pagamento TO repasse;

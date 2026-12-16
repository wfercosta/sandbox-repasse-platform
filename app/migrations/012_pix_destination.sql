-- +goose Up
CREATE TABLE payout.configuracao_pix (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seller_ref text NOT NULL CHECK (btrim(seller_ref)<>''),
  destino_ref text NOT NULL CHECK (btrim(destino_ref)<>''),
  ativa_desde timestamptz NOT NULL,
  inativa_desde timestamptz,
  CHECK (inativa_desde IS NULL OR inativa_desde>ativa_desde)
);
ALTER TABLE payout.saque
  ADD COLUMN configuracao_pix_id uuid REFERENCES payout.configuracao_pix(id);
GRANT SELECT ON payout.configuracao_pix TO repasse;

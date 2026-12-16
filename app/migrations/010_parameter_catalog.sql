-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE ledger.definicao_parametro (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  codigo text NOT NULL,
  versao integer NOT NULL CHECK (versao > 0),
  categoria text NOT NULL,
  nome text NOT NULL,
  descricao text NOT NULL,
  tipo_valor text NOT NULL CHECK (tipo_valor IN ('BOOLEANO','INTEIRO','DECIMAL','TEXTO','OBJETO')),
  esquema_valor jsonb NOT NULL CHECK (jsonb_typeof(esquema_valor)='object'),
  permite_sobrescrita_seller boolean NOT NULL,
  ativo boolean NOT NULL DEFAULT true,
  registrado_por_ref text NOT NULL,
  registrado_em timestamptz NOT NULL DEFAULT now(),
  motivo_alteracao text NOT NULL,
  UNIQUE (codigo, versao),
  UNIQUE (id, codigo)
);

CREATE TABLE ledger.parametro (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  definicao_id uuid NOT NULL,
  -- Materialize the stable code so the exclusion applies across definition versions.
  codigo text NOT NULL,
  versao integer NOT NULL CHECK (versao > 0),
  escopo text NOT NULL CHECK (escopo IN ('GLOBAL','SELLER')),
  seller_ref text,
  valor jsonb NOT NULL,
  status text NOT NULL CHECK (status IN ('RASCUNHO','PUBLICADO','ENCERRADO')),
  vigente_de timestamptz NOT NULL,
  vigente_ate timestamptz,
  motivo_alteracao text NOT NULL,
  registrado_por_ref text NOT NULL,
  registrado_em timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (definicao_id, codigo) REFERENCES ledger.definicao_parametro(id, codigo),
  UNIQUE NULLS NOT DISTINCT (definicao_id, escopo, seller_ref, versao),
  CHECK ((escopo='GLOBAL' AND seller_ref IS NULL)
      OR (escopo='SELLER' AND seller_ref IS NOT NULL AND btrim(seller_ref)<>'')),
  CHECK (vigente_ate IS NULL OR vigente_ate > vigente_de),
  EXCLUDE USING gist (
    codigo WITH =, escopo WITH =, (coalesce(seller_ref,'')) WITH =,
    tstzrange(vigente_de, vigente_ate, '[)') WITH &&
  ) WHERE (status='PUBLICADO')
);

-- +goose StatementBegin
CREATE FUNCTION ledger.validar_parametro() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  definicao ledger.definicao_parametro%ROWTYPE;
  numero numeric;
  valido boolean;
BEGIN
  SELECT * INTO STRICT definicao FROM ledger.definicao_parametro WHERE id=NEW.definicao_id;
  NEW.codigo := definicao.codigo;
  IF NEW.escopo='SELLER' AND NOT definicao.permite_sobrescrita_seller THEN
    RAISE check_violation USING MESSAGE='definicao sem sobrescrita por vendedor';
  END IF;
  IF jsonb_typeof(NEW.valor)='number' THEN
    numero := (NEW.valor #>> '{}')::numeric;
  END IF;
  valido := CASE definicao.tipo_valor
    WHEN 'BOOLEANO' THEN jsonb_typeof(NEW.valor)='boolean'
    WHEN 'INTEIRO' THEN numero IS NOT NULL AND trunc(numero)=numero
    WHEN 'DECIMAL' THEN numero IS NOT NULL
    WHEN 'TEXTO' THEN jsonb_typeof(NEW.valor)='string'
    WHEN 'OBJETO' THEN jsonb_typeof(NEW.valor)='object'
    ELSE false
  END;
  IF NOT valido OR (NEW.codigo='COMISSAO_TRAMO' AND (numero IS NULL OR numero NOT BETWEEN 0 AND 100)) THEN
    RAISE check_violation USING MESSAGE='valor incompatível com a definição do parâmetro';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER parametro_validar BEFORE INSERT OR UPDATE ON ledger.parametro
FOR EACH ROW EXECUTE FUNCTION ledger.validar_parametro();

WITH definicao AS (
  INSERT INTO ledger.definicao_parametro(codigo,versao,categoria,nome,descricao,tipo_valor,
    esquema_valor,permite_sobrescrita_seller,registrado_por_ref,motivo_alteracao)
  VALUES ('COMISSAO_TRAMO',1,'COMISSAO','Comissão Tramo','Percentual sobre os itens do vendedor',
    'DECIMAL','{"unidade":"percentual","minimo":0,"maximo":100}',true,'migracao','Regra inicial da RFC 0001')
  RETURNING id
)
INSERT INTO ledger.parametro(definicao_id,versao,escopo,valor,status,vigente_de,motivo_alteracao,registrado_por_ref)
SELECT id,1,'GLOBAL','12','PUBLICADO','-infinity','Comissão inicial definida na RFC 0001','migracao' FROM definicao;

ALTER TABLE ledger.alocacao ADD COLUMN parametros_aplicados jsonb;
GRANT SELECT ON ledger.definicao_parametro, ledger.parametro TO repasse;

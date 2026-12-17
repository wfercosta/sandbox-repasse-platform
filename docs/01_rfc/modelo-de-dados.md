# Repasse 2.0 — Modelo de dados

Detalhamento das seções 6 e 7 da [RFC 0001](0001-repasse-2.md#7-modelo-de-dados).

## Ledger

O ledger separa as contas por finalidade para dar rastreabilidade às movimentações, preservar a consistência dos registros e facilitar a auditoria.

## Responsabilidades das contas do ledger

| Conta | Identificação lógica | Cardinalidade | Responsabilidade |
|---|---|---|---|
| Recebíveis (PSP) | `RECEBIVEIS:PSP` | Global | Registrar os valores a receber do PSP decorrentes de pagamentos confirmados e ainda não liquidados financeiramente. |
| Liquidação bancária | `BANCO:{ID}` | Uma por conta bancária da plataforma | Representar as entradas liquidadas pelo PSP e as saídas confirmadas pelo banco, inclusive saques via Pix. |
| Marketplace | `MARKETPLACE` | Global | Registrar os valores pertencentes ao marketplace, decorrentes de comissões e receitas sobre as transações realizadas na plataforma. |
| Vendedor - A liberar | `VENDEDOR:{ID}:A_LIBERAR` | Uma por vendedor | Registrar os valores devidos ao vendedor que ainda não atenderam aos critérios de liberação para saque. |
| Vendedor - Disponível | `VENDEDOR:{ID}:DISPONIVEL` | Uma por vendedor | Registrar os valores liberados e elegíveis para saque pelo vendedor. |
| Vendedor - Reservado para saque | `VENDEDOR:{ID}:RESERVADO_SAQUE` | Uma por vendedor | Manter o valor comprometido com saques até a confirmação da transferência ou da falha definitiva. |
| Vendedor - Bloqueado | `VENDEDOR:{ID}:BLOQUEADO` | Uma por vendedor | Registrar os valores temporariamente indisponíveis para saque em decorrência de políticas de risco, retenções preventivas, disputas ou chargebacks. |
| Transportadora | `TRANSPORTADORA:{ID}` | Uma por transportadora | Registrar os valores devidos à transportadora pelos serviços de transporte contratados por meio da plataforma, permitindo o controle individualizado de seus repasses financeiros. |

```mermaid
flowchart TD
    L["Ledger Financeiro"]

    L --> PSP["Conta de Recebíveis"]
    L --> BANCO["Liquidação bancária"]
    L --> MKT["Marketplace"]
    L --> S["Por vendedor"]
    L --> T["Por transportadora"]

    S --> SL["A liberar"]
    S --> SD["Disponível"]
    S --> SR["Reservado para saque"]
    S --> SB["Bloqueado"]
    T --> TC["Frete a repassar"]

    classDef ledger fill:#334155,stroke:#64748b,color:#fff
    classDef institutional fill:#1e40af,stroke:#3b82f6,color:#fff
    classDef group fill:#475569,stroke:#64748b,color:#fff
    classDef pending fill:#b45309,stroke:#d97706,color:#fff
    classDef available fill:#15803d,stroke:#22c55e,color:#fff
    classDef reserved fill:#6d28d9,stroke:#5b21b6,color:#fff
    classDef blocked fill:#b91c1c,stroke:#ef4444,color:#fff
    classDef carrier fill:#0f766e,stroke:#14b8a6,color:#fff

    class L ledger
    class PSP,BANCO,MKT institutional
    class S,T group
    class SL pending
    class SD available
    class SR reserved
    class SB blocked
    class TC carrier
```

## Movimentação de contas

O exemplo ilustra o ciclo financeiro de um pedido, da compra ao fim da janela de chargeback. A conciliação termina até D+12 e o vendedor mantém o valor disponível durante o período ilustrado.

```mermaid
gantt
    title Ciclo financeiro do pedido
    dateFormat YYYY-MM-DD
    axisFormat %d/%m
    todayMarker off

    section Eventos
    D+0 Compra               :milestone, m1, 2026-01-01, 0d
    D+2 Pagamento confirmado :milestone, m2, 2026-01-03, 0d
    D+5 Entrega confirmada   :milestone, m3, 2026-01-06, 0d
    D+12 Limite de estorno   :milestone, m4, 2026-01-13, 0d
    D+12 Liberação de saldo  :milestone, m5, 2026-01-13, 0d
    D+180 Limite chargeback  :milestone, m6, 2026-06-30, 0d

    section Devolução por arrependimento
    7 dias                   :active, 2026-01-06, 7d

    section Estorno
    Até entrega + 7 dias     :active, 2026-01-03, 10d

    section Chargeback
    Janela de chargeback     :crit, 2026-01-01, 180d

    section Disponibilidade financeira
    Aguardando pagamento     :2026-01-01, 2d
    Saldo a liberar          :active, 2026-01-03, 10d
    Saldo disponível         :done, 2026-01-13, 168d
```

## Schemas e convenções

A proposta usa um banco com os schemas de negócio `ledger`, `payout` e `conciliacao`. As tabelas de mensageria ficam em `public`. Cada diagrama mostra as chaves estrangeiras internas ao schema. Entre schemas, a aplicação usa identificadores estáveis e valida as referências nos fluxos que as criam.

Os campos monetários usam `bigint` e armazenam centavos. Por exemplo, `valor = 8800` representa R$ 88,00. Em `ledger.parametro`, a unidade de `valor` depende da definição do parâmetro.

O dicionário de dados de cada schema fica logo após o resumo das tabelas. `PK` indica chave primária, `FK` indica chave estrangeira e `UK` indica unicidade. Quando vários atributos têm a marca `PK`, juntos formam uma chave primária composta.

As listas de domínios fechados registram os valores aceitos na proposta inicial. Os domínios com apenas um valor refletem os fluxos atuais. Códigos de retorno e tipos de evento recebidos do Gateway Financeiro seguem o contrato da integração.

## Schema do ledger

```mermaid
erDiagram
    ledger_conta {
        uuid id PK
        string codigo UK
        string tipo
        string titular_ref "Identificador opaco do MDM, quando aplicável"
        string moeda
        bigint saldo
        bigint versao
        string status
        datetime criada_em
        datetime atualizada_em
    }

    ledger_definicao_parametro {
        uuid id PK
        string codigo
        int versao
        string categoria
        string nome
        string descricao
        string tipo_valor "BOOLEANO, INTEIRO, DECIMAL, TEXTO ou OBJETO"
        json esquema_valor "Campos, tipos, unidades e limites"
        boolean permite_sobrescrita_seller
        boolean ativo
        string registrado_por_ref
        datetime registrado_em
        string motivo_alteracao
    }

    ledger_parametro {
        uuid id PK
        uuid definicao_id FK
        int versao
        string escopo "GLOBAL ou SELLER"
        string seller_ref "Identificador opaco do MDM, obrigatório no escopo SELLER"
        json valor
        string status "RASCUNHO, PUBLICADO ou ENCERRADO"
        datetime vigente_de
        datetime vigente_ate
        string motivo_alteracao
        string registrado_por_ref "Identificador do usuário ou serviço"
        datetime registrado_em
    }

    ledger_pagamento {
        uuid id PK
        string provedor_ref
        string pagamento_ref
        string pedido_ref
        string status
        string moeda
        bigint valor
        datetime confirmado_em
    }

    ledger_alocacao {
        uuid id PK
        uuid pagamento_id FK
        uuid conta_destino_id FK
        string item_ref "Referência lógica ao item do pedido, quando aplicável"
        bigint valor_bruto
        bigint valor_comissao
        bigint valor_liquido
        datetime entrega_confirmada_em
        datetime conciliada_em
        datetime elegivel_liberacao_em
        datetime liberada_em
        string status
        json parametros_aplicados
    }

    ledger_movimentacao {
        uuid id PK
        uuid pagamento_id FK "Opcional"
        uuid movimentacao_original_id FK "Opcional"
        uuid saque_ref "Referência lógica opcional a payout.saque"
        string tipo
        string chave_idempotencia UK
        string correlacao_id
        json parametros_aplicados
        datetime ocorrida_em
        datetime registrada_em
    }

    ledger_lancamento {
        uuid id PK
        uuid movimentacao_id FK
        uuid conta_id FK
        uuid alocacao_id FK "Opcional"
        bigint versao_conta
        string natureza "DEBITO ou CREDITO"
        bigint valor
    }

    ledger_pagamento ||--o{ ledger_alocacao : distribui
    ledger_pagamento o|--o{ ledger_movimentacao : origina
    ledger_movimentacao o|--o{ ledger_movimentacao : origina_ajuste
    ledger_movimentacao ||--|{ ledger_lancamento : agrupa
    ledger_alocacao o|--o{ ledger_lancamento : identifica_parcela
    ledger_conta ||--o{ ledger_alocacao : recebe
    ledger_conta ||--o{ ledger_lancamento : registra
    ledger_definicao_parametro ||--o{ ledger_parametro : configura
```

| Tabela | Descrição |
|---|---|
| `ledger.conta` | Mantém o saldo atual de cada conta, sua finalidade, moeda e versão. Identifica o titular quando a conta pertence a um participante. |
| `ledger.definicao_parametro` | Define o tipo de dado e as regras de validação de cada parâmetro financeiro. Indica se o vendedor pode ter uma configuração específica. |
| `ledger.parametro` | Guarda cada versão do valor global ou específico de um vendedor, com período de vigência, autor e motivo da alteração. |
| `ledger.pagamento` | Registra o pagamento confirmado de um pedido, identificado pelo par `(provedor_ref, pagamento_ref)`. Seu valor é a base do split. |
| `ledger.alocacao` | Registra cada parcela do split, com a conta de destino, os valores bruto e líquido, a comissão e os parâmetros aplicados. Acompanha os marcos de liberação do saldo. |
| `ledger.movimentacao` | Agrupa os lançamentos de uma operação financeira, como uma reserva de saque ou um estorno. Vincula os ajustes à movimentação original. |
| `ledger.lancamento` | Registra um débito ou crédito imutável em uma conta. O vínculo com a alocação, quando aplicável, permite apurar quanto da parcela já foi liberado ou estornado. |

<details>
<summary><strong>Dicionário de dados — ledger</strong></summary>

**`ledger.conta`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador interno da conta referenciado pelas alocações e pelos lançamentos. |
| `codigo` | `string` | UK | Identificador lógico único da conta, como `VENDEDOR:V17:DISPONIVEL`. |
| `tipo` | `string` | — | Finalidade da conta, como recebíveis, saldo a liberar ou saldo disponível. |
| `titular_ref` | `string` | — | Identificador do titular no MDM. Fica vazio nas contas globais. |
| `moeda` | `string` | — | Moeda em que a conta registra o saldo e os lançamentos, como `BRL`. |
| `saldo` | `bigint` | — | Saldo consolidado em centavos após o último lançamento registrado. |
| `versao` | `bigint` | — | Sequência incrementada a cada lançamento para ordenar o histórico e detectar gravações concorrentes. |
| `status` | `string` | — | Estado operacional da conta, usado para verificar se ela admite movimentações. |
| `criada_em` | `datetime` | — | Instante de abertura da conta. |
| `atualizada_em` | `datetime` | — | Instante da última alteração da conta. |

**`ledger.definicao_parametro`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador da versão da definição usada para validar os valores cadastrados. |
| `codigo` | `string` | — | Nome estável da regra, como `COMISSAO_TRAMO`. Junto com `versao`, identifica uma definição. |
| `versao` | `int` | — | Número da revisão das regras de validação para esse código. |
| `categoria` | `string` | — | Grupo funcional do parâmetro, como comissão ou retenção. |
| `nome` | `string` | — | Nome exibido ao usuário que configura o parâmetro. |
| `descricao` | `string` | — | Explicação da finalidade do parâmetro e de como o domínio aplica seu valor. |
| `tipo_valor` | `string` | — | Formato aceito para o valor, como `DECIMAL` para comissão ou `OBJETO` para retenção. |
| `esquema_valor` | `json` | — | Campos, tipos, unidades e limites que o serviço usa ao validar o valor. |
| `permite_sobrescrita_seller` | `boolean` | — | Indica se o parâmetro admite um valor específico por vendedor. |
| `ativo` | `boolean` | — | Indica se a definição está disponível para novas configurações. |
| `registrado_por_ref` | `string` | — | Identificador do usuário ou serviço que registrou esta versão da definição. |
| `registrado_em` | `datetime` | — | Instante de registro da versão da definição. |
| `motivo_alteracao` | `string` | — | Justificativa para criar ou revisar a definição. |

**`ledger.parametro`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador do registro que contém uma versão do valor configurado. |
| `definicao_id` | `uuid` | FK | Referência a `ledger.definicao_parametro.id` que determina o formato e a validação do valor. |
| `versao` | `int` | — | Número da revisão do valor para a definição, o escopo e, quando aplicável, o vendedor. |
| `escopo` | `string` | — | Indica se o valor é global (`GLOBAL`) ou específico de um vendedor (`SELLER`). |
| `seller_ref` | `string` | — | Identificador do vendedor no MDM. Obrigatório em `SELLER` e vazio em `GLOBAL`. |
| `valor` | `json` | — | Conteúdo da configuração na unidade da definição. Para `COMISSAO_TRAMO`, o número `12` representa 12%. |
| `status` | `string` | — | Etapa de publicação do valor, como `RASCUNHO`, `PUBLICADO` ou `ENCERRADO`. |
| `vigente_de` | `datetime` | — | Instante a partir do qual o valor publicado pode ser aplicado, inclusive. |
| `vigente_ate` | `datetime` | — | Limite final exclusivo da vigência. A partir desse instante, o valor deixa de se aplicar. |
| `motivo_alteracao` | `string` | — | Justificativa para cadastrar ou modificar o valor. |
| `registrado_por_ref` | `string` | — | Identificador do usuário ou serviço que registrou esta versão do valor. |
| `registrado_em` | `datetime` | — | Instante em que a versão do valor foi registrada, que pode anteceder o início da vigência. |

**`ledger.pagamento`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador interno que relaciona o pagamento às alocações e movimentações. |
| `provedor_ref` | `string` | — | Identificador do provedor que confirmou o pagamento. |
| `pagamento_ref` | `string` | — | Identificador do pagamento no provedor. O par com `provedor_ref` identifica a confirmação de forma única. |
| `pedido_ref` | `string` | — | Referência ao pedido de origem usada para relacionar o pagamento à entrega. |
| `status` | `string` | — | Estado do pagamento no domínio de repasse, como `CONFIRMADO`. |
| `moeda` | `string` | — | Moeda do pagamento e das parcelas do split, como `BRL`. |
| `valor` | `bigint` | — | Total confirmado pelo provedor, em centavos. A soma dos líquidos alocados deve fechar com esse total. |
| `confirmado_em` | `datetime` | — | Instante da confirmação do pagamento usado para selecionar os parâmetros do split. |

**`ledger.alocacao`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador da parcela do split que permite acompanhar liberações e estornos parciais. |
| `pagamento_id` | `uuid` | FK | Referência a `ledger.pagamento.id` que originou a parcela. |
| `conta_destino_id` | `uuid` | FK | Referência a `ledger.conta.id` que recebe o crédito inicial da parcela. |
| `item_ref` | `string` | — | Identifica a linha de pedido que originou a parcela. Permite associar a entrega e o estorno parcial ao item correto. Fica vazio nas parcelas agregadas de comissão e frete. |
| `valor_bruto` | `bigint` | — | Valor da parcela em centavos antes do desconto da comissão. |
| `valor_comissao` | `bigint` | — | Comissão da Tramo descontada da parcela, em centavos. |
| `valor_liquido` | `bigint` | — | Valor destinado ao participante após o desconto da comissão, em centavos. |
| `entrega_confirmada_em` | `datetime` | — | Instante da entrega confirmada que inicia a contagem do prazo no cenário da seção 8.1 da RFC. |
| `conciliada_em` | `datetime` | — | Instante em que a conciliação dos recursos da parcela foi confirmada. |
| `elegivel_liberacao_em` | `datetime` | — | Primeiro instante em que a parcela pode ser liberada, considerando o fim do prazo e a conciliação. |
| `liberada_em` | `datetime` | — | Instante em que o ledger concluiu a liberação do saldo da parcela. |
| `status` | `string` | — | Estado de processamento da parcela, como `LIBERADA` após a conclusão da liberação. |
| `parametros_aplicados` | `json` | — | Códigos, versões, escopos e valores usados no cálculo da parcela, preservados para auditoria. |

**`ledger.movimentacao`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador da operação financeira que agrupa os débitos e créditos correspondentes. |
| `pagamento_id` | `uuid` | FK | Referência a `ledger.pagamento.id` quando a operação decorre de um pagamento. |
| `movimentacao_original_id` | `uuid` | FK | Referência a `ledger.movimentacao.id` da operação que está sendo ajustada, estornada ou compensada. |
| `saque_ref` | `uuid` | — | Referência lógica a `payout.saque.id` em operações de reserva, liquidação ou devolução de saque. |
| `tipo` | `string` | — | Fato financeiro registrado, como `SPLIT`, `LIQUIDACAO_PSP` ou `LIBERACAO_SALDO`. |
| `chave_idempotencia` | `string` | UK | Chave única do efeito financeiro. Uma retentativa usa a mesma chave para evitar lançamentos em duplicidade. |
| `correlacao_id` | `string` | — | Identificador que permite rastrear a operação e suas mensagens entre serviços. |
| `parametros_aplicados` | `json` | — | Regras e valores utilizados no cálculo da movimentação, como o percentual e a base de uma retenção. |
| `ocorrida_em` | `datetime` | — | Instante em que ocorreu o fato financeiro na origem. |
| `registrada_em` | `datetime` | — | Instante em que o ledger gravou a movimentação. |

**`ledger.lancamento`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador do débito ou crédito individual que a conciliação pode referenciar. |
| `movimentacao_id` | `uuid` | FK | Referência a `ledger.movimentacao.id` que agrupa os lançamentos da operação. |
| `conta_id` | `uuid` | FK | Referência a `ledger.conta.id` cujo saldo é afetado pelo lançamento. |
| `alocacao_id` | `uuid` | FK | Referência a `ledger.alocacao.id` quando o lançamento corresponde a uma parcela específica do split. |
| `versao_conta` | `bigint` | — | Versão da conta após aplicar o lançamento. É única por conta e determina a ordem de reconstrução do saldo. |
| `natureza` | `string` | — | Indica se o lançamento é um débito (`DEBITO`) ou crédito (`CREDITO`). |
| `valor` | `bigint` | — | Montante positivo do lançamento em centavos. O efeito no saldo depende da natureza do lançamento e do tipo de conta. |

**Domínios fechados**

| Atributo | Valores permitidos |
|---|---|
| `ledger.conta.tipo` | `RECEBIVEIS_PSP`, `LIQUIDACAO_BANCARIA`, `MARKETPLACE`, `A_LIBERAR`, `DISPONIVEL`, `RESERVADO_SAQUE`, `BLOQUEADO`, `TRANSPORTADORA` |
| `ledger.conta.status` | `ATIVA`, `INATIVA` |
| `ledger.definicao_parametro.tipo_valor` | `BOOLEANO`, `INTEIRO`, `DECIMAL`, `TEXTO`, `OBJETO` |
| `ledger.parametro.escopo` | `GLOBAL`, `SELLER` |
| `ledger.parametro.status` | `RASCUNHO`, `PUBLICADO`, `ENCERRADO` |
| `ledger.pagamento.status` | `CONFIRMADO` |
| `ledger.alocacao.status` | `A_LIBERAR`, `LIBERADA`, `ESTORNADA` |
| `ledger.movimentacao.tipo` | `SPLIT`, `LIQUIDACAO_PSP`, `LIBERACAO_SALDO`, `RESERVA_SAQUE`, `LIQUIDACAO_SAQUE`, `DEVOLUCAO_RESERVA`, `RETENCAO`, `DESBLOQUEIO`, `ESTORNO`, `CHARGEBACK`, `AJUSTE_CONCILIACAO` |
| `ledger.lancamento.natureza` | `DEBITO`, `CREDITO` |

</details>

O código identifica a conta conforme a tabela de contas deste anexo. O ledger garante uma conta por titular, finalidade e moeda para os participantes e uma por finalidade e moeda para as contas globais. Cada conta bancária da plataforma tem sua própria conta de liquidação. A versão avança a cada lançamento, com unicidade de `(conta_id, versao_conta)`. Essa sequência permite reconstruir o saldo e detectar atualizações concorrentes.

## Schema de payout

```mermaid
erDiagram
    payout_configuracao_pix {
        uuid id PK
        string seller_ref "Identificador opaco do MDM"
        string destino_ref "Referência mantida pelo Gateway Financeiro"
        datetime ativa_desde
        datetime inativa_desde
    }

    payout_saque {
        uuid id PK
        uuid conta_disponivel_ref "Referência lógica a ledger.conta"
        uuid movimentacao_reserva_ref UK "Referência lógica a ledger.movimentacao"
        uuid configuracao_pix_id FK
        bigint valor
        string chave_idempotencia UK
        string status_agendamento
        string agendamento_ref
        string codigo_falha_agendamento
        string status_transferencia
        string transferencia_ref
        datetime solicitado_em
    }

    payout_evento_saque {
        uuid id PK
        uuid saque_id FK
        string evento_ref UK
        string tipo
        string codigo_retorno
        datetime ocorrido_em
        datetime registrado_em
    }

    payout_configuracao_pix ||--o{ payout_saque : define_destino
    payout_saque ||--o{ payout_evento_saque : registra
```

| Tabela | Descrição |
|---|---|
| `payout.configuracao_pix` | Associa o vendedor à referência do destino Pix mantida pelo Gateway Financeiro e delimita o período em que a configuração esteve ativa. |
| `payout.saque` | Registra cada solicitação de saque, o valor, a configuração Pix utilizada e a reserva no ledger. Mantém os estados atuais do agendamento e da transferência. |
| `payout.evento_saque` | Registra uma única vez cada retorno do Gateway Financeiro. Preserva as datas de ocorrência e de registro para identificar retornos tardios, inclusive após o encerramento do saque. |

<details>
<summary><strong>Dicionário de dados — payout</strong></summary>

**`payout.configuracao_pix`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador da configuração usada pelos saques solicitados durante sua vigência. |
| `seller_ref` | `string` | — | Identificador no MDM do vendedor a quem pertence o destino Pix. |
| `destino_ref` | `string` | — | Referência ao destino Pix mantido pelo Gateway Financeiro. |
| `ativa_desde` | `datetime` | — | Instante a partir do qual o destino pode ser usado em novos saques. |
| `inativa_desde` | `datetime` | — | Instante em que o destino deixa de aceitar novos saques. Fica vazio enquanto a configuração estiver ativa. |

**`payout.saque`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador do saque enviado ao Gateway Financeiro para deduplicar a solicitação. |
| `conta_disponivel_ref` | `uuid` | — | Referência lógica a `ledger.conta.id` da conta disponível do vendedor que financia o saque. |
| `movimentacao_reserva_ref` | `uuid` | UK | Referência lógica única a `ledger.movimentacao.id` da reserva feita para este saque. |
| `configuracao_pix_id` | `uuid` | FK | Referência a `payout.configuracao_pix.id` do destino vigente no momento da solicitação. |
| `valor` | `bigint` | — | Valor positivo solicitado em centavos, limitado ao saldo disponível no momento da reserva. |
| `chave_idempotencia` | `string` | UK | Chave única que relaciona as retentativas à solicitação original de saque. |
| `status_agendamento` | `string` | — | Estado atual do agendamento pelo gateway, como pendente, confirmado ou recusado. |
| `agendamento_ref` | `string` | — | Identificador atribuído pelo gateway ao agendamento, quando disponível. |
| `codigo_falha_agendamento` | `string` | — | Código que o gateway retorna para indicar a causa de uma falha de agendamento. |
| `status_transferencia` | `string` | — | Estado da transferência financeira que orienta a manutenção, liquidação ou devolução da reserva. |
| `transferencia_ref` | `string` | — | Identificador externo da transferência Pix para consulta e conciliação. |
| `solicitado_em` | `datetime` | — | Instante da solicitação de saque pelo vendedor. |

**`payout.evento_saque`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador interno do registro no histórico do saque. |
| `saque_id` | `uuid` | FK | Referência a `payout.saque.id` da solicitação que recebeu o retorno. |
| `evento_ref` | `string` | UK | Identificador único do evento no gateway usado para reconhecer reenvios. |
| `tipo` | `string` | — | Evento comunicado pelo gateway, como a confirmação do agendamento ou a rejeição da transferência. |
| `codigo_retorno` | `string` | — | Código do resultado comunicado pelo gateway nesse evento. |
| `ocorrido_em` | `datetime` | — | Instante em que o evento ocorreu no gateway. |
| `registrado_em` | `datetime` | — | Instante em que o serviço gravou o retorno no histórico. |

**Domínios fechados**

| Atributo | Valores permitidos |
|---|---|
| `payout.saque.status_agendamento` | `PENDENTE`, `CONFIRMADO`, `RECUSADO`, `DESCONHECIDO` |
| `payout.saque.status_transferencia` | `PENDENTE`, `CONFIRMADA`, `REJEITADA`, `DESCONHECIDA` |

</details>

## Schema de conciliação

```mermaid
erDiagram
    conciliacao_execucao {
        uuid id PK
        date data_referencia
        string fonte "PSP ou BANCO"
        string status
        datetime iniciada_em
    }

    conciliacao_item {
        uuid id PK
        uuid execucao_id FK
        string registro_externo_ref "Opcional"
        bigint valor_externo "Opcional"
        string resultado
    }

    conciliacao_item_lancamento {
        uuid item_id PK, FK
        uuid lancamento_ref PK "Referência lógica a ledger.lancamento"
    }

    conciliacao_divergencia {
        uuid id PK
        uuid item_id FK
        string tipo
        bigint diferenca
        string status
        string responsavel_ref
        string motivo_resolucao
        uuid movimentacao_ajuste_ref "Referência lógica opcional ao ledger"
        datetime identificada_em
        datetime resolvida_em
    }

    conciliacao_execucao ||--o{ conciliacao_item : verifica
    conciliacao_item ||--o{ conciliacao_item_lancamento : associa
    conciliacao_item ||--o{ conciliacao_divergencia : evidencia
```

| Tabela | Descrição |
|---|---|
| `conciliacao.execucao` | Identifica cada execução da conciliação pela fonte consultada (PSP ou banco), pela data de referência e pelo instante de início. Acompanha o estado do processamento. |
| `conciliacao.item` | Registra o resultado de cada comparação entre os dados externos e o ledger, inclusive quando falta um dos registros. |
| `conciliacao.item_lancamento` | Vincula um item aos lançamentos do ledger usados na comparação. Permite conferir um único registro externo contra vários lançamentos internos. |
| `conciliacao.divergencia` | Acompanha uma diferença desde a identificação até a resolução. Registra o tipo, o valor da diferença, o responsável, a justificativa e a referência ao ajuste financeiro, quando houver. |

<details>
<summary><strong>Dicionário de dados — conciliação</strong></summary>

**`conciliacao.execucao`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador da execução que reúne os itens de uma comparação. |
| `data_referencia` | `date` | — | Dia dos registros financeiros conferidos, que pode anteceder a execução. |
| `fonte` | `string` | — | Origem dos registros externos comparados com o ledger, `PSP` ou `BANCO`. |
| `status` | `string` | — | Etapa do processamento da execução, como `EM_EXECUCAO` ou `CONCLUIDA`. |
| `iniciada_em` | `datetime` | — | Instante em que o serviço iniciou a comparação. |

**`conciliacao.item`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador de uma comparação individual dentro da execução. |
| `execucao_id` | `uuid` | FK | Referência a `conciliacao.execucao.id` que determina a fonte e a data de referência. |
| `registro_externo_ref` | `string` | — | Identificador do registro no PSP ou banco. Fica vazio quando o registro externo está ausente. |
| `valor_externo` | `bigint` | — | Montante em centavos informado pela fonte. Um campo vazio indica ausência de valor externo e difere de zero. |
| `resultado` | `string` | — | Resultado da comparação dos registros, como `CONCILIADO` quando os dados conferem. |

**`conciliacao.item_lancamento`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `item_id` | `uuid` | PK, FK | Referência a `conciliacao.item.id` da comparação que considera o lançamento. |
| `lancamento_ref` | `uuid` | PK | Referência lógica a `ledger.lancamento.id`. O par com `item_id` evita vincular o mesmo lançamento duas vezes ao item. |

**`conciliacao.divergencia`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador da ocorrência acompanhada pela controladoria. |
| `item_id` | `uuid` | FK | Referência a `conciliacao.item.id` da comparação que identificou o problema. |
| `tipo` | `string` | — | Classificação do problema, como duplicidade, registro ausente, diferença de valor ou liquidação pendente. |
| `diferenca` | `bigint` | — | Diferença monetária apurada entre a fonte externa e os lançamentos internos, em centavos. |
| `status` | `string` | — | Situação da análise, desde a abertura da divergência até sua resolução. |
| `responsavel_ref` | `string` | — | Identificador do responsável pelo tratamento da divergência. |
| `motivo_resolucao` | `string` | — | Justificativa da decisão tomada para encerrar a divergência. |
| `movimentacao_ajuste_ref` | `uuid` | — | Referência lógica a `ledger.movimentacao.id` quando a resolução exigiu um ajuste financeiro. |
| `identificada_em` | `datetime` | — | Instante em que o serviço detectou a divergência. |
| `resolvida_em` | `datetime` | — | Instante do encerramento da análise. Fica vazio enquanto a divergência estiver em aberto. |

**Domínios fechados**

| Atributo | Valores permitidos |
|---|---|
| `conciliacao.execucao.fonte` | `PSP`, `BANCO` |
| `conciliacao.execucao.status` | `EM_EXECUCAO`, `CONCLUIDA`, `FALHOU` |
| `conciliacao.item.resultado` | `CONCILIADO`, `DIVERGENTE` |
| `conciliacao.divergencia.tipo` | `REGISTRO_AUSENTE`, `DUPLICIDADE`, `DIFERENCA_VALOR`, `LIQUIDACAO_PENDENTE` |
| `conciliacao.divergencia.status` | `ABERTA`, `EM_ANALISE`, `RESOLVIDA` |

</details>

## Mensageria compartilhada

```mermaid
erDiagram
    public_outbox {
        uuid id PK
        string schema_origem
        string tipo_mensagem
        int versao_mensagem
        string correlacao_id
        string tipo_origem
        uuid origem_id "Referência lógica ao registro de origem"
        json payload
        datetime criada_em
        datetime publicada_em
        int tentativas
        datetime proxima_tentativa_em
        string ultimo_erro
        datetime processamento_ate
        uuid token_processamento
    }

    public_inbox {
        string consumidor PK
        string origem PK
        string mensagem_ref PK
        datetime processada_em
    }
```

| Tabela | Descrição |
|---|---|
| `public.outbox` | Armazena as mensagens geradas pelos três schemas de negócio e controla as tentativas de publicação. O identificador de cada mensagem permanece estável nos reenvios. |
| `public.inbox` | Registra as mensagens processadas por consumidor, origem e identificador. Essa chave permite que consumidores distintos processem o mesmo evento uma vez cada, inclusive quando ele vem do Gateway Financeiro. |

<details>
<summary><strong>Dicionário de dados — mensageria compartilhada</strong></summary>

**`public.outbox`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `id` | `uuid` | PK | Identificador da mensagem preservado em todas as tentativas de publicação. |
| `schema_origem` | `string` | — | Schema que gerou a mensagem, como `ledger`, `payout` ou `conciliacao`. |
| `tipo_mensagem` | `string` | — | Nome do evento ou da solicitação que o publicador encaminha à fila correspondente. |
| `versao_mensagem` | `int` | — | Versão do contrato que o consumidor usa para interpretar o conteúdo. |
| `correlacao_id` | `string` | — | Identificador que relaciona a mensagem à operação e aos demais eventos do fluxo. |
| `tipo_origem` | `string` | — | Tipo do registro que gerou a mensagem, como uma movimentação ou um saque. |
| `origem_id` | `uuid` | — | Identificador lógico do registro de origem, interpretado em conjunto com `schema_origem` e `tipo_origem`. |
| `payload` | `json` | — | Dados da operação enviados ao consumidor conforme a versão do contrato. |
| `criada_em` | `datetime` | — | Instante em que a mensagem foi gravada junto com a operação de negócio. |
| `publicada_em` | `datetime` | — | Instante em que o publicador registrou a confirmação da fila. Fica vazio enquanto a publicação estiver pendente. |
| `tentativas` | `int` | — | Quantidade de tentativas de publicação iniciadas, incluindo os reenvios. |
| `proxima_tentativa_em` | `datetime` | — | Primeiro instante permitido para uma nova tentativa após uma falha. |
| `ultimo_erro` | `string` | — | Descrição da falha mais recente de publicação para diagnóstico. |
| `processamento_ate` | `datetime` | — | Instante em que expira a reserva temporária da mensagem pelo publicador. |
| `token_processamento` | `uuid` | — | Identificador da reserva atual usado para verificar se o publicador ainda pode confirmar o envio. |

**`public.inbox`**

| Atributo | Tipo | Chave | Descrição |
|---|---|---|---|
| `consumidor` | `string` | PK | Serviço ou rotina que aplicou o efeito da mensagem. Cada consumidor mantém seu próprio registro. |
| `origem` | `string` | PK | Sistema ou serviço que emitiu a mensagem. Distingue identificadores iguais vindos de fontes diferentes. |
| `mensagem_ref` | `string` | PK | Identificador estável da mensagem na origem. Forma a chave de deduplicação com `consumidor` e `origem`. |
| `processada_em` | `datetime` | — | Instante em que o consumidor registrou o processamento na mesma transação do efeito de negócio. |

**Domínios fechados**

| Atributo | Valores permitidos |
|---|---|
| `public.outbox.schema_origem` | `ledger`, `payout`, `conciliacao` |

</details>

## Identificadores e configuração Pix

As referências ao MDM são identificadores opacos, sem chave estrangeira local e sem cópia dos cadastros de pessoas físicas ou jurídicas. O payout usa uma referência ao destino Pix mantido pelo Gateway Financeiro. Cada saque registra a configuração vigente no momento da solicitação. Uma troca de destino gera uma nova configuração, preservando a referência usada pelos saques anteriores.

## Parâmetros financeiros

O catálogo `ledger.definicao_parametro` agrupa os parâmetros por categoria. Cada par `(codigo, versao)` identifica uma definição com tipo de dado, campos, unidades, limites e permissão de sobrescrita por vendedor. Alterações na estrutura ou nas regras de validação geram uma nova versão. As definições anteriores permanecem disponíveis para auditoria.

A tabela `ledger.parametro` registra cada versão do valor, vinculada à definição usada na validação. A versão é única por definição, escopo e vendedor, quando aplicável. O sistema guarda o autor, a data e o motivo da alteração. Uma interface administrativa poderá usar o catálogo para montar formulários e permitir que usuários autorizados cadastrem definições e publiquem valores. O serviço valida os dados antes da publicação. Cada código precisa de um fluxo de negócio que interprete seu valor.

Para selecionar o valor aplicável, o serviço considera o instante da operação e o código do parâmetro.

1. O escopo `GLOBAL` exige `seller_ref` vazio. O escopo `SELLER` exige o identificador do vendedor e a permissão de sobrescrita na definição.
2. A vigência inclui o início e exclui o fim. O banco impede a sobreposição de intervalos publicados para o mesmo código, escopo e vendedor, inclusive entre versões da definição. Rascunhos ficam fora da seleção.
3. O valor vigente do vendedor substitui o valor global por completo. Na ausência de sobrescrita vigente, aplica-se o global.
4. A alocação ou a movimentação guarda em `parametros_aplicados` o código, as versões da definição e do valor, o escopo e o valor utilizado. Reprocessamentos usam esse registro para reproduzir o cálculo original.

| Código | Tipo | Exemplo de valor | Aplicação |
|---|---|---|---|
| `COMISSAO_TRAMO` | Decimal | `12` | Comissão vigente sobre os itens de cada vendedor. O modelo admite exceções por vendedor mediante autorização comercial. |
| `RETENCAO_SALDO` | Objeto | `{"percentual": 10, "tempo_plataforma_menor_que_dias": 90, "duracao_dias": 30}` | Proposta para parceiros com menos de 90 dias na plataforma. Bloquear por 30 dias 10% de cada nova liberação, conforme a seção 8.1 da RFC. |

A movimentação de retenção guarda em `parametros_aplicados` a base, o percentual, a duração e o vencimento calculado. O desbloqueio referencia a movimentação original e considera as compensações já registradas.

A retenção movimenta recursos de **Disponível** para **Bloqueado**. Cada execução identifica a regra aplicada e a base de cálculo para distinguir o valor retido por essa política de bloqueios por disputas ou chargebacks. A reserva de saque tem finalidade própria e usa a conta **Reservado para saque**.

## Integridade dos registros

- **Split.** Os valores são inteiros em centavos. Para cada vendedor, o líquido corresponde ao bruto menos a comissão. A soma dos valores líquidos destinados aos vendedores, às transportadoras e ao marketplace deve fechar com o total confirmado. A comissão entra uma única vez nessa soma, como receita do marketplace.
- **Lançamentos.** Cada movimentação reúne pelo menos dois lançamentos de valor positivo na mesma moeda. A soma dos débitos deve igualar a dos créditos. O ledger grava os lançamentos e atualiza os saldos na mesma transação. Correções geram movimentações compensatórias vinculadas à original. O histórico de lançamentos é imutável.
- **Saque.** A conta disponível e a configuração Pix pertencem ao mesmo vendedor. Cada saque aceito tem uma reserva exclusiva e um único desfecho financeiro, que pode ser a liquidação ou a devolução da reserva.
- **Conciliação.** Um item pode vincular vários lançamentos ao mesmo registro externo. A ausência de um dos lados caracteriza uma divergência que precisa de análise.

## Dependências para uma futura separação em bancos

O ledger mantém as contas e os lançamentos na mesma transação. A separação física exige definir como coordenar a reserva no ledger com a criação do saque em payout e como cada banco gravará suas mensagens de saída e seus registros de consumo junto com a operação de negócio.

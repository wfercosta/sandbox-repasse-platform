# Repasse 2.0 — Tramo

Proposta para registrar o split na confirmação do pagamento, liberar o saldo por parcela e oferecer saque Pix sob demanda. O lançamento proposto começa com um grupo de vendedores e preserva a TED para os pedidos sob responsabilidade do Caixa.

## Documentos para avaliação

| Documento | Questão tratada |
|---|---|
| [Resumo executivo](docs/06_executive/one-pager.md) | Qual compromisso assumir com os vendedores e quais decisões cabem a Produto e Finanças? |
| [RFC 0001](docs/01_rfc/0001-repasse-2.md) | Como funcionam os fluxos financeiros, a arquitetura e a operação? |
| [Entrega e migração](docs/03_delivery/plano-entrega-migracao.md) | Como ativar o Pix antes da Black Friday e interromper a expansão com segurança? |
| [ADR 0001](docs/02_adr/0001-consistencia-e-publicacao.md) | Como evitar efeitos financeiros duplicados? |
| [ADR 0002](docs/02_adr/0002-escopo-black-friday.md) | Quem entra no primeiro lançamento e sob quais condições? |
| [ADR 0003](docs/02_adr/0003-arquitetura-e-mensageria.md) | Por que três componentes, Aurora e SNS/SQS? |
| [Revisão do INC-2291](docs/04_incidents/revisao-inc-2291.md) | Como as duplicidades ocorreram e quais ações evitam recorrência? |
| [Uso de IA](docs/uso-de-ia.md) | Onde houve assistência e quais propostas foram corrigidas? |

## Anexos técnicos

- [Modelo de dados e dicionários](docs/01_rfc/modelo-de-dados.md)
- [Exemplo de split e liberação do saldo](docs/01_rfc/0001-repasse-2.md#81-confirmação-de-pagamento-e-split)
- [Capacidade, metas e plano de medição](docs/05_platform/capacidade-e-dimensionamento.md)
- [Fluxos do Caixa](docs/04_incidents/fluxos-caixa.md)
- [Contexto](docs/01_rfc/diagrama-C4%20-%20N1.drawio.png), [contêineres](docs/01_rfc/diagrama-C4%20-%20N2.drawio.png) e [diagramas editáveis](docs/01_rfc/diagrama.drawio)

## Exercício de código

O motor em Go recebe a confirmação do pedido 8812 duas vezes, registra o split uma vez, libera os valores e processa um saque Pix de R$ 20,00. O Compose inicia PostgreSQL, Floci (SNS e SQS), Grafana LGTM, o Serviço de Contas e Movimentações e o simulador das integrações. O ambiente usa credenciais fictícias e um PSP simulado. Dispensa conta AWS e token de licença.

### Matriz de rastreabilidade do exercício

Esta matriz liga os requisitos funcionais do case à decisão arquitetural, à cobertura local e à evidência verificável. A RFC define o desenho-alvo; a coluna de cobertura explicita o recorte do protótipo.

| Critério do case | Direção da RFC | Cobertura do protótipo | Evidência |
|---|---|---|---|
| RF1 · Split na confirmação | Registrar comissão, frete e líquido de cada vendedor no ledger, com idempotência. | Implementado com rateio em centavos, comissão vigente e identidade do pagamento. | `TestTraceableSplit`, `TestProviderPaymentIdentity`, `TestVersionedCommission`; `app/internal/postgres/split.go`. |
| RF2 · Saldos a liberar, disponíveis e bloqueados | Separar estados financeiros e derivar posição dos lançamentos. | A liberar e disponível são atualizados e consultáveis; bloqueio por retenção ainda não está implementado. | `TestPositionAndStatement`; `app/internal/postgres/position.go`. |
| RF3 · Saque Pix | Reservar saldo antes do envio; tratar agendamento e transferência como etapas separadas e preservar a reserva em resultado incerto. | Reserva, outbox, configuração de destino por referência opaca e estados de agendamento/transferência simulados. | `TestPixStages`, `TestPixDestination`, `TestComponent`; `app/internal/postgres/pix.go`. |
| RF4 · Estornos e chargebacks | Reverter itens com referência à movimentação original e impedir reversão acima do valor disponível. | Estorno de itens completos e frete implementado; chargeback e recuperação de saldo já sacado permanecem fora do protótipo. | `TestRefundItems`; `app/internal/postgres/refund.go`. |
| RF5 · Extrato por vendedor | Exibir posição e histórico financeiro auditável. | Consulta interna de posição e extrato paginado implementada. | `TestPositionAndStatement`; `app/internal/postgres/position.go`. |
| RF6 · Conciliação diária | Comparar PSP e banco, registrar divergências e condicionar a liberação. | Conciliação é representada como marco de elegibilidade em fixtures; ingestão de extratos e gestão de divergências não foram implementadas. | `TestAllocationRelease`; `app/internal/postgres/release.go`; schema futuro descrito no modelo de dados. |
| Consistência e auditoria | Double-entry, inbox/outbox transacionais e idempotência sob reentrega e concorrência. | Implementado no PostgreSQL com restrições e chaves de idempotência. | `TestAtomicOutboxAndInbox`, `TestConcurrentLedger`, `TestRedeliveryAndDeadLetter`. |
| Operação e observabilidade | Propagar correlação e acompanhar processamento e falhas. | Compose local com health checks, OpenTelemetry e LGTM provisionado. | `make test-compose`; dashboard e trace indicados abaixo. |

O escopo do código é deliberadamente menor que o desenho completo da RFC. Esta tabela registra as diferenças para facilitar a avaliação e evitar que cobertura simulada seja confundida com integração de produção.

### Executar e inspecionar

#### Pré-requisitos

O ambiente interativo foi validado em Linux com Podman rootless 5.7.0 e `podman-compose` 1.5.0. Confira se os comandos estão disponíveis:

```sh
podman --version
podman compose version
```

Se houver mais de um provedor Compose instalado, selecione o `podman-compose`:

```sh
export PODMAN_COMPOSE_PROVIDER=podman-compose
```

As variáveis têm valores padrão em [.env.example](.env.example). Para trocar a porta do Grafana, crie `.env` na raiz e ajuste `GRAFANA_PORT`:

```sh
cp .env.example .env
```

#### Subir e conferir o ambiente

**O ambiente completo inicia com um único comando.** Na raiz do repositório, execute:

```sh
podman compose up -d --build
```

Esse comando constrói as imagens quando necessário e aguarda as verificações de saúde de PostgreSQL, Floci e LGTM. Em seguida, inicia a aplicação (que aplica as migrações) e o simulador (que provisiona SNS, SQS, políticas e assinaturas). Quando a aplicação está pronta e o simulador iniciou, o serviço `demo` publica o cenário `success` e confere o resultado no banco. Na primeira execução, o Podman pode baixar as imagens. Acompanhe a demonstração com:

```sh
podman compose logs -f demo
```

O contêiner `demo` imprime `OK`, saldos em centavos e `trace_id`, e termina com código 0. Os demais serviços continuam ativos. Confira a saída e os serviços:

```sh
podman compose logs demo
podman compose ps
```

Abra o [painel Repasse 2.0](http://127.0.0.1:3000/d/repasse/repasse-2-0). Em **Explore**, selecione Tempo e pesquise o `trace_id` exibido pelo `demo`. Os sinais podem levar alguns segundos para aparecer. Apenas o Grafana publica uma porta no host.

As consultas automatizadas e os passos para inspecionar métricas, logs e traces estão em [Evidências locais de observabilidade](docs/05_platform/evidencias-observabilidade.md). O alvo `make test-compose` valida os três sinais contra o mesmo `trace_id` em uma stack isolada.

Use estes comandos para consultar as sondas do processo e acompanhar os logs dos serviços:

```sh
podman compose exec -T app /repasse live
podman compose exec -T app /repasse ready
podman compose logs -f app simulator
```

As sondas consultam o HTTP de gestão em loopback dentro do contêiner. A prontidão verifica PostgreSQL e as filas de entrada. No Grafana, filtre logs Loki por `{service_name="repasse"}` e pelo `trace_id`. O hash da referência do evento correlaciona reentregas sem expor identificadores de negócio. Em Prometheus, use `repasse_operations_total`, `repasse_outbox_pending`, `repasse_oldest_outbox_seconds` e `repasse_dependency_up` para acompanhar processamento, publicação e dependências.

O pedido de R$ 223,47 gera R$ 24,00 de comissão, R$ 23,47 para a transportadora e R$ 52,71 e R$ 123,29 para A e B. A simulação avança o relógio até sete dias após a entrega, com a conciliação confirmada. O saque de A segue pela outbox, passa pela fila do gateway e retorna por SNS e SQS.

| Cenário | Resultado | Disponível de A | Disponível de B | Reservado ao final |
|---|---|---:|---:|---:|
| `./scripts/demo.sh success` | Pix confirmado | R$ 32,71 | R$ 123,29 | R$ 0,00 |
| `./scripts/demo.sh timeout` | Resposta perdida e confirmação por consulta à chave original | R$ 32,71 | R$ 123,29 | R$ 0,00 |
| `./scripts/demo.sh failure` | Recusa e devolução da reserva | R$ 52,71 | R$ 123,29 | R$ 0,00 |

Os comandos `./scripts/demo.sh` executam cenários adicionais na stack já iniciada. Cada cenário tem identificadores próprios e fixos. Repetir o comando confere o resultado já gravado e exercita a deduplicação. Para ver o extrato de A no cenário de sucesso, execute

```sh
podman compose exec -T postgres psql -U repasse -d repasse -c \
  "SELECT m.chave_idempotencia, c.codigo, l.natureza, l.valor, l.versao_conta
   FROM ledger.lancamento l JOIN ledger.movimentacao m ON m.id=l.movimentacao_id
   JOIN ledger.conta c ON c.id=l.conta_id WHERE c.codigo LIKE 'VENDEDOR:A-success:%'
   ORDER BY c.codigo, l.versao_conta"
```

A aplicação aplica as [migrações Goose](app/migrations/) ao iniciar. Com o banco ativo, `./scripts/migrate.sh status` exibe a versão e `./scripts/migrate.sh up` aplica versões pendentes da imagem. Após editar SQL ou Go com a stack ativa, use os comandos abaixo para substituir os dois contêineres que usam o binário.

```sh
podman compose build app simulator
podman compose up -d --no-deps --force-recreate app simulator demo
```

Para encerrar a sessão preservando o banco, use:

```sh
podman compose down
```

Para apagar também os dados do banco e recomeçar do zero, use `podman compose down -v`. Esse comando remove o volume PostgreSQL desta sessão.

### Validar tudo em ambiente isolado

Subir a demonstração não exige Go instalado no host. Para executar as suítes, instale Go 1.27.4 e Python 3. As suítes de integração, componente e corrida usam Testcontainers pelo socket rootless do Podman; ative-o antes:

```sh
systemctl --user start podman.socket
./scripts/check.sh unit
./scripts/check.sh integration
./scripts/check.sh component
```

`unit` requer apenas Go. `integration` e `component` criam dependências efêmeras com Testcontainers. Para executar todas as verificações, incluindo `go vet`, testes com `-race` e uma stack Compose isolada com demonstração e verificação de métricas, logs e traces, use `./scripts/check.sh` ou `make ci`. A stack de validação usa um projeto e um volume temporários, removidos ao final; a stack interativa iniciada acima permanece separada.

### Comandos Make e GitHub Actions

Com GNU Make, execute `make ci` para validar formatação, dependências, código Go, build, os três níveis de teste, detector de corrida e a subida de um projeto Compose temporário. Os relatórios JSON, perfis de cobertura e logs ficam em `artifacts/`.

| Comando | Resultado |
|---|---|
| `make fmt`, `make fmt-check`, `make lint` | Formata, valida a formatação e executa análise estática. |
| `make build` | Gera `bin/repasse`. |
| `make test-unit`, `make test-integration`, `make test-component` | Executa cada nível separadamente. `make test` executa os três. |
| `make test-race`, `make test-compose` | Executa o detector de corrida e valida a imagem, o readiness e a telemetria em Compose isolado. |
| `make up`, `make logs`, `make down` | Inicia, inspeciona e encerra a sessão local com o banco preservado. |
| `make clean` | Encerra a sessão local e remove o volume de dados descartável do projeto. |

O workflow genérico **Feature branch validation** executa em pushes para `feature/**`, em pull requests para `develop` e manualmente pela aba Actions. Cada execução valida o SHA que a iniciou. Novos pushes na mesma branch cancelam a execução anterior. Os jobs Go, integração e componente usam os mesmos alvos Make, a versão do Go declarada no módulo e o Podman em Ubuntu 24.04 para os testes com infraestrutura. Logs e relatórios são publicados como artefatos por suíte e SHA. [Workflow](.github/workflows/feature-validation.yml) · [Registro de implementação](implementation-log.md)

| Comando parcial | O que verifica |
|---|---|
| `./scripts/check.sh unit` | Rateio, conservação, arredondamento, prazos e validação de endpoints. Requer apenas Go. |
| `./scripts/check.sh integration` | Migrações repetidas, pagamento duplicado, saques concorrentes, desfechos conflitantes, recuperação da outbox, reentrega e fila de mensagens mortas. |
| `./scripts/check.sh component` | Publicação e consumo reais no Floci, saldos e partidas dobradas no PostgreSQL para os três cenários. |

### Limites da base local

O contêiner `app` consome as filas de entrada, grava os efeitos financeiros e registra as mensagens na outbox. O contêiner `simulator` provisiona a mensageria local, publica a outbox e devolve respostas do PSP fictício. O usuário PostgreSQL do serviço pode inserir na outbox. A permissão de confirmar publicação pertence ao usuário do simulador. As decisões do PSP fictício ficam no schema `fixture`.

Para conferir a publicação no cenário de demonstração, consulte os identificadores e os metadados da outbox.

```sh
podman compose exec -T postgres psql -U repasse -d repasse -c \
  "SELECT id, schema_origem, origem_id, tipo_mensagem, correlacao_id, criada_em, publicada_em, tentativas
   FROM public.outbox ORDER BY criada_em"
```

O exercício usa os tópicos `payments` e `results` com filas homônimas. O comando de agendamento segue pela fila `gateway-financeiro-cmd-agendar-transferencia-pix`, nome definido no C4. Cada fila tem uma DLQ de teste com sufixo `-dlq`. Os JSONs do pacote `fixture` compõem a demonstração. [Registro de implementação](implementation-log.md)

A demonstração publica no tópico `payments` uma confirmação como a abaixo. Os valores estão em centavos. Cada modo do script de demonstração usa seu próprio identificador.

```json
{
  "Kind": "split",
  "ID": "8812-success",
  "Payment": {
    "ID": "8812-success",
    "Items": [
      {"ID": "1", "Seller": "A-success", "Amount": 5990},
      {"ID": "2", "Seller": "B-success", "Amount": 14010}
    ],
    "Freight": 2347,
    "Total": 22347
  }
}
```

O SQL do exercício cobre parte do modelo da RFC. O catálogo versionado começa com comissão global de 12%. Quando há data de confirmação, o split usa o parâmetro publicado e vigente, com precedência para o vendedor. A parcela guarda a regra aplicada. A fixture histórica usa a versão global inicial.

A liberação grava os marcos e os lançamentos por parcela. A demonstração entrega os dois marcos em uma mensagem local, enquanto os testes de integração também os processam separadamente. O núcleo de estorno usa os valores originais dos itens completos e do frete quando solicitado. As interfaces externas de autorização e eventos, a política de retenção e a recuperação de chargebacks ficam condicionadas às definições em revisão. O retorno confirmado da fixture representa a liquidação final do Pix. O schema `conciliacao` está reservado para a integração futura. [Modelo de dados](docs/01_rfc/modelo-de-dados.md)

Os próximos passos incluem a liberação por parcela, parâmetros por vendedor, conciliação de extratos e a separação entre agendamento e liquidação no gateway real. Consulte o [plano de execução](docs/05_platform/plano-execucao-local.md) e os [padrões de desenvolvimento](AGENTS.md).

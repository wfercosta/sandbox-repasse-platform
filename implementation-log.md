# Implementação do Serviço de Contas e Movimentações

O objetivo está em `GOAL.md`. A implementação parte de `99acbe0` na branch `feature/rfc-repasse-2`. O ponto de partida é uma demonstração local com schema reduzido. O serviço, o publicador e o simulador ainda dividem o processo da aplicação nessa versão.

## Plano incremental

| Checkpoint | Requisitos e fontes | Dependências | Critério de aceitação |
|---|---|---|---|
| 1. Validação reproduzível | GOAL §§ 7, 9, 11–14. Guia do repositório e plano local. | Go, Podman rootless, provedor Compose, imagens fixadas e runner Linux. | Os mesmos comandos verificam formatação, análise estática, compilação, unidade, integração, componente e race. O projeto Compose descartável comprova readiness e os três sinais OTLP. A CI publica relatórios associados ao SHA. |
| 2. Fronteiras de execução | RFC § 6 e ADRs 0001 e 0003. | Base de validação. | O binário do serviço consome eventos e grava a outbox. A publicação e o PSP simulados executam em processo de fixture. Reentregas e retomada de leases preservam os efeitos confirmados. |
| 2a. Observabilidade e saúde | GOAL § 8, RFC § 10 e indicadores operacionais. | Separação de processos. | Provas de vida e prontidão do processo real. Instrumentação de consumo, transação, dependências e outbox. Consulta a logs, métricas e traces correlacionados em Compose. |
| 3. Persistência e split | RFC §§ 5, 7, 8.1 e 9. Modelo do ledger e mensageria. | A migração preserva os dados de teste existentes ou diagnostica registros legados sem os alterar. O adaptador de entrada depende do contrato de pagamento. | Pagamento único por provedor e referência. Alocações por item com valores e parâmetros preservados. Lançamentos rastreáveis e balanceados, versão da conta, inbox e outbox na mesma transação. |
| 4. Marcos e disponibilização | RFC §§ 8.1, 8.4 e 9. Modelo de alocação e parâmetros. | Checkpoint 3, contratos de entrega e conciliação, confirmação da política de retenção. | Eventos em ordens distintas levam ao mesmo estado. Apenas o remanescente elegível é liberado. Retenção e desbloqueio seguem a política validada e preservam disputas. |
| 5. Saque Pix e consultas | RFC §§ 5, 8.2, 9 e 11. C4 N2 e modelo de payout. | Checkpoints 2–4. Confirmação dos contratos Pix e de autorização. | Consulta do saldo e extrato sobre a posição do primário. Reserva e comando persistidos juntos. Agendamento e timeout mantêm a reserva, com liquidação ou devolução definitivas e exclusivas. |
| 6. Reversões e ajustes | RFC §§ 8.3, 8.4 e 9. Modelo de movimentações. | Checkpoints 3–5, contratos de estorno, disputa e conciliação, política de recuperação. | Reversão parcial ou total limitada ao remanescente, vinculada à origem e reconstruível. Disputa evita bloqueio duplicado. Ajuste autorizado é rastreável e idempotente. |
| 7. Aceite | GOAL §§ 8–10, 14–17 e 19. | Checkpoints anteriores e autorização de push. | README e matriz refletem as interfaces verificadas. Exercício local passa em ambiente isolado com evidência de observabilidade. Execução GitHub Actions bem-sucedida para o commit final, com artefatos e URL verificados. |

## Inventário e decisões pendentes

| Artefato | Evidência | Consequência |
|---|---|---|
| C4 N2 · pagamentos | A relação de confirmação entre Gestão de Pagamentos e Contas usa `repasse-remuneracao-evt-pagamento-confirmado`. Outra relação menciona `repasse-remuneracao-evt-pagamento-registrado`. O diagrama também inclui `repasse-remuneracao-evt-pagamento-estornado`. | Confirmar a relação entre confirmação e registro e a origem do chargeback. |
| C4 N2 · Logística e Conciliação | `gestao-logistica-evt-entrega-atualizada`, `repasse-remuneracao-evt-movimentacao-conciliada`, `repasse-remuneracao-evt-movimentacao-registrada` e `gateway-financeiro-evt-movimentacao-bancaria-identificada` aparecem em relações do diagrama. | Confirmar os payloads, os filtros e os recursos por consumidor. |
| C4 N2 · Pix | `gateway-financeiro-cmd-agendar-transferencia-pix` é a fila de comando. As duas relações de agendamento e transferência realizada citam `gateway-financeiro-evt-transferencia-pix-agendada`. Outra cita `gateway-financeiro-evt-transferencia-pix-canceladas`. | A distinção entre agendamento e desfecho é obrigatória para a reserva. O contrato do retorno e a relação com cancelamento precisam de esclarecimento. |
| RFC §§ 6, 8 e 11 e C4 N2 | Há referências a JSON e filas dedicadas, sem nomes de filas consumidoras, DLQs e assinaturas nem schemas de payload. Saldo, extrato e autorização são requisitos, sem contrato HTTP encontrado. | Aderência de wire e provisionamento exato ficam pendentes de confirmação. As interfaces da demonstração atual são fixtures do protótipo. |
| RFC §§ 8.1, 8.3 e 14 | A base e o marco da retenção dependem de Risco. A recuperação por compensação depende de autorização. O rateio original está definido, mas o arredondamento para reversão inferior ao total de um item precisa de confirmação. | Separar o trabalho interno verificável dos fluxos que dependem dessas decisões. |
| GitHub Actions | API do repositório retornou Actions habilitado e zero runners self-hosted registrados diretamente nele. GitHub lista Podman 4.9.3 no runner padrão Ubuntu 24.04. O repositório tem `main` e `feature/rfc-repasse-2`, sem `develop` no momento da consulta. | Usar runner hospedado `ubuntu-24.04` com podman-compose fixado. A compatibilidade efetiva depende de uma execução associada a um push autorizado. O gatilho de PR aponta para `develop` conforme o objetivo. |

## Evidências por checkpoint

### 1. Validação reproduzível

Commit `e145ede`. Validação local **PASS** em Podman rootless 5.7.0 e podman-compose 1.5.0. O GNU Make 4.4.1 foi extraído em `/tmp/repasse-make` para a verificação nesta máquina. `make ci` terminou com código 0. `actionlint` 1.7.7 e `git diff --check` passaram.

- `Makefile` e `scripts/check.sh` compartilham alvos com o workflow `.github/workflows/feature-validation.yml`. O relatório local de unidade, integração, componente e race está em `artifacts/`, junto dos perfis de cobertura e do log do Compose.
- A subida isolada aplicou 3 de 3 migrações, passou no readiness do binário e confirmou R$ 32,71 disponíveis para A após o saque. O Grafana retornou métrica, log e trace correlacionados para `52e38f88c49ed72082385eb6fe93fe72`.
- O workflow separa Go, integração e componente. Cada artefato identifica SHA, tentativa e suíte. A verificação usa o Podman disponível no runner hospedado. [Inventário Ubuntu 24.04](https://github.com/actions/runner-images/blob/main/images/ubuntu/Ubuntu2404-Readme.md)
- A validação remota e a URL da execução aguardam autorização de push. Estes resultados certificam os testes do protótipo atual.

### 2. Fronteiras de execução

Commit `d182649`. Validação local **PASS** com `make ci`. O serviço consome as filas configuradas e grava a outbox. O executável e a imagem `repasse-fixture` concentram a demonstração, o provisionamento do Floci, o publicador e a simulação do gateway. Foram alterados o Compose, o Containerfile, `scripts/demo.sh`, `scripts/check.sh`, os executáveis, o adaptador de filas e os testes.

- A migração 004 move a tabela do PSP para o schema `fixture` e retira do perfil do serviço a permissão para confirmar a publicação. `TestConcurrentLedger` executa com perfis separados, confirma o erro PostgreSQL por falta de permissão e reprocessa uma publicação após o vencimento do lease.
- `TestComponent` usa clientes de filas independentes e executa sucesso, timeout, recusa e repetição do sucesso. O Compose iniciou as imagens do aplicativo e do simulador em contêineres distintos. A demonstração confirmou as quatro migrações, a prontidão e os três sinais no Grafana para `7764bb8a436185eb0ff8cc43858732ba`.
- O workflow remoto aguarda autorização de push. O provisionamento mantém os recursos de teste até a confirmação dos contratos.

### 2a. Observabilidade e saúde

Commit `6e1ebc6`. Validação local **PASS** com `make ci`. O teste parou o PostgreSQL do projeto descartável. O processo respondeu a `live`, rejeitou `ready` com HTTP 503 e voltou a ficar pronto após o banco reiniciar.

- O serviço expõe sondas HTTP no loopback do contêiner. A leitura da prontidão consulta o banco e as filas sem modificar o estado da mensageria.
- O teste consultou o Grafana e encontrou as métricas de split, outbox, dependências e heap, um log com o hash do evento e os spans de demonstração, consumo SQS, split, transação PostgreSQL, publicação e gateway no trace `019ef4ad5890e0b3b9edf1249ed47dc5`.
- Os logs usam IDs de trace e span e um hash da referência de origem. Os rótulos de métricas usam nomes de operações, dependências e resultados. O simulador usa recurso OpenTelemetry próprio.
- Arquivos principais `app/internal/service/health.go`, `app/cmd/repasse/main.go`, `app/internal/telemetry/telemetry.go`, `infra/observability/repasse.json`, `scripts/smoke.py` e `scripts/check.sh`. Evidência de execução em `artifacts/compose.log`.

### 3a. Comparação de versão e atomicidade financeira

Commit `380e044`. Validação local **PASS** com `make ci`. O ledger calcula o próximo saldo a partir da versão lida, protege limites de `int64` e persiste com comparação da versão. Um conflito desfaz a transação inteira e segue para releitura limitada. A métrica `repasse_account_version_conflicts_total` conta os conflitos.

- `TestAtomicOutboxAndInbox` injeta uma restrição que rejeita a inserção na outbox após os demais efeitos. Verifica que a versão, o saldo, os lançamentos e os registros de inbox, outbox e saque voltam ao estado anterior. O reenvio grava uma única mensagem e a duplicata é reconhecida.
- `TestConcurrentLedger` comprova saldo suficiente para somente uma reserva, preserva a reserva após resultado desconhecido repetido e limita os retornos definitivos concorrentes a um único desfecho. Os casos passaram com `-race`.
- Alterações em `app/internal/postgres/store.go`, `app/internal/service/service.go`, `app/tests/component/stack_test.go` e `scripts/check.sh`. No Compose, o trace `cc83f9cf924323290402ff537006fe4d` confirmou a demonstração e a observabilidade. Permanecem pendentes as etapas dependentes dos contratos externos.

### 3b. Identificadores e histórico do ledger

Commit `4db2795`. A migração 005 usa UUIDs como chaves primárias de conta, movimentação e lançamento. Preserva os códigos e as chaves idempotentes para negócio. Os vínculos usam FKs internas ao ledger. O desfecho do Pix aponta para a movimentação da reserva, e a classificação da operação distingue liquidação e devolução.

- `TestLedgerIdentifiersUpgrade` popula a versão 004 e migra duas vezes. A consulta após a atualização confirma as três partidas de origem, seus valores, versões e data de gravação. O teste revelou que o executável de `-race` iniciado no host usava outro diretório de trabalho. `scripts/check.sh` passou a executá-lo a partir do diretório do pacote, como o `go test`.
- `TestComponent` confirma a igualdade entre partidas e reconstrói todas as contas da demonstração pela natureza dos lançamentos, conferindo saldo, versão e sequência. `TestConcurrentLedger` verifica o vínculo entre a única movimentação de desfecho e sua reserva.
- Alterações em `app/migrations/005_ledger_identifiers.sql`, `app/internal/postgres/store.go`, `app/internal/fixture/demo.go`, `app/tests/component/` e `scripts/check.sh`. As cinco migrações, a demonstração, as sondas e os sinais do Grafana passaram no Compose isolado para o trace `0cef8ebe1a35627b6e82ae963a201d85`.

### 3c. Dependências locais e destino do comando Pix

Commit `e425376`. `make ci` terminou com código 0. O emulador usa a fila `gateway-financeiro-cmd-agendar-transferencia-pix` indicada no C4. `TestRedeliveryAndDeadLetter` confirma a URL associada à fila e testa a reentrega e a DLQ. Os recursos que dependem de confirmação de contrato usam os nomes de demonstração documentados no README.

- A imagem Floci tem Bash. A sonda consulta `/_floci/health` por HTTP. O LGTM usa `curl` para consultar o Grafana. O teste executa as sondas de PostgreSQL, Floci e Grafana e confirma a telemetria para `7441665ecfa316c10b7ac50c66d29530`.
- O Podman emitiu um aviso de permissão ao parar a rede rootless durante a limpeza. A inspeção pelo nome e pelo rótulo do projeto confirmou a remoção de contêineres, rede e volume temporários.
- A consulta ao GitHub Actions retornou zero execuções na feature branch. A evidência remota depende da publicação autorizada dos checkpoints.

### 3d. Referência lógica do saque e outbox compartilhada

Commit `b59b5e7`.

A migração 006 mantém uma outbox para os três schemas e retira a restrição de unicidade baseada somente na origem. O saque passa a ter UUID interno com uma chave idempotente própria. A outbox persiste UUID de origem, schema, tipo, versão e correlação. O simulador reserva e confirma mensagens pelo UUID e token de processamento. A versão do payload de teste identifica a fixture local.

- `TestLedgerIdentifiersUpgrade` verifica a atualização de um saque desconhecido com lançamento de reserva, histórico de retorno e mensagem pendente que já tinha tentativas. `TestAtomicOutboxAndInbox` prova que a mensagem de saque referencia a reserva e a conta corretas após o reenvio.
- Arquivos principais `app/migrations/006_shared_outbox.sql`, persistência em `app/internal/postgres/`, simulador em `app/internal/fixture/` e testes em `app/tests/component/`.
- `make ci` passou com código 0, incluindo os três níveis de teste, detector de corrida, as seis migrações, recuperação após parada do PostgreSQL e o trace `2531c472964db7503848cd45f0e92c88` no Grafana. A sessão interativa também atualizou o volume existente e confirmou sucesso, timeout e recusa nos cenários 8812. O serviço permaneceu pronto após a atualização.

### 3e. Identidade do pagamento e destino das parcelas

Commit `03e3573`. A migração 007 torna único o par provedor e referência de pagamento. Pagamentos, parcelas, suas contas de destino e movimentações ficam vinculados por UUID dentro do ledger. A fixture antiga conserva o provedor reservado `fixture`. A confirmação real e o seu horário aguardam o contrato da origem.

- `TestProviderPaymentIdentity` entrega dois IDs de mensagem simultâneos para o mesmo pagamento, com os itens em ordem distinta. Somente um split afeta o saldo. Uma mensagem contraditória reverte a transação, e um segundo provedor pode usar a mesma referência sem interferência.
- `TestLedgerIdentifiersUpgrade` verificou o vínculo com o pagamento legado, o líquido da parcela e os lançamentos anteriores. `make ci` passou com 7 migrações, todos os níveis de teste e o detector de corrida. O Compose verificou a saúde e o trace `5bc627301c3aeb5c11451256d1b8fb47` no Grafana.
- Arquivos principais `app/migrations/007_payment_identity.sql`, `app/internal/postgres/store.go`, `app/internal/fixture/demo.go` e `app/tests/component/payment_test.go`.

### 4a. Marcos internos e liberação por parcela

Commit `04385a4`. A migração 008 registra entrega, conciliação, data elegível e liberação por parcela. Ela recupera os marcos gravados pela demonstração anterior. A liberação bloqueia a linha da parcela durante a decisão e vincula os lançamentos correspondentes ao seu UUID. A mensagem da fixture ainda entrega os dois marcos e aciona a liquidação do recebível simulado.

- `TestAllocationRelease` confirma entrega e conciliação em ambas as ordens, inclusive conciliação depois do sétimo dia. Verifica o limite de data, a parcela ainda sem conciliação, a unicidade sob concorrência e o vínculo dos lançamentos com a alocação.
- `TestLedgerIdentifiersUpgrade` conferiu os marcos e a liberação da versão anterior. `make ci` passou com oito migrações, testes de unidade, integração, componente e corrida. O Compose verificou a saúde e o trace `b15113097ec4dc0f35ec8e3a4ad20d40`. A sessão interativa migrou o volume existente para a versão 008 e reexecutou o cenário de sucesso com o saldo preservado.
- A integração com os eventos externos, a retenção e a apuração de reversões ainda dependem das definições pendentes. Arquivos principais `app/migrations/008_allocation_milestones.sql`, `app/internal/postgres/release.go` e `app/tests/component/release_test.go`.

### 5a. Consultas internas de posição e extrato

Commit `77b0de6`.

O repositório do serviço lê os quatro saldos do vendedor numa única consulta ao PostgreSQL. O extrato interno pagina pela versão da conta e mantém os vínculos disponíveis com a movimentação, o pagamento, o pedido, a parcela e o saque. A ocorrência e a data de gravação são campos distintos.

- `TestPositionAndStatement` verifica os valores antes e depois da liberação, durante a reserva e após a liquidação. O teste confere a continuidade das versões e a origem de um crédito de liberação e de um débito de reserva.
- `make ci` passou com detector de corrida, migrações, saúde e o trace `de9c8baf9b97274a43fca2018e5691e0` no Compose. A demonstração usa a consulta de posição para validar os saldos. Arquivos principais `app/internal/postgres/position.go`, `app/internal/fixture/demo.go` e `app/tests/component/statement_test.go`.
- O formato de resposta, a autenticação e a autorização sobre o vendedor permanecem pendentes no contrato da interface externa.

### 3f. Rastreabilidade dos créditos no split

Commit `c90bf06`. Novos splits vinculam cada crédito de vendedor à parcela e avançam a versão da conta por lançamento, mesmo com vários itens do mesmo vendedor. Comissão e frete têm parcelas agregadas próprias. Os marcos de entrega e conciliação continuam restritos aos itens de pedido. Os líquidos das parcelas, os débitos e os créditos fecham com o valor original.

- `TestTraceableSplit` confirma o pedido 8812 com dois itens de R$ 29,95 do mesmo vendedor, desempate estável e comissões de R$ 3,60 e R$ 3,59. O teste confere as versões, a origem de todos os créditos e a deduplicação.
- A migração 009 recompõe as parcelas agregadas que constam do diário anterior e preserva o diário. Lançamentos legados por vendedor permanecem agregados quando o histórico foi gravado dessa forma.
- `make ci` passou com nove migrações, detector de corrida e o trace `6f778589ca839c92229b63dc15f75cc6` no Grafana. Arquivos principais `app/internal/postgres/split.go`, `app/migrations/009_split_allocations.sql` e `app/tests/component/split_test.go`.

### 6a. Estorno interno de itens completos

Commit `1862a7a`. O núcleo estorna todos os itens de um pedido ou um subconjunto de itens completos. Ele usa a comissão original de cada parcela e inclui o frete quando a solicitação interna o indica. O estorno antes da liquidação reduz recebíveis. Depois da liquidação, a contrapartida é a conta bancária. Os lançamentos referenciam o split original e as parcelas estornadas.

- `TestRefundItems` confirma o estorno inicial de R$ 29,95 do pedido 8812, a liquidação do remanescente e o estorno dos demais itens e do frete. Também confere reenvio com itens em outra ordem, recusa após o sétimo dia, saldo insuficiente com rollback integral e repetição após devolução da reserva.
- `make ci` passou com detector de corrida, nove migrações, sondas e o trace `3269b2c7fc5f30df015f81999ff6c844` no Compose. Implementação em `app/internal/postgres/refund.go`, `app/internal/postgres/release.go` e `app/internal/postgres/store.go`. O arredondamento abaixo do valor total de um item, a recuperação em disputas e o adaptador do evento dependem das definições pendentes.

### 3g. Catálogo e comissão versionada

Commit `d38b9e1`.

A migração 010 separa a definição tipada do valor publicado. Os intervalos são fechados no início e abertos no fim. PostgreSQL impede sobreposição para o mesmo código e escopo, inclusive em versões distintas da definição. O split seleciona a sobrescrita do vendedor quando vigente e grava a versão, o escopo e o valor em cada parcela. A fixture anterior sem data de confirmação usa a publicação global inicial de 12%.

- `TestVersionedCommission` cobre os intervalos adjacentes, a sobreposição entre versões, a precedência por vendedor, o parâmetro de objeto, a proibição de sobrescrita em sua definição e o replay. `TestExactCommission` verifica o meio centavo e o limite de `int64`. O cálculo usa racionais exatos e o rateio por maiores restos.
- `make ci` passou com dez migrações, três níveis de teste e detector de corrida. O projeto isolado confirmou as sondas e o trace `f1ba31f69433a405699ca570534cf455`. A sessão interativa também migrou o volume existente para 10/10, reexecutou os três cenários 8812 e confirmou que as alocações de cada cenário somam 22.347 centavos.
- Arquivos principais `app/migrations/010_parameter_catalog.sql`, `app/internal/ledger/commission.go`, `app/internal/postgres/commission.go` e `app/tests/component/commission_test.go`. A política de retenção e a interface administrativa permanecem fora do comportamento validado neste checkpoint.

### 5b. Estados separados de agendamento e transferência Pix

A migração 011 grava estados distintos para o agendamento e a transferência. Os retornos históricos do simulador representam estados de transferência. A migração preserva suas datas de registro e gera uma referência local estável quando a origem histórica carece de ID próprio. A entrada interna normalizada usa a referência, o código opaco e a data da ocorrência fornecidos pelo chamador.

- `TestPixStages` verifica que agendamento confirmado e resultado desconhecido preservam a reserva, que a recusa definitiva ou a confirmação produz um único desfecho, e que notificações tardias ou fora de ordem ficam no histórico sem repetir o efeito contábil. O mesmo ID de evento com conteúdo diferente gera conflito.
- A primeira execução identificou uma grafia incorreta no nome da coluna do índice de histórico. Após corrigir o índice para `registrado_em`, `make ci` passou com onze migrações, detector de corrida, sondas e o trace `1c3913a9a22ffde42813df267a95a5da` no Grafana.
- Arquivos principais `app/internal/postgres/pix.go`, `app/migrations/011_pix_stages.sql` e `app/tests/component/pix_test.go`. O tópico de retorno e seu envelope continuam pendentes. A compensação foi verificada no cenário sem bloqueio superveniente.

## Matriz de rastreabilidade

| Requisito | Implementação ou estado atual | Teste ou evidência exigida |
|---|---|---|
| RF01 · split | Identidade por provedor e referência, rateio, créditos rastreáveis e comissão vigente por vendedor em `app/internal/ledger` e `app/internal/postgres`. | `TestTraceableSplit`, `TestProviderPaymentIdentity` e `TestVersionedCommission`. O adaptador da confirmação real depende do contrato. |
| RF02 e RF05 · saldo e extrato | Consultas internas leem a posição em um snapshot e paginam os lançamentos pela versão da conta. Contratos HTTP e autorização pendentes. | `TestPositionAndStatement` confere saldo, data, versão e referências à parcela, pedido e saque. O teste de componente reconstrói saldos a partir dos lançamentos. |
| RF03 · Pix | Reserva e desfecho em partidas dobradas, UUID de saque e referência lógica na outbox. Agendamento e transferência têm estados e histórico separados. Simulador e perfil de publicação separados. | `TestPixStages`, `TestAtomicOutboxAndInbox`, `TestConcurrentLedger`, `TestComponent` e `TestLedgerIdentifiersUpgrade`. Aguardam validação os contratos externos de retorno e a política de bloqueio superveniente. |
| RF04 · reversões | O núcleo estorna itens completos e frete explícito, com vínculo ao split. Chargebacks, estorno inferior ao valor de um item e adaptadores pendentes. | `TestRefundItems` verifica prazos, valores originais, vínculo, deduplicação e rollback. |
| RF06 · conciliação | Núcleo registra marcos e libera por parcela. A fixture entrega os marcos juntos. | `TestAllocationRelease` cobre os marcos em ordens distintas e a liberação no prazo. O adaptador externo depende do contrato. |
| RNF02 e RNF06 · integridade | Transação com inbox, lançamentos e outbox de saque. Comparação da versão e releitura em conflito. | `TestAtomicOutboxAndInbox`, `TestConcurrentLedger` e reconstrução de saldos e versões em `TestComponent` para o fluxo da demonstração. |
| GOAL §§ 7–9 · ambiente e telemetria | Compose, Floci, PostgreSQL, LGTM e executores de teste. | Inicialização limpa, readiness, serviços efêmeros, logs, métricas e traces correlacionados. |
| GOAL §§ 11–14 · comandos e CI | Checkpoint local `e145ede` aprovado. | Execução GitHub Actions por SHA e artefatos carregados pendentes. |

## Auditoria parcial do objetivo

| Critério do GOAL | Classificação | Evidência ou impedimento |
|---|---|---|
| 17.1 · Implementação completa e contratos | BLOCKED | Verificados split, reserva, efeitos duplicados, recuperação e reconstrução do saldo na demonstração. Faltam os contratos de pagamento, logística, conciliação, Pix, estorno, chargeback e consulta autorizada. O memo de Risco no enunciado menciona 10% do saldo disponível, e a RFC propõe avaliação sobre cada nova parcela e pede validação do marco. Falta confirmar essa política. |
| 17.2 · Subida e dependências locais | PASS | Dez migrações, sondas e demonstração em projeto isolado. Migrações e reprocessamento verificados na sessão interativa com o volume preservado. |
| 17.2 · Topologia exata de mensageria | BLOCKED | A fila do comando Pix usa o nome do C4. A arquitetura contém nomenclatura duplicada para o retorno Pix e faltam as definições de filas consumidoras, assinaturas e DLQs. |
| 17.3 · Qualidade do código atual | PASS | Formatação, análise estática, build e suítes locais de unidade, integração, componente e race aprovados para o código existente. |
| 17.3 · Cobertura de todas as invariantes | BLOCKED | Split, liberação por parcela e estorno de itens completos estão cobertos. Faltam retenções, estornos de valores menores que o item, chargebacks e adaptadores conforme os contratos. |
| 17.4 · Observabilidade local | PASS | Logs estruturados e correlacionados, métricas consultadas, spans de consumo e banco, liveness e readiness verificados inclusive em interrupção. |
| 17.5 · CI verificada no GitHub | BLOCKED | Workflow versionado e comandos aprovados localmente. `gh run list --branch feature/rfc-repasse-2` retornou lista vazia. A autorização de push para os checkpoints deste objetivo está pendente. |
| 17.6 · Documentação e rastreabilidade | BLOCKED | README, registro de IA, evidências locais e commits disponíveis. A documentação final depende dos contratos, dos cenários pendentes e da execução da CI. |

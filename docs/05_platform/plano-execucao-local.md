# Repasse 2.0 — Plano de implementação e testes locais

**Base local.** A primeira entrega permite executar o motor em Go, reproduzir o pedido 8812 e observar um saque com resposta perdida. O [README](../../README.md#exercício-de-código) reúne os comandos e os limites da implementação. A sequência de evolução ao final inclui critérios que ainda precisam de validação em CI.

## 1. Recorte e decisões

O módulo Go produz o binário `repasse` com os modos `serve`, `ready`, `up` e `status`. O binário `repasse-fixture`, exclusivo dos testes locais, provisiona os recursos do Floci e simula o publicador, o Gateway Financeiro e o PSP. A demonstração usa filas locais e resultados programáveis consultáveis pela chave original.

O núcleo cobre rateio, split, liberação controlada por entrega e conciliação, saldo, reserva, publicação e desfecho Pix. O exercício simula a confirmação de conciliação e usa um relógio controlável para a demonstração. A integração bancária, a comparação completa de extratos, a cobrança de dívidas, a interface administrativa e o deploy em EKS ficam para a evolução posterior. Usar a faixa de 400 a 1.000 linhas de produção do enunciado como referência e revisar o escopo antes de ampliar o núcleo.

### Estrutura atual

```text
compose.yaml
.env.example
app/
  go.mod
  go.sum
  Dockerfile
  cmd/repasse/             composição e modos do executável
  cmd/repasse-fixture/     executável dos simuladores locais
  internal/
    ledger/                dinheiro, rateio, split e partidas dobradas
    service/               consumidores do serviço de contas
    fixture/               outbox, gateway e PSP simulados e demonstração
    postgres/              transações, saldos, inbox e outbox
    messaging/             SNS, SQS e propagação de contexto
    telemetry/             logs, métricas e traces
  migrations/              SQL versionado
  tests/component/         integração e cenários pela entrada da aplicação
infra/
  observability/           provisionamento de painéis e configuração local
scripts/
  check.sh                 execução reproduzível pelo avaliador
  migrate.sh               aplicação e inspeção de versões
  demo.sh                  publicação de eventos de teste
```

Testes unitários ficam ao lado do código exercitado. As suítes de integração e componente compartilham a preparação de PostgreSQL e Floci com Testcontainers. O pacote `messaging` provisiona os recursos do Floci com o AWS SDK for Go v2.

## 2. Experiência de execução

O ambiente local usa Podman em modo rootless no Linux. Instalar o provedor externo `podman-compose` e conferir `podman compose version`. Se houver mais de um provedor instalado, selecionar `PODMAN_COMPOSE_PROVIDER=podman-compose`. [Compose no Podman](https://docs.podman.io/en/latest/markdown/podman-compose.1.html)

Para Testcontainers for Go, iniciar o socket do usuário com `systemctl --user start podman.socket` e definir `DOCKER_HOST=unix://$XDG_RUNTIME_DIR/podman/podman.sock` no ambiente das suítes. Verificar criação, rede, portas e limpeza de um contêiner efêmero. O socket fica disponível ao executor dos testes. Para o Floci, usar o módulo `github.com/floci-io/testcontainers-floci-go/flociaws` com `flociaws.WithDockerSocket(false)`. SNS e SQS rodam no processo do emulador. [Testcontainers e Podman](https://golang.testcontainers.org/system_requirements/using_podman/) e [Floci para Go](https://github.com/floci-io/testcontainers-floci-go)

| Comando na raiz | Resultado esperado |
|---|---|
| `podman compose up -d --build` | Sobe aplicação, publicador, simulador, PostgreSQL, Floci e LGTM. Executa migrações e provisionamento. O processo `demo` executa o cenário 8812 e imprime saldos e `trace_id`. |
| `./scripts/check.sh` | Comando único para rodar e testar. Verifica pré-requisitos, executa verificações Go e suítes isoladas, sobe um projeto Compose temporário e valida a demonstração. Retorna falha se qualquer etapa falhar. |
| `./scripts/check.sh unit` | Roda testes puros com Go, sem precisar de infraestrutura. |
| `./scripts/check.sh integration` | Cria dependências efêmeras via Testcontainers e testa adaptadores. |
| `./scripts/check.sh component` | Exercita os fluxos financeiros em um ambiente efêmero isolado. |
| `./scripts/demo.sh timeout` | Simula resposta perdida, consulta do resultado e recuperação do saque pela mesma chave. |
| `./scripts/migrate.sh status` e `./scripts/migrate.sh up` | Consulta a versão do banco local ou aplica as versões pendentes. |
| `podman compose down` | Encerra a sessão interativa e preserva os volumes nomeados. |

O comando completo roda as etapas em série para limitar memória. As suítes Testcontainers são iniciadas pelo Go no host. O teste de fumaça do Compose executa por último, com nome de projeto e portas exclusivos. O script captura logs sanitizados em caso de falha e remove somente os recursos que criou, inclusive ao receber interrupção. A sessão interativa pode permanecer aberta.

## 3. Topologia local

```mermaid
flowchart LR
    Demo[Demonstração] --> SNS[Tópico SNS de pagamentos]
    SNS --> Q[Fila SQS de pagamentos]
    Q --> App[Contas e Movimentações]
    App --> DB[(PostgreSQL)]
    DB --> Pub[Publicador da outbox]
    Pub --> Req[Fila SQS de saques]
    Req --> GW[Gateway e PSP simulados]
    GW --> Result[Tópico SNS de resultados]
    Result --> Events[Fila SQS de retornos]
    Events --> App
    App -. OTLP .-> LGTM[LGTM]
    Pub -. OTLP .-> LGTM
    GW -. OTLP .-> LGTM
```

**Inicialização.** O Compose aguarda PostgreSQL, Floci e LGTM ficarem saudáveis antes de iniciar a aplicação e o simulador. A aplicação aplica as migrações ao iniciar. O simulador provisiona tópicos, filas, filas de mensagens mortas, políticas e assinaturas; a aplicação aguarda as filas de entrada. A demonstração depende da aplicação saudável e do simulador iniciado, publica os eventos e confere os lançamentos no banco. O teste de fumaça verifica os sinais no Grafana. A ordem usa verificações de saúde e dependências entre serviços, sem contêineres de inicialização que terminam antes dos serviços que os consomem.

**PostgreSQL.** Usar a imagem oficial `docker.io/library/postgres` em contêiner próprio, com versão fixada e idêntica nas suítes. A aplicação acessa `postgres:5432` pela rede do Compose. Validar privilégios, concorrência e migrações com o banco real. A equivalência de desempenho e failover com Aurora exige validação em ambiente AWS.

**Floci.** Usar a imagem `docker.io/floci/floci` com a mesma versão fixada no Compose e em Testcontainers. O emulador dispensa conta e token de licença. Configurar o AWS SDK for Go v2 com região explícita, credenciais fictícias e endpoints locais para SNS e SQS. No Compose, usar `http://floci:4566`. Nos testes pelo host, obter o endereço e a porta mapeada do contêiner. [Serviços do Floci](https://github.com/floci-io/floci)

**Teste de mensageria.** Na preparação, criar tópico, fila, política e assinatura com o SDK. Publicar pelo SNS, receber pela fila SQS e excluir a mensagem. Em outro cenário, deixar o prazo de visibilidade expirar e conferir a reentrega e o encaminhamento à fila de mensagens mortas após o limite configurado. Validar as URLs de fila devolvidas pelo emulador tanto na rede do Compose quanto pelas portas dinâmicas do host.

**LGTM.** Usar `grafana/otel-lgtm` em desenvolvimento com Collector, Loki, Grafana, Tempo e Mimir. Enviar sinais por OTLP da rede interna e expor o Grafana em `http://localhost:3000` na sessão interativa. Provisionar um painel com volume de splits, latência, conflitos, idade da outbox, saques por resultado e reservas pendentes. O teste de fumaça deve localizar uma métrica, um log e um trace da demonstração, com correlação entre log e trace. [Docker OpenTelemetry LGTM](https://grafana.com/docs/opentelemetry/docker-lgtm/)

## 4. Banco e provisionamento

Goose aplica migrações SQL numeradas. A aplicação e as suítes usam os mesmos arquivos e executor. O binário valida o destino local, aguarda o PostgreSQL e aplica o conjunto sob bloqueio. A aplicação usa permissões de leitura e escrita próprias, separadas do usuário de migração.

| Ordem | Conteúdo | Verificação |
|---|---|---|
| 001 | Schemas de negócio, inbox e outbox compartilhadas | Chave composta de consumo e índice de mensagens pendentes. |
| 002 | Contas, pagamentos, alocações, movimentações e lançamentos | Unicidade do pagamento e das operações, valores positivos nos lançamentos e versão por conta. |
| 003 | Saque, histórico de retornos e decisão do PSP simulado | Reserva exclusiva e deduplicação dos eventos de retorno. |
| 004 | Schema de fixtures e permissões do simulador | O serviço grava a outbox e o perfil do simulador confirma a publicação. A migração move as decisões existentes do PSP simulado. |
| 005 | UUIDs de contas, movimentações e lançamentos, tipo de operação e vínculo com a reserva original | As referências internas usam UUIDs e a migração preserva os lançamentos e versões anteriores. |
| 006 | UUID do saque e metadados de mensagem na outbox compartilhada | A outbox referencia o saque por UUID lógico. O histórico e as mensagens em trânsito são preservados. |
| 007 | Identidade do pagamento por provedor e referência | Reenvios com mensagens distintas produzem um split. Referências iguais de provedores distintos permanecem independentes. |
| 008 | Marcos de entrega e conciliação por item | A liberação respeita a data mais tardia e mantém o vínculo do lançamento à parcela. |
| 009 | Alocações agregadas e créditos por item | O valor das alocações e a escrituração fecham com o pagamento. |
| 010 | Catálogo de parâmetros e comissão versionada | Tipos validados, vigência sem sobreposição e registro da definição e do valor usados no split. |
| Evolução prevista | Configuração Pix e estruturas de conciliação | Vigências, relações internas ao schema e compatibilidade com o dicionário. |

Manter os dados sintéticos do pedido 8812 em uma carga idempotente separada. Ensaiar banco vazio, segunda execução sem alterações, atualização com dados anteriores e falha intermediária. Validar que uma migração com erro impede a partida dos consumidores. Usar correções progressivas para tabelas com movimentações financeiras.

## 5. Escopo de testes

| Suíte | O que executar | Critério de aceite |
|---|---|---|
| Unidade | Rateio por pesos, empates, permutação dos itens, zero, negativos, limites de inteiro e comissão | Soma exata, resultado determinístico por ID, rejeição de pesos inválidos e ausência de estouro silencioso. |
| Unidade | Transições de pagamento, entrega, conciliação e saque | Liberação apenas após os dois marcos, reserva mantida em timeout, compensação única em recusa definitiva. |
| Integração | PostgreSQL em Testcontainers com migrações e duas conexões independentes | Falha parcial desfaz saldo, lançamentos e outbox. Repetição concorrente gera um crédito. Reuso da chave com dados diferentes gera conflito. |
| Integração | Floci em Testcontainers com provisionamento compartilhado | SNS entrega à fila correta, reentrega é deduplicada e mensagem persistentemente inválida chega à fila de mensagens mortas. |
| Componente | Aplicação, publicador e gateway simulado com PostgreSQL e Floci efêmeros | Publicar pela fila, observar resultado persistido, eventos e histórico. Repetir mensagem e reiniciar o publicador entre envio e confirmação. |
| Componente | Duas reservas de R$ 800 sobre R$ 1.000 e retorno tardio | Apenas um saque aceito, R$ 200 disponíveis, nenhuma ordem duplicada e um único desfecho. |
| Componente | PSP conclui o Pix e perde a resposta, recusa definitiva e falha de telemetria | Consultar a chave original, devolver somente em falha definitiva e preservar a integridade durante indisponibilidade do coletor. |

Executar `go test -race` nos cenários concorrentes e manter casos de regressão reproduzíveis. Usar tempo controlado para atravessar os sete dias, barreiras para concorrência e espera limitada por condição para operações assíncronas. O teste de componente deve exercitar o mesmo código de inicialização e os mesmos contratos de mensagens do Compose.

### Cenário de aceite do pedido 8812

1. Publicar R$ 223,47 com R$ 59,90 de A, R$ 140,10 de B e R$ 23,47 de frete. Reenviar a confirmação simultaneamente.
2. Conferir R$ 52,71 e R$ 123,29 a liberar, R$ 24,00 de comissão e R$ 23,47 para a transportadora. Conferir o débito único de R$ 223,47.
3. Simular entrega, conciliação e avanço do relógio. Para vendedores elegíveis, conferir os líquidos em disponível. Reprocessar a liberação.
4. Solicitar Pix de R$ 20,00 do vendedor A. Aguardar o resultado usando o contrato assíncrono do gateway. Em sucesso, conferir R$ 32,71 disponíveis, reserva zerada e uma única transferência. Em falha definitiva, conferir R$ 52,71 disponíveis.
5. Imprimir saldos, resultado, identificador de correlação e instruções para localizar o fluxo no Grafana. Uma divergência deve gerar saída diferente de zero.

## 6. Sequência de implementação

| Etapa | Entrega | Condição para avançar |
|---|---|---|
| 1. Preparação | Validar Go, Podman rootless, provedor Compose, socket de usuário e imagens. Fixar versões, criar módulo, build e verificações locais. | Um checkout limpo compila e roda a suíte de unidade. Testcontainers cria e remove o PostgreSQL, e o teste SNS → SQS passa no Podman. |
| 2. Motor | Implementar rateio, partidas dobradas, liberação, reserva e desfecho. | Invariantes e cenários de concorrência reproduzíveis com `-race`. |
| 3. Persistência | Implementar migrações, transações, inbox, outbox e testes com PostgreSQL. | Resultado idempotente sob concorrência, rollback e reinício. |
| 4. Mensageria | Provisionar Floci, implementar consumidores, publicador e PSP simulado. | Passam os cenários de reentrega, recusa, sucesso e resposta perdida. |
| 5. Operação local | Integrar Compose, LGTM, painel, scripts e demonstração. | Uma subida inicia todos os serviços e comprova os três sinais de telemetria. |
| 6. Entrega | Consolidar o comando único, README, registro de IA e verificações em CI. | Repetir de um checkout limpo, inspecionar códigos de saída e comprovar isolamento dos dados. |

As seis etapas tratam da construção do exercício local. O [plano de migração](../03_delivery/plano-entrega-migracao.md) cobre a ativação de vendedores e os critérios de lançamento em produção.

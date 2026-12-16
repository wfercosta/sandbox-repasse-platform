# Repasse 2.0 — Guia de desenvolvimento

Este guia se aplica ao repositório inteiro. Consulte a [RFC](docs/01_rfc/0001-repasse-2.md), o [modelo de dados](docs/01_rfc/modelo-de-dados.md) e os ADRs de [consistência](docs/02_adr/0001-consistencia-e-publicacao.md), [escopo](docs/02_adr/0002-escopo-black-friday.md) e [arquitetura](docs/02_adr/0003-arquitetura-e-mensageria.md) antes de alterar o comportamento financeiro. O [plano de execução](docs/05_platform/plano-execucao-local.md) descreve a estrutura proposta e os comandos a implementar.

## Escopo e organização

- Priorize o motor de lançamentos, a integridade dos saldos e a reprodução de falhas do INC-2291. Mantenha o exercício executável por um comando documentado no README.
- Use um módulo Go em `app/`. Deixe configuração, inicialização e encerramento em `cmd/`. Agrupe o código de domínio por responsabilidade em `internal/`. Isole SQL, mensageria, telemetria e simulação do gateway nas bordas.
- Mantenha as regras de cálculo independentes de PostgreSQL, AWS e OpenTelemetry. Introduza interfaces pequenas no pacote consumidor quando houver uma dependência a substituir. Evite abstrações genéricas de persistência que escondam os limites da transação.
- Ao alterar contratos, atualize no mesmo trabalho os testes, as migrações pertinentes, o dicionário e os exemplos. Registre o uso relevante de IA em [uso-de-ia.md](docs/uso-de-ia.md), distinguindo sugestões de decisões validadas.

## Go para produção

- Use a versão declarada em `go.mod`, dependências com versões fixadas e `go.sum` versionado. Aplique `gofmt`, execute `go vet ./...` e confira o resultado de `go mod tidy -diff` em `app/`.
- Prefira nomes idiomáticos, tipos explícitos para dinheiro e identificadores, construtores com dependências visíveis e erros de domínio reconhecíveis por `errors.Is` ou `errors.As`. Use `%w` para preservar a causa. Registre o erro uma vez na fronteira responsável.
- Propague `context.Context` como primeiro argumento das operações com I/O. Defina prazos para banco, filas e gateway. Limite conexões, concorrência e tentativas. Retente falhas transitórias com espera exponencial, variação aleatória e limite total.
- Valide a configuração ao iniciar. Ao receber SIGTERM, interrompa novas leituras, conclua ou cancele operações em curso dentro de um prazo e descarregue a telemetria. Toda goroutine deve ter responsável e condição de término.
- Use consultas parametrizadas, valide erros de commit e trate respostas incertas por consulta da chave de negócio. Evite chamadas de rede dentro de transações SQL. Injete relógio e gerador de IDs onde a repetibilidade importar.

## Invariantes financeiros

- Represente dinheiro em centavos com `int64`. Proteja somas e produtos intermediários contra estouro. Rejeite entradas inválidas antes de gravar. Rateie pelos maiores restos com desempate pelo ID estável. Calcule 12% por vendedor sobre os itens e repasse integralmente o frete.
- Exija débitos e créditos positivos e balanceados por movimentação e moeda. Corrija por compensação vinculada à original. Preserve o valor e a regra aplicados por item para reversões.
- Grave lançamentos, saldos, versões, chave de negócio e outbox na mesma transação. Para eventos recebidos, inclua a inbox e confirme a mensagem na fila após o commit. Mesma chave com dados diferentes gera conflito. Releia o saldo após conflito de versão.
- Reserve o saldo antes da solicitação Pix. O Gateway Financeiro agenda e consulta o PSP. O agendamento confirmado mantém a reserva. Timeout exige consulta pela chave original. Liquidação e devolução compartilham uma chave de desfecho exclusiva.
- Use PostgreSQL com os schemas `ledger`, `payout` e `conciliacao`, além de `public.inbox` e `public.outbox`. Restrinja FKs ao próprio schema. Referencie o MDM e o destino Pix por identificadores opacos.

## Observabilidade

- Use OpenTelemetry para traces e métricas. Emita logs estruturados com `log/slog` e exporte-os pelo pipeline OTLP. Defina serviço, versão e ambiente. Propague contexto W3C nas mensagens e preserve a correlação pela outbox. Registre operação, resultado, duração, `trace_id` e `span_id` quando disponíveis.
- Instrumente confirmação, split, gravação, publicação, consumo, reserva e desfecho. Use histogramas para duração em segundos, contadores para operações e falhas, e medidores para atrasos e reservas pendentes. Conte efeitos financeiros confirmados após o commit e meça tentativas separadamente.
- Limite dimensões de métricas a conjuntos pequenos como operação, resultado e fonte. Exclua IDs individuais dos rótulos. Exclua de logs, spans e erros documentos, chaves Pix, segredos, DSNs e mensagens integrais.
- A indisponibilidade da telemetria deve preservar o processamento financeiro. Limite filas de exportação, trate falhas de envio e mantenha a auditoria no ledger. Siga os [indicadores operacionais](docs/05_platform/capacidade-e-dimensionamento.md).

## Ambiente local e migrações

- Use Podman sem privilégios de administrador com o provedor `podman-compose`. Valide `podman compose version` e configure o socket de usuário do Podman para Testcontainers. O Compose deve iniciar a aplicação e a stack LGTM por padrão.
- Use a imagem oficial `docker.io/library/postgres` para o banco e use o Floci (`docker.io/floci/floci`) para SNS e SQS. Execute o emulador sem token de licença e sem montar o socket do Podman. Configure endpoints locais explícitos, região e credenciais AWS fictícias para os clientes. Falhe ao iniciar em modo local se o endpoint for externo ou estiver ausente.
- Mantenha segredos fora do Git. Documente variáveis com valores fictícios em `.env.example`. Fixe versões de imagens, limite portas publicadas ao loopback e use verificações de prontidão. Reserve a limpeza de volumes para uma ação explícita.
- Mantenha uma única sequência de migrações SQL versionadas. Use o mesmo executor em Compose, CI e Testcontainers. Serialize execuções e interrompa a inicialização da aplicação em caso de falha. Crie uma nova migração para corrigir uma versão aplicada. Mantenha dados de demonstração separados do DDL.

## Testes e critérios de entrega

| Nível | Fronteira | Evidência mínima |
|---|---|---|
| Unidade | Regras Go sem dependências externas | Rateio, arredondamento, estouro, conservação, estados, prazos e transições inválidas. |
| Integração | Adaptador com dependência real em Testcontainers | Migrações, rollback transacional, unicidade, versão concorrente, entrega SNS → SQS, reentrega e fila de mensagens mortas. |
| Componente | Aplicação iniciada pelas entradas reais com PostgreSQL, Floci e gateway simulado | Um crédito por pagamento, saldo e extrato corretos, reserva concorrente, timeout, recuperação e uma única saída. |

- Use `testing`, subtestes por cenário e testes de propriedades para rateio. Em concorrência, sincronize o início com barreiras e valide o estado persistido. Para fluxos assíncronos, espere uma condição verificável com prazo definido.
- As suítes isoladas criam recursos exclusivos, usam portas dinâmicas e registram limpeza com `t.Cleanup` ou equivalente. Reutilize os scripts de provisionamento. Uma dependência obrigatória ausente deve falhar na suíte solicitada.
- Execute os testes afetados, inclua `-race` nas verificações concorrentes e rode o fluxo completo antes de declarar uma entrega integrada. Descreva os comandos executados, resultados e lacunas. Atualize o README com execução, escolhas, simplificações frente à RFC e próximos passos.

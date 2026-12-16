# Repasse 2.0 — Capacidade e operação

O dimensionamento parte dos anexos A, B e E do desafio. As estimativas abaixo orientam o teste. As metas são propostas para negociação com Produto, SRE e o provedor.

## O que significa o pico

| Grandeza | Cálculo | Estimativa |
|---|---|---:|
| Pedidos por segundo em um dia médio | 610.000 / 86.400 | 7,06 |
| Média em dia útil | 610.000 × 1,15 / 86.400 | 8,12 |
| Média na Black Friday de 2025 | 4.100.000 / 86.400 | 47,45 |
| Hora de maior concentração informada | 4.100.000 × 9% / 3.600 | 102,5 pedidos/s |
| Vendedores envolvidos por segundo nessa hora | 102,5 × 1,6 | 164 participações/s |
| Itens por segundo nessa hora | 102,5 × 2,7 | 276,75 itens/s |
| Vendedores que usariam Pix por dia | 38.000 × 25% | 9.500 |
| Pedidos com estorno por dia médio | 610.000 × 4,2% | 25.620, dos quais cerca de 15.628 parciais |
| Chargebacks por safra diária de compras | 610.000 × 34% de cartão × 0,6% | Cerca de 1.244 ao longo da janela de disputa |

A hora de pico descreve compras. As confirmações podem se concentrar em outros horários, sobretudo em lotes. Para converter a estimativa de adesão em 9.500 saques diários, assumimos uma solicitação por participante. Medir frequência e concentração no piloto. A participação dos maiores vendedores no GMV não determina sua participação no número de transações.

## Quanto um pagamento escreve

Para estimar a carga inicial, considerar um pagamento por pedido, uma alocação por item e duas adicionais para comissão e frete. Assumir um lançamento por alocação, mais o débito de recebíveis. A conta do vendedor pode receber vários lançamentos. Nesta estimativa conservadora cada lançamento atualiza uma linha de saldo.

| Trabalho por confirmação | Média por pedido | Por segundo na hora de referência |
|---|---:|---:|
| Pagamento e movimentação | 2 | 205 |
| Alocações | 4,7 | 482 |
| Lançamentos | 5,7 | 584 |
| Atualizações de conta | 5,7 | 584 |
| Inbox e outbox | 2 | 205 |
| **Total aproximado** | **20,1 alterações de linha** | **2.060** |

Essas alterações compõem uma transação de split. Índices, log de transação, confirmação de publicação, liquidação, liberação, saques e reversões geram trabalho adicional. Com 3.000 confirmações/s seriam cerca de 60.300 alterações de linha/s só no split. Confirmar com Produto e SRE a operação contada, o intervalo de pico e a previsão de crescimento antes de escolher a capacidade do banco.

Mantida a média de 2025 por cinco anos, teríamos cerca de 1,11 bilhão de pedidos e 6,35 bilhões de lançamentos só de split. Medir bytes por lançamento e índices com uma amostra realista. A 300 bytes por lançamento com índices, hipótese de teste, seriam cerca de 1,9 TB decimais antes das outras operações, réplicas e backups. Ensaiar consulta e restauração do histórico antes de adotar particionamento temporal.

## Ensaio de capacidade

1. Reproduzir uma hora a 103 confirmações/s, depois rajadas de 2 e 5 vezes essa taxa. Em ambiente isolado, aumentar progressivamente até 3.000 confirmações/s ou até a saturação. Registrar a primeira taxa que viola os objetivos. Essas cargas são cenários de teste.
2. Incluir pedidos com sete vendedores (p99), acessos repetidos às mesmas contas, duplicatas, estornos parciais, saques concorrentes e uma execução da conciliação. Medir a espera nas contas globais e os conflitos de versão por tipo de conta.
3. Suspender o consumidor, perder a confirmação do PSP e reiniciar o publicador após o envio. Medir o tempo para drenar as filas, reconstruir saldos e conferir extratos. Se houver saturação, investigar a causa antes de ampliar consumidores ou subdividir contas.
4. Comparar o uso do Caixa com a linha de base de CPU p95 de 68% em dia comum. O piloto consome eventos e exportações. Interromper a extração se houver degradação atribuível a ela.

## Objetivos e resposta

| Indicador proposto | Medição e ação |
|---|---|
| Saldo disponível em 99,9% das consultas válidas no mês | Medir respostas com posição confirmada. Em falha de leitura consistente, sinalizar indisponibilidade e suspender autorizações afetadas. |
| 99% dos splits visíveis em até 5 s no mês | Da confirmação na origem à primeira leitura possível no ledger. Medir atraso de transporte e tempo de gravação separadamente. Conferir eventos faltantes com a origem. |
| 99% dos Pix aceitos com confirmação financeira em até 30 s no mês | Da reserva ao retorno final de sucesso. Incluir falhas e resultados desconhecidos no denominador. Ajustar com o SLA do PSP. |
| Conciliação diária das duas fontes | Conferir a data e a completude de cada extrato. Se a fonte esperada faltar, avisar a Controladoria e manter as parcelas afetadas pendentes. |
| Nenhum débito ou crédito duplicado, saldo negativo por saque ou lançamento desequilibrado | Interromper o fluxo afetado na primeira ocorrência, preservar evidências e acionar Pagamentos, SRE e Controladoria. |

OpenTelemetry correlaciona operação, mensagem e retorno por identificador opaco. No Prometheus, agregar por operação, estado e fonte. No Grafana, acompanhar latência, tentativas, fila de mensagens mortas, idade e valor das reservas e diferenças em aberto. Manter identificadores individuais nas consultas de investigação para limitar a cardinalidade das métricas.

No plantão compartilhado com Checkout, propomos acionar Pagamentos se a idade da mensagem mais antiga ficar acima de 60 s por cinco minutos ou se uma reserva de resultado desconhecido superar 15 minutos. Inspecionar o consumidor e consultar o gateway antes do replay. Em indisponibilidade do banco, interromper novas ordens, recuperar a base e confrontar as operações em trânsito com os extratos. Medir em ensaio a meta de retomada em 30 minutos e exigir recomposição de toda operação confirmada antes de reabrir saques.

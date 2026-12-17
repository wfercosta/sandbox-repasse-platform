# RFC 0001 — Repasse 2.0

**Rascunho para revisão · 13/12/2026 · Domínio de Repasse e Remuneração**

## 1. Resumo

Proponho registrar a participação de cada vendedor na confirmação do pagamento e permitir saques Pix sob demanda assim que o saldo estiver liberado. O ledger registra cada efeito financeiro em partidas dobradas. O Gateway Financeiro executa o agendamento e acompanha a transferência. Na Black Friday, a proposta é habilitar até 200 vendedores por etapas, com expansão condicionada à conciliação e à segurança dos saques.

## 2. Contexto e problema

O Monolito Caixa calcula o repasse à noite, atualiza o saldo em `seller_accounts` e paga por TED em D+30. A Controladoria cruza extratos em planilhas. Cerca de 0,4% dos 38 mil vendedores têm divergências mensais, com R$ 180 mil em ajustes. Três dos 50 maiores saíram em dois trimestres citando o prazo de recebimento.

No INC-2291, a reexecução do fechamento repetiu créditos já gravados. No piloto Pix, uma nova chave por tentativa permitiu repetir transferências de resultado incerto. A exposição foi de R$ 412 mil para 1.180 vendedores. A [revisão do incidente](../04_incidents/revisao-inc-2291.md) detalha os controles necessários e os [fluxos do Caixa](../04_incidents/fluxos-caixa.md).

## 3. Objetivos e fora de escopo

O vendedor deve ver a parcela a liberar logo após o pagamento, consultar o extrato e sacar o disponível a qualquer hora, inclusive nos fins de semana. A Controladoria deve reconstruir cada saldo por cinco anos.

O lançamento inicial cobre os pagamentos elegíveis do piloto. Ficam para depois a migração integral do histórico, a expansão aos demais vendedores, a interface de parâmetros e a automação de cobrança de dívidas. A gestão cadastral e a execução bancária pertencem aos respectivos domínios parceiros.

## 4. Premissas, ambiguidades e riscos

| Questão | Premissa de trabalho e consequência |
|---|---|
| Produto comunicou o Pix aos 200 maiores vendedores | Oito semanas permitem uma ativação gradual. Produto precisa comunicar a elegibilidade por pedido e a alternativa de TED. |
| SRE congela o Caixa três semanas antes da campanha | Temos cinco semanas para implantar e testar a exclusão de pedidos migrados do fechamento e dos pagamentos antigos. A impossibilidade de exclusão bloqueia dinheiro real. |
| Saldo em tempo real e exigência do CFO | Medimos o atraso desde a confirmação externa. Após a gravação, consulta e saque usam a mesma posição confirmada. Em caso de dúvida sobre essa posição, suspendemos o saque. |
| Liquidação e prazo comercial | Preservamos a conciliação como condição adicional à entrega mais sete dias. Se o PSP liquidar depois, o vendedor espera mais. Produto e Tesouraria precisam validar esse efeito por meio de pagamento. |
| Dependências externas | Pressupomos eventos identificáveis de pagamento e entrega, referência estável de destino Pix e consulta por chave no gateway. Testamos esses contratos antes de ativar a primeira turma. |

## 5. Requisitos e invariantes

| Requisito | Critério de aceite |
|---|---|
| RF01 · Split | A soma dos líquidos, da comissão e do frete fecha com o pagamento até o centavo. |
| RF02 e RF05 · Saldo e extrato | O vendedor vê a liberar, disponível, bloqueado e reservado para saque. Cada lançamento identifica a operação, a data e o pedido ou saque de origem. |
| RF03 · Pix | A reserva é atômica, nunca torna o disponível negativo e admite um único desfecho. |
| RF04 · Reversões | Estornos por item e chargebacks preservam o lançamento original e o limite reversível. |
| RF06 · Conciliação | Cada fonte é conferida diariamente. Toda diferença tem registro e responsável. |

Os requisitos não funcionais abrangem visibilidade do saldo (RNF01), integridade e idempotência (RNF02 e RNF06), capacidade (RNF03), retenção e privacidade (RNF04 e RNF05). Cada movimentação equilibra débitos e créditos na mesma moeda. A soma dos lançamentos de uma conta deve reproduzir seu saldo. Qualquer violação exige contenção e investigação.

## 6. Arquitetura proposta

O [diagrama de contexto](diagrama-C4%20-%20N1.drawio.png) situa o domínio entre Pedidos, Pagamentos, Vendedores, Logística, Gestão de Pessoas (MDM) e Gateway Financeiro. O MDM mantém o cadastro. Logística informa entregas por item. O gateway centraliza provedores, destinos Pix, agendamentos, consultas e extratos.

![C4 nível 2 — Contêineres de Repasse e Remuneração](diagrama-C4%20-%20N2.drawio.png)

| Componente | Responsabilidade e execução |
|---|---|
| Contas e Movimentações | Serviço Go no EKS. Processa os eventos, mantém o ledger, atende saldo e extrato e controla reservas e resultados dos saques. |
| Conciliação Financeira | Serviço Go no EKS. Confere extratos e lançamentos, acompanha divergências e publica o resultado. Ajustes passam pelo serviço de contas. |
| Notificações e Publicação | Publica as mensagens da outbox no SNS ou em filas SQS. A proposta do diagrama usa Lambda e agendamento por EventBridge. Se a plataforma não os oferecer, o mesmo publicador roda como processo no EKS, com tarefas periódicas via CronJob. |

O Argo CD distribui as cargas do EKS. O Aurora PostgreSQL do domínio é independente do primário do Caixa. Os eventos chegam por filas dedicadas a cada consumidor. A solicitação de saque segue por SQS ao gateway. O armazenamento compartilhado simplifica a transação financeira e exige disciplinar permissões e migrações. [ADR de arquitetura](../02_adr/0003-arquitetura-e-mensageria.md)

## 7. Modelo de dados

| Schema | Registros e vínculos |
|---|---|
| `ledger` | Um pagamento identificado por provedor e referência gera alocações por item, comissão e frete. A movimentação agrupa lançamentos imutáveis nas contas. A alocação registra os marcos da liberação. Definições e valores versionados preservam o cálculo aplicado. |
| `payout` | O saque referencia a conta, a reserva e a configuração Pix vigente. O histórico de eventos distingue o resultado do agendamento da confirmação da transferência. |
| `conciliacao` | Cada execução reúne itens por fonte e data. Um item referencia os lançamentos comparados e as divergências encontradas. |
| `public` | Uma outbox compartilhada identifica cada mensagem. A inbox registra o consumo único por consumidor, origem e mensagem. |

Valores monetários usam inteiros em centavos. As chaves estrangeiras ficam dentro de cada schema. Entre schemas, a aplicação valida referências lógicas. A versão de cada conta ordena o extrato e protege contra gravações concorrentes. O [modelo detalhado](modelo-de-dados.md) contém os diagramas, dicionários, contas e domínios fechados.

## 8. Fluxos críticos

### 8.1 Confirmação de pagamento e split

O serviço valida o total dos itens e do frete contra o valor confirmado. Uma diferença suspende o crédito daquele pagamento para investigação. A comissão vigente é de 12% sobre os itens de cada vendedor. O frete pertence integralmente à transportadora.

Para cada vendedor, calculamos a comissão em centavos com aritmética inteira e arredondamos meio centavo para cima uma vez sobre o subtotal. Para dividir um total por pesos, tomamos a parte inteira de cada cota e distribuímos os centavos restantes por ordem decrescente das frações, com desempate pelo identificador estável do item em ordem crescente. Os pesos devem ser não negativos e sua soma positiva. Guardamos a comissão rateada por item para futuras reversões.

| Pedido 8812 | Itens ou frete | Comissão | Crédito líquido |
|---|---:|---:|---:|
| Vendedor A | R$ 59,90 | R$ 7,19 | R$ 52,71 |
| Vendedor B | R$ 140,10 | R$ 16,81 | R$ 123,29 |
| Transportadora | R$ 23,47 | R$ 0,00 | R$ 23,47 |

O débito de R$ 223,47 em Recebíveis do PSP equilibra os créditos de R$ 176,00 a liberar, R$ 24,00 para a Tramo e R$ 23,47 de frete. A liquidação posterior transfere o recebível para a conta bancária.

Por exemplo, se os itens de A custarem R$ 29,95 cada, cada um responde por 359,5 centavos dos 719 de comissão. O item de menor identificador recebe o centavo residual. As comissões ficam em R$ 3,60 e R$ 3,59. Se apenas o primeiro item for devolvido, o estorno reverte R$ 26,35 do vendedor e R$ 3,60 da Tramo.

**Liberação.** A entrega e a conciliação podem chegar em qualquer ordem. Quando ambas estiverem registradas, vale a data mais tardia entre entrega mais sete dias e conciliação. A rotina de liberação reavalia o remanescente por item dentro da transação. Para uma entrega em D+5, o saldo fica disponível em D+12 se a conciliação já tiver ocorrido. Se a conciliação ocorrer em D+14, a liberação também ocorre em D+14.

**Retenção.** Para vendedores com menos de 90 dias, propomos calcular os 10% sobre cada nova parcela disponibilizada, uma única vez, e bloqueá-los por 30 dias na mesma transação. Em R$ 88,00, ficam R$ 79,20 disponíveis e R$ 8,80 bloqueados. A idade vem de Gestão de Vendedores na data da liberação. Ao vencer o prazo, liberar somente a parte livre de disputa. Risco precisa validar a base e o marco da contagem.

### 8.2 Saque Pix

Contas e Movimentações valida o titular e a configuração do destino, exige valor positivo e reserva o valor em uma única transação com a solicitação e a outbox. Dois saques simultâneos de R$ 800 sobre R$ 1.000 permitem uma única reserva. O publicador encaminha a solicitação. O Gateway Financeiro executa o agendamento e usa a mesma chave de saque no PSP em todas as tentativas.

| Resultado | Ação |
|---|---|
| Agendamento confirmado | Preservar a reserva até o desfecho da transferência. |
| Agendamento recusado por configuração inválida ou rejeição definitiva do Pix | Devolver a reserva ao disponível por compensação, respeitando eventuais bloqueios supervenientes. |
| Transferência confirmada | Liquidar a reserva contra a conta bancária uma vez. |
| Timeout ou resultado desconhecido | Manter a reserva. O gateway consulta o PSP pela chave original com intervalos crescentes. Escalar pendências e conferir o extrato antes de qualquer nova ordem. |

### 8.3 Estorno e chargeback

Até sete dias após a entrega, o estorno reverte o líquido do item e sua comissão original contra recebíveis ou banco, conforme a liquidação. No pedido 8812, devolver todos os itens de A reverte R$ 52,71 do vendedor e R$ 7,19 da Tramo. O frete só é revertido quando a devolução o inclui. Para devoluções parciais, limitar o total ao remanescente de cada item e usar o rateio registrado.

Uma disputa de cartão pode chegar até 180 dias após a compra. Bloquear a parcela contestada ainda em poder da Tramo, evitando novo bloqueio de montantes já retidos. Em caso de vitória, restaurar a situação aplicável ao valor. Em caso de perda, registrar a reversão. Se o recurso já saiu, suspender novos saques do vendedor e abrir uma ocorrência para a Controladoria cobrar a diferença. Compensar repasses futuros depende de autorização contratual e registro auditável.

### 8.4 Conciliação

Diariamente, comparar recebíveis, liquidações e saques com o PSP e o banco por referência, moeda e valor. Aceitar liquidações agrupadas quando a soma dos vínculos fechar. Controlar a completude dos extratos antes de tratar ausências. A Controladoria acompanha duplicidades, pendências e diferenças até a resolução. A chave da ocorrência identifica a fonte, o registro e o tipo de diferença para impedir ajustes repetidos. Um ajuste autorizado gera movimentação compensatória identificável.

## 9. Consistência, idempotência e modos de falha

O split grava pagamento, alocações, movimentação, lançamentos, saldos e mensagens na mesma transação. Cada operação compara a versão das contas ao gravar. Conflitos desfazem o conjunto e exigem releitura. O extrato e a posição de saque usam o primário. Repetir a chave com os mesmos dados recupera o resultado. Dados diferentes com a mesma chave geram conflito.

O publicador reserva a mensagem por prazo limitado e confirma a publicação com o token da reserva. Uma queda após o envio pode repetir a entrega. A inbox e os efeitos do consumidor são gravados juntos. A fila só recebe confirmação após o commit. Falhas persistentes seguem para fila de mensagens mortas e reprocessamento pela mesma chave. Um evento recebido antes do pagamento fica pendente de reprocessamento.

No saque, o ledger usa `saque:{id}:reserva` e `saque:{id}:desfecho`. Liquidação e devolução disputam a mesma chave final. O histórico guarda retornos tardios. Contradições seguem para investigação. O efeito único no PSP depende do prazo de validade e do escopo da chave externa. [ADR de consistência](../02_adr/0001-consistencia-e-publicacao.md)

## 10. Capacidade, SLOs e observabilidade

A hora mais carregada informada teve 369 mil pedidos, média de 102,5 pedidos/s. Os 3.000 TPS do memo são uma hipótese de teste cuja unidade precisa de confirmação. Mediremos pedidos, transações, lançamentos e mensagens separadamente, incluindo contenção nas contas globais.

Propomos 99,9% de disponibilidade mensal para leitura de saldo, 99% dos splits visíveis em até 5 s desde a confirmação e 99% dos Pix aceitos com confirmação financeira em até 30 s. Resultados desconhecidos contam como atraso. OpenTelemetry correlaciona fluxos, Prometheus agrega indicadores e Grafana expõe painéis. Qualquer duplicidade ou desequilíbrio interrompe o fluxo afetado. [Dimensionamento e resposta operacional](../05_platform/capacidade-e-dimensionamento.md)

## 11. Segurança e LGPD

O serviço valida a autorização sobre o vendedor a cada consulta e saque. O gateway resolve o destino Pix por referência. Identificadores opacos ainda exigem proteção. Restringir permissões por serviço, cifrar tráfego e armazenamento, rotacionar segredos e registrar alterações de destino, parâmetros e ajustes com autor e motivo. Logs e traces usam correlação opaca e excluem documentos, chaves Pix e conteúdo integral de mensagens.

Para uma solicitação de exclusão, o MDM valida a identidade e localiza vínculos. O DPO define o que deve ser preservado e por quanto tempo. Remover ou anonimizar dados dispensáveis nas cópias operacionais, limitar o acesso ao histórico financeiro e registrar a resposta ao titular. Preservar a trilha financeira por cinco anos conforme o requisito do case. Reaplicar exclusões após restauração de backup e revisar a destinação ao fim da retenção.

## 12. Migração e rollout

Executar o novo cálculo em paralelo, comparar resultados e transferir a responsabilidade por novos pagamentos elegíveis em lotes de vendedores. O Caixa conclui os pedidos anteriores. A expansão exige exclusividade de processamento e conciliação comprovadas. [Plano de entrega e migração](../03_delivery/plano-entrega-migracao.md)

## 13. Alternativas consideradas

| Alternativa | Decisão e consequência |
|---|---|
| Ampliar o Caixa | Evita criar infraestrutura, mas aumenta a carga e acopla o lançamento ao congelamento do legado. |
| Sete serviços com Kafka e event sourcing completo | Adiar pelo custo operacional e pelas transações distribuídas. A equipe pode reavaliar após medir os gargalos. |
| Três componentes e Aurora compartilhado | Favorece atomicidade e operação com o time disponível. Exige controle de contenção e coordenação de mudanças no banco. |

## 14. Riscos e decisões pendentes

Antes do piloto, Produto aprova o recorte e a comunicação, Risco valida a retenção, Tesouraria e Controladoria aprovam a política de recuperação e o DPO valida o procedimento de exclusão. O time técnico confirma o contrato do PSP, inclusive consulta após timeout, e demonstra a exclusão mútua com o Caixa. Na ausência de garantias para um grupo, manter o fluxo vigente para seus pedidos. [ADR de escopo](../02_adr/0002-escopo-black-friday.md)

## 15. Referências

Enunciado *Case Staff Engineer — Repasse 2.0*, seções 2 a 4 e anexos A a E. O [índice de documentos](../../README.md) reúne os registros de decisão, o plano de entrega, a revisão do incidente e a recomendação executiva.

# ADR 0003 — Limites dos serviços e mensageria

**Proposta para revisão · Pagamentos e Plataforma**

## Contexto

A equipe tem seis engenheiros. Dois conhecem o Caixa em profundidade e nenhum operou Kafka em produção. O plantão é compartilhado com Checkout. O Tech Lead propõe sete serviços, Kafka e event sourcing completo. O MSK está em beta interno e a plataforma ainda não oferece SLA para ele.

## Decisão

Manter três componentes em Go. Contas e Movimentações concentra split, saldos, extrato, estornos e controle de saques. Conciliação Financeira compara fontes internas e externas. Notificações e Publicação entrega mensagens da outbox. O Gateway Financeiro executa o agendamento Pix.

Usar Aurora PostgreSQL dedicado ao domínio. Contas e lançamentos ficam no mesmo schema. Payout e conciliação têm schemas próprios e referências lógicas entre eles. A gravação da reserva e do saque usa a mesma transação. A conciliação solicita ajustes ao responsável pelo ledger.

Distribuir eventos via SNS com filas SQS por consumidor e comandos de saque via fila dedicada. Executar os serviços no EKS com GitOps. Confirmar com Plataforma a disponibilidade de Lambda e EventBridge desenhados no C4. Se necessário, executar o publicador e os agendamentos no EKS.

## Alternativas

| Opção | Benefício | Custo relevante |
|---|---|---|
| Estender o Caixa | Reaproveita o fluxo de pedidos e o conhecimento da equipe. | Escreve no primário já pressionado e reduz a janela para alterações. |
| Sete serviços com Kafka | Permite evolução e reprocessamento independentes por consumidor. | Exige operar contratos, partições, projeções e recuperação distribuída antes do pico. |
| Três componentes com SNS/SQS | Preserva o limite transacional e permite escalar o processamento assíncrono. | O banco compartilhado exige coordenação e o replay depende da retenção e do histórico do domínio. |

## Consequências

Convidar o Tech Lead a testar a hipótese de escala com o mesmo volume, distribuição de pedidos e falhas de publicação. Reavaliar a separação se houver contenção sustentada após ajustes no banco ou necessidade comprovada de reconstruir várias projeções independentes. A separação física exigirá rever a transação de saque e a mensageria por banco. [Plano de medição](../05_platform/capacidade-e-dimensionamento.md)

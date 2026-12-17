# Plano de entrega e migração — Repasse 2.0

**Horizonte de oito semanas · Proposta para revisão**

## Decisão de lançamento

Ativar Pix sob demanda em grupos de 5, 25 e até 200 vendedores, com expansão condicionada à evidência operacional. Os limites são cumulativos. Entram vendedores com ao menos 90 dias, destino validado e posição conciliada. Exigir suporte a bloqueio por disputa, estorno parcial, conciliação diária e consulta do resultado do Pix antes da primeira saída real.

O Caixa paga por TED os valores anteriores ao corte e os pedidos inelegíveis. Adiar a conversão integral do estoque, a cobrança automática de dívida, a interface de parâmetros e a entrada de vendedores sujeitos à retenção preventiva. [ADR de escopo](../02_adr/0002-escopo-black-friday.md)

## Sequência de entrega

Organizar três duplas. Um sênior e um pleno cuidam de ledger e concorrência. Outro sênior e um pleno assumem Caixa e migração. O terceiro pleno e o júnior trabalham no gateway, na conciliação e nos testes com revisão do sênior do ledger. Distribuir os dois conhecedores do Caixa entre migração e ledger. SRE, Checkout e Controladoria participam dos ensaios de interrupção.

| Semana | Entrega e critério de saída |
|---|---|
| 1 | Medir, com dados exportados, a cobertura de carrinhos mistos e o tempo de liquidação. Acordar elegibilidade, limites financeiros, eventos, prazo de deduplicação e consulta de status com Produto, Risco, Tesouraria e gateway. |
| 2 | Implementar a seleção do responsável por pagamento, a exclusão no Caixa e o mecanismo de interrupção. Testar reentrega e indisponibilidade da seleção com saídas externas desativadas. |
| 3 | Exercitar split, reversões e liberação em paralelo. Comparar por pedido e beneficiário com o cálculo independente da Controladoria. Testar reservas e respostas perdidas no simulador. |
| 4 | Ensaiar a virada e a reversão. Testar carga, confronto dos dois extratos, recuperação e repetição concorrente. Demonstrar que a mesma obrigação não chega à TED e ao Pix. |
| 5 | Implantar e validar no Caixa todas as alterações necessárias, inclusive controles de ativação e exclusão de reprocessamentos. Registrar a versão e o ponto de corte antes do congelamento. |
| 6 | Iniciar o grupo de 5 com pedidos elegíveis. Acompanhar lançamentos e reservas diariamente. Validar uma liberação e um saque reais assim que transcorrer o prazo de entrega mais sete dias. |
| 7 | Expandir para 25 somente se houver saques efetivos já conciliados e os critérios abaixo forem cumpridos. Treinar o plantão compartilhado e confirmar a escala da campanha. |
| 8 | Decidir a expansão até 200 com Produto, SRE e Controladoria. Se faltar histórico suficiente, manter o último grupo aprovado. Evitar novas viradas durante o pico. |

## Coexistência com o FechamentoDiario

1. **Comparação em paralelo.** Usar eventos existentes e exportações incrementais com marca de progresso. Executar a simulação em ambiente isolado, com publicação e pagamentos externos bloqueados. Evitar varredura dos 1,9 bilhão de pedidos no primário. Comparar também com a regra contratual, pois o arredondamento antigo pode divergir.
2. **Corte por pagamento.** Persistir no fluxo de origem uma escolha única entre Caixa e Repasse 2.0 antes de distribuir o pagamento. A escolha considera versão da configuração, data de corte e todos os vendedores do pedido. Em caso de decisão ausente ou ambígua para pedidos novos, suspender processamento e reconciliar o roteamento. Um pedido misto fica integralmente no Caixa, inclusive comissão e frete.
3. **Exclusividade.** O fechamento, a TED e o piloto Pix antigo respeitam a origem de cada saldo. Desativar o Pix antigo para o grupo migrado e resolver transferências pendentes antes da ativação. Estornos, disputas e reentregas seguem o responsável original mesmo após mudança de grupo. Uma disputa comunicada entre os fluxos impede saques enquanto houver risco de cobrança em duplicidade.
4. **Saldo de abertura.** Fotografar a posição por vendedor no corte, conferir contra o último extrato e preservar o histórico. O novo saldo começa em zero. Na consulta, identificar a origem e o prazo de cada parcela. Somente a parcela disponível do ledger financia Pix.
5. **Após a campanha.** Ampliar por grupos e meios de pagamento. Encerrar novas entradas no Caixa após cobertura completa. Drenar TEDs e manter o tratamento das disputas por até 180 dias desde a última compra, acompanhando casos em aberto até a resolução. Aposentar o fechamento após duas conciliações finais sem diferença, com histórico acessível para auditoria.

## Avanço e reversão

Cada expansão exige dois ciclos diários completos com saques liquidados, nenhuma duplicidade, nenhum saldo negativo por saque, nenhuma divergência inexplicada e recuperação ensaiada. O prazo de entrega pode consumir a janela inteira do piloto. Nessa situação, comunicar a redução de cobertura.

Qualquer dupla liquidação, desequilíbrio contábil ou falha de exclusividade interrompe a expansão e os saques afetados. O plantonista bloqueia novas ordens, isola mensagens ainda sem envio e preserva reservas. O gateway consulta as ordens em trânsito pela chave original. A Controladoria confere extratos e autoriza compensações. Se a exclusão no Caixa continuar confiável, direcionar somente pagamentos futuros ao fluxo legado. Se ela falhar, suspender ambos os caminhos para os pedidos em dúvida.

Para retomar, Pagamentos demonstra a correção com replay isolado, Controladoria confirma os saldos e SRE libera uma turma reduzida. [Indicadores de acompanhamento](../05_platform/capacidade-e-dimensionamento.md)

# ADR 0002 — Escopo de Pix para a Black Friday

**Proposta para revisão · Produto, Pagamentos, Risco e Controladoria**

## Contexto

Produto comunicou o saque Pix aos 200 maiores vendedores. Há oito semanas até a campanha e cinco até o congelamento do Caixa. O piloto anterior, com 300 vendedores, apresentou transferências duplicadas. A Tramo precisa demonstrar que consegue interromper saques e localizar cada valor em trânsito.

## Decisão

Propor ativação progressiva, primeiro com 5 vendedores, depois 25 e por fim até 200. Os números são limites para planejar a operação. Cada expansão depende dos resultados do grupo anterior.

- Incluir vendedores com pelo menos 90 dias de plataforma, cadastro e destino Pix validados e sem pendências financeiras. O tempo de plataforma reduz a exposição até validar a retenção de 30 dias.
- Encaminhar um pagamento inteiro ao ledger quando todos os vendedores estiverem habilitados e o meio de pagamento tiver conciliação validada. Pedidos mistos, anteriores ao corte ou inelegíveis continuam no Caixa.
- Oferecer split, consulta de saldos, extrato, liberação, saque com reserva, bloqueio por disputa, reversões e conciliação diária. Mostrar separadamente os valores em TED e os elegíveis para Pix.
- Adiar a conversão em massa dos saldos antigos, a cobrança automática de dívida, o cadastro administrativo de regras e a expansão irrestrita.

## Alternativas e consequências

Abrir Pix para todos traria maior alcance e concentraria a exposição financeira na semana de maior volume. Adiar todo o lançamento preservaria a rotina atual, com o custo comercial de descumprir a comunicação. O piloto limita a exposição, mas pode deixar vendedores com poucos pedidos elegíveis.

Na primeira semana, Produto deve receber uma simulação de cobertura por vendedor, incluindo carrinhos mistos. Se o benefício previsto for pequeno, renegociar a comunicação antes de ampliar o grupo. Tesouraria deve aprovar os limites de exposição e o tratamento das reservas desconhecidas.

## Critério de revisão

Avançar após dois ciclos diários conciliados, sem duplicidade, saldo negativo por saque ou diferença inexplicada. Bloquear expansão enquanto houver falha nos testes de recuperação ou na exclusão mútua com o Caixa. [Plano de entrega e migração](../03_delivery/plano-entrega-migracao.md)

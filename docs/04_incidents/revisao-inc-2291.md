# INC-2291 — Revisão técnica

**Severidade 1 · 6h40 · R$ 412 mil em duplicidade · 1.180 vendedores**

O incidente começou às 02h10 e foi detectado pela Controladoria às 08h50. Em três semanas, a Tramo recuperou 71% por débitos em repasses futuros. Cerca de R$ 119,5 mil continuavam em cobrança. O relato agrega o impacto dos dois fluxos e impede atribuir um valor preciso a cada um.

## Como a repetição produziu efeito financeiro

**Crédito.** Às 02h40, o plantonista retomou o fechamento após um timeout de banco. O método `creditSellers` já podia ter confirmado os saldos quando `markSettled` ainda não havia gravado a marca de processamento. O pedido voltou a aparecer como pendente. A falha de conexão expôs a separação entre o efeito e a evidência de conclusão.

**Pix.** Às 03h15, o gateway deixou de responder no prazo. O PSP podia ter executado a ordem. O código gerava um UUID novo por tentativa, impedindo o PSP de reconhecer o reenvio. A transferência também precedia o débito local. Duas solicitações concorrentes podiam consumir o mesmo saldo.

O trecho ainda mostra leitura e gravação de saldo sem proteção concorrente explícita, percentuais em `double` e arredondamento independente da comissão e dos líquidos. São riscos adicionais a testar. O relato atribui as duplicidades à reexecução e ao reenvio. [Fluxos do Caixa](fluxos-caixa.md)

## Avaliação das ações aprovadas

| Ação | Parecer |
|---|---|
| Aumentar o timeout de 5 para 30 s | Calibrar com a latência observada. Mesmo após 30 s, consultar a ordem original e manter a reserva até conhecer o resultado. |
| Alertar pela duração do fechamento | Manter e acompanhar também progresso por lote, duplicidades, reservas antigas e diferença entre obrigações e extratos. |
| Exigir duas aprovações para reexecutar | Aplicar como controle temporário para intervenção manual. A unicidade por operação deve proteger inclusive o processamento automático. |
| Criar procedimento de reexecução | Aprovar com critérios de parada, reconciliação prévia e ensaio de falha após commit. |

## Procedimento e verificação

O plantão suspende o lote, registra o intervalo e identifica pedidos, chaves externas e confirmações já persistidas. Pagamentos e Controladoria confrontam as posições com o PSP e o banco. Preservam as ordens incertas, reprocessam somente pendências comprovadas com a mesma chave e registram eventuais correções por compensação.

Antes do piloto, Pagamentos deve demonstrar que uma queda após o crédito e uma resposta perdida após a transferência resultam em um crédito e uma saída. SRE testa o alerta antes da conciliação matinal. Controladoria valida a trilha até o extrato. [ADR de consistência](../02_adr/0001-consistencia-e-publicacao.md)

Fonte do caso e do trecho Java — anexos C e D do enunciado.

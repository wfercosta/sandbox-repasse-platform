# ADR 0001 — Consistência e publicação de eventos

**Proposta para revisão · Pagamentos**

## Contexto

No INC-2291, o Caixa gravou o crédito antes de marcar o pedido como processado. Uma falha nesse intervalo permitiu creditar o mesmo pedido novamente. O piloto Pix também enviou uma segunda ordem após perder a resposta da primeira. As duas falhas exigem controles em fronteiras diferentes.

## Decisão

Usar transações locais no Aurora PostgreSQL, partidas dobradas e uma outbox compartilhada. Cada consumidor registra a mensagem na inbox na mesma transação do efeito financeiro. O banco impõe unicidade por provedor e pagamento, por chave de movimentação e por consumidor, origem e mensagem.

1. Validar o conteúdo e a chave de negócio. Uma repetição idêntica recupera o resultado. Uma chave reutilizada com valor ou destino diferente gera conflito.
2. Gravar os lançamentos, os saldos, a versão das contas e a mensagem juntos. Em caso de conflito de versão, desfazer e reavaliar a operação. Confirmar o consumo na fila após o commit.
3. Publicar por SNS/SQS com identificação estável. O publicador registra a confirmação da fila e retoma reservas de publicação vencidas.
4. Para Pix, reservar o saldo com o saque e a mensagem. O Gateway Financeiro usa a chave do saque no PSP. Um timeout mantém a reserva até a consulta de status ou conciliação. Liquidação e devolução compartilham a chave final do saque.

## Alternativas e consequências

Publicar diretamente depois do commit cria uma janela de perda. Publicar antes permite que uma operação revertida produza efeito externo. Uma transação distribuída dependeria de suporte comum entre banco, fila e PSP. A outbox desloca esse custo para o processamento assíncrono, com possíveis reentregas e atraso mensurável.

O saldo confirmado é consultado no primário. Notificações podem chegar depois. O time monitora a idade das mensagens e das reservas. O prazo de deduplicação no PSP precisa cobrir as retentativas. Uma ordem incerta fora desse prazo exige investigação antes de qualquer reenvio.

## Evidência para aceitar a decisão

Interromper o processo após o commit e após o envio à fila. Reentregar o pagamento em paralelo e simular uma transferência concluída cuja resposta se perdeu. Conferir um único crédito, uma única saída no extrato do PSP e a correspondência entre lançamentos e saldos. [Revisão do INC-2291](../04_incidents/revisao-inc-2291.md)

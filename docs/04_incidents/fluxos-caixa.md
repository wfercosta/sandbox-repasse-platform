# Monolito Caixa — Fluxos anteriores à migração

Anexo à [revisão do INC-2291](revisao-inc-2291.md). Os fluxos ilustram a ordem das operações do Caixa. A marcação de liquidação ocorre em outra transação após o crédito.

O monolito **Caixa** calcula e atualiza o saldo das contas dos vendedores em dois fluxos. No primeiro, uma tarefa diária consulta os pedidos confirmados, calcula a participação de cada vendedor e atualiza seu saldo. A tarefa também calcula e credita a comissão do marketplace.

```mermaid
flowchart LR
    A[Agendador] -->|Gatilho de execução diário| B(Consulta de pedidos confirmados)
    B --> C{Possui pedidos a processar?}

    subgraph ForEachOrder ["Para cada pedido confirmado"]
        direction LR

        D(Obter valor total dos itens)
        D --> P{Possui participações a processar?}

        subgraph ForEachShare ["Para cada participação"]
            direction TB

            E(Obter percentual de participação)
            E --> F(Calcular valor bruto)
            F --> G(Calcular valor líquido)
            G --> H(Buscar conta do vendedor)
            H --> I(Atualizar saldo do vendedor)
        end

        P -->|Sim| E
        I -->|Próxima participação| P
        P -->|Não| J(Calcular comissão da plataforma)
        J --> K(Creditar conta da plataforma)
    end

    C -->|Sim| D
    K -->|Próximo pedido| C
    C -->|Não| Fim([Completo])
```

No segundo fluxo, um piloto permite que o vendedor solicite um saque via Pix. O Caixa consulta o saldo, realiza a transferência se houver recursos suficientes e atualiza a conta após a transferência.

```mermaid
flowchart LR
  A[Solicitação de saque via Pix] --> B(Consulta a conta do vendedor)
  B --> C{Saldo suficiente para o saque?}
  C -->|Sim| D(Transfere para a conta de destino)
  D --> E(Atualiza o saldo da conta)
  C -->|Não| F(Lança erro de saldo insuficiente)
  F --> Fim([Completo])
  E --> Fim([Completo])
```

# Evidências locais de observabilidade

O fluxo validado é o cenário `timeout` do simulador do pedido 8812. Ele reserva o saldo, registra a resposta de agendamento, simula a resposta perdida e conclui por consulta à chave original.

## Evidência reproduzível

Execute `make test-compose`. O teste sobe um projeto Compose isolado, executa a demonstração em banco vazio e consulta os datasources provisionados no Grafana. A validação exige:

- Dashboard `Repasse 2.0` provisionado.
- Série Prometheus de split confirmado.
- Log Loki associado ao `trace_id` impresso pela demonstração.
- Trace correspondente disponível no Tempo.
- Health checks de PostgreSQL, Floci e LGTM aprovados.

O teste falha se algum sinal não estiver disponível. A saída guarda o identificador do trace e o resultado em `artifacts/compose.log`; os relatórios por suíte ficam em `artifacts/`.

## Inspeção manual

Com `podman compose up -d --build` ativo, copie o `trace_id` de `podman compose logs demo` e abra o [dashboard local](http://127.0.0.1:3000/d/repasse/repasse-2-0).

| Sinal | Tela ou consulta | O que verificar |
|---|---|---|
| Métricas | Grafana → Explore → Prometheus; consulte `repasse_operations_total` | Contadores de operação e resultado; também `repasse_outbox_pending`, `repasse_oldest_outbox_seconds` e `repasse_dependency_up`. |
| Logs | Grafana → Explore → Loki; filtre `{service_name="repasse"}` e procure o `trace_id` | Eventos de consumo, publicação e resultado com a correlação do fluxo. |
| Traces | Grafana → Explore → Tempo; pesquise o `trace_id` | Spans de processamento do evento e persistência no PostgreSQL. |

O `trace_id` muda a cada execução. Por isso, a evidência permanente é o teste automatizado e suas consultas, enquanto capturas de tela devem ser feitas durante uma execução e identificadas com o respectivo trace.

## Limite da evidência

Essa verificação demonstra a exportação e consulta local dos sinais pela stack LGTM. Não substitui a definição de alertas, SLOs ou a validação de exporters e retenção no ambiente de produção.

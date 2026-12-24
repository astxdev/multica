# feat(ext): nós de escolha, montar dados e esperar

**Data**: 24/12/2026
**Branch**: astx/fluxos-nos

## O que foi alterado
- **Escolha (switch)**: uma saída por caso, mais "nenhum dos casos". Até 10 casos.
- **Montar dados**: monta um JSON com variáveis; texto que é só uma variável mantém o tipo.
- **Esperar**: segura o ramo por minutos, horas ou dias (até 30 dias). Sobrevive a reinício do servidor.

## Por que foi alterado
Fase 4 do plano (primeira parte): lógica de fluxo sem gastar um agente.

## Arquivos modificados
- `server/internal/ext/flow_nodes.go` — os três nós
- `server/internal/ext/flow_graph.go`, `flow_state.go`, `flow_engine.go` — saídas por caso e execução
- `packages/ext-agents/` — editor, variáveis e importação

## Como testar
1. Fluxo com Escolha em `entrada.tipo`, casos `venda` e `suporte`; rode com `{"tipo": "venda"}`.
2. Só o ramo de venda roda; os outros aparecem como "pulada".

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

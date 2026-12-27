# fix(ext): custo da tarefa pedida por comentário no nó que comentou

**Data**: 27/12/2026
**Branch**: astx/custo-no-que-pediu

## O que foi alterado
- A tarefa acionada pelo comentário do nó "Comentar nas sub-issues" passa a contar nesse nó.
- Cada nó mostra quanto cada agente gastou.

## Por que foi alterado
O agendamento dos artigos aparecia em `analista_de_seo`, e a arte e o vídeo dos fluxos sociais apareciam nos nós de posts e reels.

## Arquivos modificados
- `server/internal/ext/flow_costs.go` — acha o nó pela marca do comentário e devolve o agente
- `server/internal/ext/flow_costs_test.go` — casos de comentário do fluxo e de pessoa
- `packages/ext-agents/costs-api.ts`, `costs-view.tsx`, `costs-api.test.ts` — gasto por agente
- `FORK.md` — regra

## Como testar
1. Abra Fluxos → Custos e um fluxo de SEO: `agendar_artigos` aparece com o custo do agendamento.
2. Abra `analista_de_seo`: a lista por agente mostra o analista e o redator.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? O custo muda de nó; o total dos fluxos não muda.

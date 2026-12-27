# feat(ext): custo por nó dos fluxos

**Data**: 27/12/2026
**Branch**: astx/custos-por-no

## O que foi alterado
- Nova aba "Custos" em Fluxos: custo e tokens por fluxo, por nó, por execução e por modelo.
- O relatório de fluxos passa a contar as sub-issues que os agentes criam.
- A tabela `ext_flow_task_issue` ganha o nó de cada issue.

## Por que foi alterado
Não havia como saber quanto cada nó gastava, e o relatório deixava de fora as sub-issues, onde está a maior parte do consumo.

## Arquivos modificados
- `server/migrations/9049_ext_flow_task_issue_node.{up,down}.sql` — coluna `node_id`, função que acha o nó e preenchimento do histórico
- `server/internal/ext/flow_costs.go` — endpoint `GET /api/ext/flow-costs`
- `server/internal/ext/flow_report.go` — SQL compartilhado, contando sub-issues
- `server/internal/ext/flow_api.go` — rota
- `server/internal/ext/flow_costs_test.go` — teste da atribuição por nó
- `packages/ext-agents/costs-api.ts`, `costs-view.tsx`, `costs-api.test.ts` — a aba
- `packages/ext-agents/flows-page.tsx`, `reports-api.ts`, `reports-view.tsx`, `shared.tsx` — ligação e peças reaproveitadas
- `FORK.md` — documentação

## Como testar
1. Abra Fluxos → Custos.
2. Abra um fluxo: cada nó mostra custo, participação e tokens; a soma dos nós é o total do fluxo.
3. Escolha uma execução no seletor: os valores passam a ser só dela.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco? Sim, a 9049 (roda ao subir o backend).
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? Os valores do relatório de fluxos vão subir, por passar a contar as sub-issues.

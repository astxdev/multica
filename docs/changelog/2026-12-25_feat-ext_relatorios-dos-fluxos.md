# feat(ext): relatórios dos fluxos

**Data**: 25/12/2026
**Branch**: astx/fluxos-relatorios

## O que foi alterado
- Aba "Relatórios" na página Fluxos, com 7, 30 ou 90 dias: custo em US$, tokens, tempo dos agentes, duração média e erros por fluxo, erros por dia e os últimos erros.
- Histórico de tarefas e erros das etapas, que sobrevive a novas tentativas e a "rodar de novo".

## Por que foi alterado
Não havia como saber quanto cada fluxo gasta nem onde falha.

## Arquivos modificados
- `server/migrations/9038`–`9041` — tabelas de histórico, gatilhos e índices
- `server/internal/ext/flow_report.go`, `flow_api.go`
- `packages/ext-agents/reports-api.ts`, `reports-view.tsx`, `flows-page.tsx`
- `packages/views/runtimes/index.ts` — exporta a tabela de preços
- `apps/web/app/[workspaceSlug]/(dashboard)/flows/page.tsx`

## Como testar
1. Rode um fluxo com um nó de agente.
2. Abra Fluxos → Relatórios: a execução aparece com tokens, custo e tempo.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco? Sim, 9038 a 9041.
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

## Limites
- O custo é uma estimativa pela tabela de preços do app; modelos sem preço ficam fora e são listados.
- Do que rodou antes desta mudança, tentativas descartadas não podem ser recuperadas.

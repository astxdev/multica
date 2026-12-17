# feat(ext): registrar entrada, saída e custo excedido por execução

**Data**: 16/12/2026
**Branch**: astx/fase-4-custos

## O que foi alterado
A tela Execuções mostra entrada e saída de cada execução e distingue as interrompidas pelo teto de custo.

## Por que foi alterado
RF-32 e a parte pendente do RF-12 (Fase 4).

## Arquivos modificados
- `server/pkg/agent/claude.go`, `claude_budget.go` — propaga `error_max_budget_usd`
- `server/internal/ext/versions_api.go` — entrada, saída e status derivado
- `packages/ext-agents/versions-*` — exibição
- `FORK.md` — ponto de ligação novo

## Como testar
1. Atribuir ao agente um perfil com teto de custo baixo e rodá-lo (daemon compilado do fork)
2. Em Configurações > Execuções a linha aparece como "custo excedido"

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? (atualizar o daemon nas máquinas)

# fix(ci): corrigir as falhas que deixavam a main vermelha

**Data**: 16/12/2026
**Branch**: astx/fase-2-guardrails

## O que foi alterado
- `daily_task` entrou na limpeza de exclusão de workspace
- Teste de rotas do core passou a conhecer `dailyTasks`
- Fallbacks do mobile ganharam `archived_at` / `archived_by`
- Imagens de serviço do job backend puxadas pelo `mirror.gcr.io` (o Docker Hub recusava o pull)
- Mocks de 4 testes de `packages/views` atualizados (Daily Tasks, exportação, arquivamento)

## Por que foi alterado
CI e Mobile Verify falhavam na main desde as features Daily Tasks e arquivamento. A exclusão de workspace deixava linhas órfãs em `daily_task`.

## Arquivos modificados
- `server/internal/ext/workspace.go` — apaga `daily_task`
- `server/internal/handler/workspace_delete_manifest_test.go` — classifica a tabela
- `packages/core/paths/consistency.test.ts` — rota nova
- `apps/mobile/data/schemas.ts` — campos obrigatórios nos fallbacks

## Como testar
1. Rodar o CI
2. Todos os jobs devem passar

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

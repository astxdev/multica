# feat(ext): limite de execuções paralelas por runtime

**Data**: 16/12/2026
**Branch**: astx/multica

## O que foi alterado
Módulo `server/internal/ext` com feature flags, tabelas `ext_*` e o limite de tasks simultâneas por runtime, aplicado dentro da transação de claim com advisory lock.

## Por que foi alterado
RF-06 de REQUISITOS-n8n. O upstream só limita por agente e por processo do daemon.

## Arquivos modificados
- `server/migrations/9001_*`, `9002_*` — tabelas e índice do fork
- `server/internal/ext/*` — flags, limitador, limpeza por workspace, testes
- `server/pkg/db/generated/ext_dbtx.go` — expõe o DBTX da transação
- `server/internal/service/task.go` — gancho `ClaimGuard` (FORK)
- `server/cmd/server/router.go` — liga o gancho (FORK)
- `server/internal/handler/workspace.go` — limpa as tabelas do fork na deleção (FORK)
- `server/internal/handler/workspace_delete_manifest_test.go` — classifica as tabelas novas (FORK)

## Como testar
1. `cd server && DATABASE_URL=... go test ./internal/ext/`
2. Esperado: com limite 3 e 10 claims simultâneos, exatamente 3 são aceitos

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não, desligado por padrão
- [x] Requer migration de banco? Sim (9001, 9002, aditivas)
- [x] Requer variável de ambiente nova? Sim, `FF_EXT_RUNTIME_LIMITS=true` para ligar
- [ ] Requer comunicar o time?

# feat(ext): adicionar guardrails com aprovação humana e teto de custo

**Data**: 16/12/2026
**Branch**: astx/fase-2-guardrails

## O que foi alterado
Perfis de guardrail por agente e política por workspace, aplicados por hook do Claude Code antes de cada ferramenta. Ações marcadas pausam até alguém aprovar ou negar na nova aba "Guardrails". Teto de custo e de turnos por execução.

## Por que foi alterado
Fase 2 de REQUISITOS-n8n (RF-09 a RF-12).

## Arquivos modificados
- `server/migrations/9003_*` a `9005_*` — tabelas e índices
- `server/internal/ext/guardrail*.go` — regras, decisão, endpoint do hook e API
- `server/internal/handler/*.go`, `server/cmd/server/router.go` — ganchos (FORK)
- `packages/ext-agents/*` — aba "Guardrails"
- `docker-compose.ext.yml`, `deploy/ext/env.example`, `FORK.md` — flag e documentação

## Como testar
1. Subir o backend com `FF_EXT_GUARDRAILS=true`
2. Configurações > Guardrails > criar os perfis prontos e atribuir "Somente leitura" a um agente
3. Pedir ao agente para editar um arquivo: a edição é bloqueada e aparece no histórico

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não, desligado por padrão
- [x] Requer migration de banco? Sim (9003 a 9005, aditivas)
- [x] Requer variável de ambiente nova? Sim, `FF_EXT_GUARDRAILS=true` para ligar
- [ ] Requer comunicar o time?

## Limitações
- Só runtime Claude Code
- Teto de custo encerra a task como `failed`, sem status próprio (RF-12 parcial)

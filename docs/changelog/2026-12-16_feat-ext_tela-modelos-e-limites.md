# feat(ext): adicionar tela de modelos e limites nas configurações

**Data**: 16/12/2026
**Branch**: astx/multica

## O que foi alterado
Nova aba "Modelos e limites" nas Configurações do app web: catálogo de modelos, modelo por agente e limite de execuções paralelas por runtime.

## Por que foi alterado
RF-01, RF-02, RF-04 e RF-06 de REQUISITOS-n8n tinham só a API; faltava a interface.

## Arquivos modificados
- `packages/ext-agents/*` — pacote novo: schemas, chamadas à API e a aba
- `packages/core/api/client.ts` — método `extRequest` (FORK)
- `apps/web/app/[workspaceSlug]/(dashboard)/settings/page.tsx` — injeta a aba (FORK)
- `apps/web/next.config.ts`, `apps/web/app/globals.css`, `apps/web/package.json` — registro do pacote (FORK)
- `Dockerfile.web` — copia o manifesto do pacote (FORK)
- `pnpm-lock.yaml` — novo workspace

## Como testar
1. Subir o servidor com `FF_EXT_MODEL_GATEWAY=true` e `FF_EXT_RUNTIME_LIMITS=true`
2. Como owner/admin, abrir Configurações > Modelos e limites
3. Cadastrar um modelo, atribuir a um agente Claude Code, definir um limite e recarregar: os valores persistem

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não, a aba só aparece com as flags ligadas
- [ ] Requer migration de banco? Não
- [ ] Requer variável de ambiente nova? Não além das flags já existentes
- [ ] Requer comunicar o time?

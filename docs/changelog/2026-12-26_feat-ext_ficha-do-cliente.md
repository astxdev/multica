# feat(ext): ficha do cliente e leitura da marca pelos agentes

**Data**: 26/12/2026
**Branch**: astx/clientes-ficha

## O que foi alterado
Tela "Clientes" no Multica com marca, pastas do Drive, arquivos de marca, catálogo editorial e chave por cliente. API `/api/ext-brand` compatível com a da plataforma ASTX. Importador a partir do backup do banco da plataforma.

## Por que foi alterado
Fase 1 da saída da plataforma ASTX: os agentes passam a ler os dados do cliente no próprio Multica.

## Arquivos modificados
- `server/internal/ext/client/` — regras e validações
- `server/internal/ext/client_store.go`, `client_api.go`, `client_agent_api.go` — banco, API da equipe e API dos agentes
- `server/migrations/9043_*` a `9048_*` — tabelas e índices `ext_client*` e `ext_catalog_item`
- `server/internal/ext/{api,flags,workspace}.go`, `server/cmd/server/{router,ext_clients}.go` — ligação
- `packages/ext-agents/clients-page.tsx`, `clients-api.ts` — tela
- `packages/core/api/client.ts` — envio de arquivo para `/api/ext`
- `apps/web/app/[workspaceSlug]/(dashboard)/clients/page.tsx` — rota
- `deploy/ext/import-astx.py` — importador

## Como testar
1. Ligar `FF_EXT_CLIENTS=true` e rodar as migrations.
2. Criar um cliente, gerar a chave e chamar `GET /api/ext-brand/media-folders` com ela.
3. A resposta traz só as pastas daquele cliente.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco?
- [x] Requer variável de ambiente nova? (`FF_EXT_CLIENTS`; `MULTICA_PUBLIC_URL` para os links)
- [ ] Requer comunicar o time?

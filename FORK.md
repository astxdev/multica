# FORK.md

O que este fork (astx) acrescenta ao Multica e onde ele encosta no código do upstream. Consulte antes de fazer merge do upstream.

## Módulos próprios

| Caminho | Conteúdo |
| --- | --- |
| `server/internal/ext/` | Feature flags, catálogo de modelos, gateway LiteLLM, limite por runtime, API `/api/ext` |
| `server/migrations/9001_*`, `9002_*` | Tabelas `ext_*` (migrations do fork começam em 9001) |
| `server/pkg/db/generated/ext_dbtx.go` | Expõe o `DBTX` do sqlc para o módulo `ext`. Arquivo próprio dentro de um diretório gerado |
| `packages/ext-agents/` | Aba "Modelos e limites" nas Configurações do app web |
| `docker-compose.ext.yml`, `deploy/ext/` | LiteLLM e variáveis do fork para self-host |

## Pontos de ligação no upstream

Todos levam um comentário `FORK:` (exceto JSON, que não aceita comentário). `grep -rn "FORK:"` encontra os demais.

| Arquivo | Mudança |
| --- | --- |
| `server/cmd/server/router.go` | Liga o gateway, o limitador e as rotas `/api/ext` |
| `server/internal/handler/handler.go` | Campo `ModelGateway` |
| `server/internal/handler/daemon.go` | Aplica o modelo do gateway no claim da task |
| `server/internal/handler/workspace.go` | Limpa as tabelas `ext_*` ao excluir o workspace |
| `server/internal/handler/workspace_delete_manifest_test.go` | Classifica as tabelas `ext_*` no manifesto de exclusão |
| `server/internal/service/task.go` | Hook `ClaimGuard` dentro da transação de claim |
| `packages/core/api/client.ts` | Método `extRequest` |
| `apps/web/app/[workspaceSlug]/(dashboard)/settings/page.tsx` | Injeta a aba via `extraAccountTabs` |
| `apps/web/next.config.ts` | `@multica/ext-agents` em `transpilePackages` |
| `apps/web/app/globals.css` | `@source` do Tailwind para o pacote do fork |
| `apps/web/package.json` | Dependência `@multica/ext-agents` |
| `Dockerfile.web` | Copia o `package.json` de `packages/ext-agents` |

## Feature flags

Desligadas por padrão no servidor. O `docker-compose.ext.yml` liga as duas.

- `FF_EXT_MODEL_GATEWAY=true`: catálogo de modelos e modelo por agente
- `FF_EXT_RUNTIME_LIMITS=true`: limite de execuções paralelas por runtime

## Subir com o fork

As imagens oficiais não têm o código do fork: o build precisa sair deste checkout.

1. Acrescente as variáveis de `deploy/ext/env.example` ao `.env` e preencha.
2. Ajuste os modelos em `deploy/ext/litellm-config.yaml`.
3. Suba:

```bash
docker compose -f docker-compose.selfhost.yml \
  -f docker-compose.selfhost.build.yml \
  -f docker-compose.ext.yml up -d --build
```

4. No app web, em Configurações > Modelos e limites, cadastre os modelos usando como "ID no gateway" o `model_name` do LiteLLM. A aba só aparece para owner/admin.

## Limitações conhecidas

- Só agentes com runtime Claude Code usam o gateway.
- O `modelo_fallback` é armazenado, mas a troca automática (RF-05) não está implementada.
- A aba existe só no app web; o desktop não foi alterado.
- O teto por task é o `max_budget` da chave virtual. Não é o teto por perfil do RF-12.

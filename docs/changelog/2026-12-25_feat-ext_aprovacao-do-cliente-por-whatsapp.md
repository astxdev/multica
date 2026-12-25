# feat(ext): aprovação do post pelo cliente, com envio por WhatsApp

**Data**: 25/12/2026
**Branch**: astx/aprovacao-cliente

## O que foi alterado
- Link de aprovação por post, com página pública para o cliente aprovar ou pedir ajuste.
- O nó de publicar espera a aprovação do conteúdo atual; alterar o post invalida a aprovação.
- Seção "Aprovação do cliente" na lateral da issue (web, owner/admin).
- Envio do link por WhatsApp pelo Hermes e um único lembrete 24h depois, em dia útil das 9h às 18h.

## Por que foi alterado
Nenhum post deve ser publicado sem a autorização do cliente.

## Arquivos modificados
- `server/internal/ext/client_approval*.go` — links, página pública, envio, lembrete e testes
- `server/internal/ext/social_node.go`, `flow_engine.go` — barreira na publicação
- `server/internal/ext/api.go`, `flags.go`, `workspace.go` — rotas, flag e limpeza
- `server/migrations/9028_*` a `9030_*` — tabela `ext_client_approval` e índices
- `server/cmd/server/router.go`, `ext_flows.go` — ligação das rotas, comentário da resposta e lembrete
- `server/internal/handler/ext_social_media.go`, `workspace_delete_manifest_test.go` — prévia da arte e manifesto
- `packages/ext-agents/approval-*`, `api.ts`, `keys.ts`, `index.tsx` — seção da issue
- `packages/views/issues/components/*`, `apps/web/.../layout.tsx` — espaço na lateral da issue
- `deploy/ext/HERMES.md`, `env.example`, `docker-compose.ext.yml`, `FORK.md` — configuração

## Como testar
1. Ligar a flag e configurar o Hermes conforme `deploy/ext/HERMES.md`.
2. Num projeto com o seu número como contato, numa issue com o bloco do post e uma imagem, clicar em "Enviar no WhatsApp".
3. Aprovar pelo link: a resposta aparece como comentário na issue.

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não com a flag desligada (padrão). Ligada, fluxos com publicação passam a esperar o cliente.
- [x] Requer migration de banco? Sim, aplicada ao subir o backend.
- [x] Requer variável de ambiente nova? `FF_EXT_CLIENT_APPROVAL`, `EXT_HERMES_WEBHOOK_URL`, `EXT_HERMES_WEBHOOK_SECRET`.
- [x] Requer comunicar o time? Sim, antes de ligar a flag.

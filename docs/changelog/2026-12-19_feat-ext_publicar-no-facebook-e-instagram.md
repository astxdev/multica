# feat(ext): nó para publicar no Facebook e no Instagram

**Data**: 19/12/2026
**Branch**: astx/comentar-subissues-em-revisao

## O que foi alterado
- Novo tipo de nó `publish_social` ("Publicar no Facebook/Instagram"): lê as sub-issues não canceladas de um passo de agente, valida o bloco ```json de cada uma (legenda, horário, plataformas), junta as imagens anexadas e enfileira os posts. Em teste passo a passo só valida, nunca publica.
- Fila `ext_social_post` e worker (`SocialPublisher`): o Facebook é entregue à Meta com `scheduled_publish_time` (10 min a 30 dias); o Instagram, que não agenda pela API, é publicado pelo servidor na hora marcada. Falhas temporárias têm retentativa com espera crescente (até 5); as demais ficam como falha, com o motivo.
- Conexões por cliente (`ext_social_connection`): token da Página colado pelo usuário, criptografado com AES-256-GCM (`EXT_SECRETS_KEY`) e nunca devolvido pela API. A conta do Instagram é descoberta pela Página.
- Aba "Redes sociais" (conexões, teste de token e lista de posts com "Tentar de novo"), nó no editor e no import de JSON (`"connection": "nome"`).
- Correção: renomear um passo de agente agora atualiza o `field` dos nós `comment_children` e `publish_social` que o referenciam.

## Por que foi alterado
O fluxo de social media semanal precisava, depois da aprovação humana, agendar sozinho no Facebook e no Instagram. Antes isso dependia de um agente com credenciais, sem conexão guiada.

## Arquivos modificados
- `server/migrations/9017..9020_ext_social*` — tabelas de conexão e fila, e índices (um por arquivo, `CONCURRENTLY`)
- `server/internal/ext/secrets.go` — `SecretBox` (AES-256-GCM)
- `server/internal/ext/social_post.go` — leitura do bloco do post
- `server/internal/ext/social_meta.go` — cliente da Graph API (token no header, nunca na URL)
- `server/internal/ext/social_node.go` — nó `publish_social` e `sourceChildren` (compartilhado com `comment_children`)
- `server/internal/ext/social_publisher.go` — worker de publicação
- `server/internal/ext/social_api.go`, `api.go` — rotas `/api/ext/social/*`
- `server/internal/ext/flow_graph.go`, `flow_engine.go` — tipo do nó, validação e execução
- `server/internal/ext/workspace.go`, `handler/workspace_delete_manifest_test.go` — limpeza ao excluir o workspace
- `server/internal/handler/ext_social_media.go` — link público assinado e bytes dos anexos
- `server/cmd/server/ext_flows.go`, `router.go` — inicia o publicador
- `packages/ext-agents/social-*.ts(x)`, `flow-editor.tsx`, `flow-import*.ts`, `flows-api.ts`, `flow-variables.ts`, `index.tsx`, `keys.ts` — interface
- `docs/fluxos/social-media-semanal.json`, `docs/treinamento-fluxos.md`, `FORK.md`, `deploy/ext/env.example`, `docker-compose.ext.yml` — documentação e ambiente

## Como testar
1. Defina `EXT_SECRETS_KEY` e `MULTICA_PUBLIC_URL` (https) no servidor e rode as migrations.
2. Em Configurações → Redes sociais, crie a conexão com o token da Página e clique em Testar.
3. Importe `docs/fluxos/social-media-semanal.json`, escolha a conexão no nó de publicação e rode o teste passo a passo: o nó deve listar os posts sem publicar nada.
4. Publique, rode, aprove e confira a lista Posts: Facebook "agendado na Meta", Instagram "na fila" até o horário.

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não: tipo de nó novo
- [x] Requer migration de banco? Sim: 9017 a 9020
- [x] Requer variável de ambiente nova? Sim: `EXT_SECRETS_KEY` (e `MULTICA_PUBLIC_URL` em https para o Instagram)
- [x] Requer comunicar o time? Sim: a integração com a Meta nunca foi exercitada contra a API real, só contra um servidor falso; validar com uma Página de teste antes de usar com cliente

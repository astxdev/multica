# feat(ext): atualizar a arte do post a partir do Figma antes de enviar ao cliente

**Data**: 28/12/2026
**Branch**: astx/arte-do-figma

## O que foi alterado
- O bloco json do post aceita `"figma"`: um link de frame por slide.
- Antes de criar um link para o cliente (nó "Enviar para o cliente", envio manual e em lote), o servidor exporta os frames e entrega a arte nova na issue, se ela mudou.
- Botão "Atualizar do Figma" na seção "Aprovação do cliente".
- Token do Figma em Configurações > Redes sociais.
- O fluxo padrão de mídias sociais pede ao designer os links dos frames.

## Por que foi alterado
Um ajuste feito no Figma não chegava à entrega: o cliente podia receber a versão antiga.

## Arquivos modificados
- `server/internal/ext/figma.go`, `figma_sync.go`, `figma_api.go` — cliente do Figma, sincronização e API (com testes em `figma_test.go`)
- `server/internal/ext/social_post.go`, `social_node.go` — campo `figma` e a exportação como entrega
- `server/internal/ext/client_approval*.go`, `flow_send_approval.go`, `flow_engine.go`, `api.go`, `workspace.go` — exportação antes do envio e limpeza
- `server/internal/handler/ext_figma.go`, `server/cmd/server/{ext_flows,router}.go` — comentário com os anexos e ligação
- `server/migrations/9050_ext_figma.*` — tabelas `ext_figma_account` e `ext_figma_export`
- `packages/ext-agents/` — `figma-api.ts`, `figma-section.tsx`, botão na aprovação, aba Redes sociais e fluxo padrão
- `deploy/ext/agente-social.md`, `FORK.md` — documentação

## Como testar
1. Em Configurações > Redes sociais, salvar um token do Figma com o escopo `file_content:read`.
2. Numa issue de post, incluir `"figma": ["<link do frame>"]` no bloco json e clicar em "Atualizar do Figma": a arte aparece em um comentário.
3. Alterar o frame e clicar de novo: chega uma arte nova. Sem alteração, o aviso diz que já está igual.
4. Aprovar a revisão interna de um fluxo: a arte enviada ao cliente é a do Figma.

## Impacto
- [ ] Quebra compatibilidade com algo existente? Posts sem o campo `figma` continuam iguais.
- [x] Requer migration de banco? Sim, 9050, aplicada ao subir o backend.
- [ ] Requer variável de ambiente nova? Não (usa `EXT_SECRETS_KEY`).
- [x] Requer comunicar o time? Sim: os fluxos já criados precisam do novo trecho no prompt do designer, e cada workspace precisa salvar o token.

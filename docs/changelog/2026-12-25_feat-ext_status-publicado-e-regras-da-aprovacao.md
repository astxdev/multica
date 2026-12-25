# feat(ext): status "published" e regras da aprovação e publicação

**Data**: 25/12/2026
**Branch**: astx/status-publicado

## O que foi alterado
- Novo status `published`, depois de `done`.
- Aprovação do cliente leva a issue a `done`; pedido de ajuste leva a `blocked`; posts no ar levam a `published`.
- Aviso para tentar sem o nono dígito e o número de destino na seção de aprovação.
- A arte do post é a última entrega: imagens de comentários de pessoas não são publicadas.
- Conta social pode ser ligada a um projeto, e o fluxo recusa posts de outro projeto.
- Texto de instruções para o agente publicar pelo Multica.

## Por que foi alterado
Acompanhar o post até a publicação e evitar que o cliente receba a imagem errada ou que o post saia na conta de outro cliente.

## Arquivos modificados
- `server/migrations/9033_*` a `9035_*` — status novo, projeto da conexão e marca de publicação
- `server/internal/ext/social_*.go`, `flow_engine.go` — arte, conta do projeto e publicação
- `server/internal/handler/ext_issue_status.go`, `server/cmd/server/ext_flows.go`, `router.go` — mudança de status
- `server/internal/{handler,service,daemon}`, `server/cmd`, `server/pkg/db` — `published` conta como concluído
- `packages/core`, `packages/ui`, `packages/views`, `apps/mobile` — status novo nas telas
- `packages/ext-agents` — aviso do número e projeto na conexão
- `deploy/ext/agente-social.md`, `HERMES.md`, `FORK.md` — documentação

## Como testar
1. Enviar o link, aprovar: a issue vai para `done`. Pedir ajuste: vai para `blocked`.
2. Em Configurações > Redes sociais, ligar a conta a um projeto.
3. Publicar por um fluxo: com todos os posts no ar, a issue vai para `published`.

## Impacto
- [x] Quebra compatibilidade com algo existente? Apps desktop e mobile já instalados não conhecem o status novo.
- [x] Requer migration de banco? Sim, aplicada ao subir o backend.
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? Sim, há um status novo no quadro.

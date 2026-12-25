# feat(ext): aviso por e-mail ao terminar um fluxo

**Data**: 25/12/2026
**Branch**: astx/fluxos-email

## O que foi alterado
Cada fluxo ganhou a seção "Avisar por e-mail": sucesso e falha separados e até 20 destinatários, somente membros do workspace. A mensagem traz disparo, horários, duração, cada etapa com situação, tentativas e erro, e um link para os fluxos.

Não vão no e-mail: entradas, saídas, o corpo de respostas HTTP com erro e a query string de endereços. Testes, cancelamentos, itens de loop e subfluxos não avisam. Execuções anteriores à ativação não são enviadas.

O envio roda separado do executor, com até 5 tentativas (1, 5, 25 e 125 minutos), sem repetir para quem já recebeu. Uma execução que falha, é retomada e termina de novo gera um novo aviso.

## Por que foi alterado
Saber quando um fluxo terminou ou falhou, e por quê, sem abrir o sistema.

## Arquivos modificados
- `server/migrations/9031_*`, `9032_*` — colunas de configuração e de controle do envio, e índice
- `server/internal/ext/flow_notify.go` — envio, conteúdo e rota `PUT /api/ext/flows/{id}/notifications`
- `server/internal/ext/flow_api.go` — rota e campo `notify` no fluxo
- `server/internal/service/ext_email.go` — envio de mensagem HTML genérica
- `server/cmd/server/ext_flows.go`, `router.go` — inicialização do envio
- `packages/ext-agents/flow-notifications.tsx`, `flow-editor.tsx`, `flows-api.ts` — tela

## Como testar
1. Em Configurações → Fluxos, abra um fluxo e marque "Quando falhar" e um destinatário.
2. Publique e rode o fluxo com um erro. O destinatário recebe o e-mail em poucos segundos.
3. Testes automatizados: `go test ./internal/ext` (com `DATABASE_URL`) e `pnpm --filter @multica/ext-agents test`.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco? (9031 e 9032)
- [ ] Requer variável de ambiente nova? (usa `RESEND_API_KEY`, `RESEND_FROM_EMAIL` e `FRONTEND_ORIGIN`)
- [ ] Requer comunicar o time?

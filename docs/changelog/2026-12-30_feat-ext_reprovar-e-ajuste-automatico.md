# feat(ext): reprovar post no link do cliente e ajuste automático

**Data**: 30/12/2026
**Branch**: astx/reprovar-e-ajuste-automatico

## O que foi alterado
- O link de aprovação tem três respostas, cada uma explicada no próprio botão: Aprovar, Pedir ajuste e Reprovar (com confirmação).
- Pedir ajuste exige comentário: o botão fica marcado como indisponível e o navegador aponta o campo.
- Reprovar cancela a issue e tira da fila o que ainda não foi enviado à rede.
- Com `FF_EXT_CLIENT_AUTO_ADJUST=true`, o pedido de ajuste aciona o agente que fez a arte.

## Por que foi alterado
O cliente não tinha como dizer que um post não deve ser usado, e todo pedido de ajuste dependia de alguém repassar o comentário ao agente.

## Arquivos modificados
- `server/migrations/9051_ext_client_approval_rejected.*.sql` — novo estado `rejected`
- `server/internal/ext/client_approval_page.go` — três respostas, textos e regra do comentário
- `server/internal/ext/client_adjust.go` — comentário da resposta, escolha do agente e pedido de ajuste
- `server/internal/ext/{client_approval,flags,flow_send_approval}.go` — estado, flag e não reenviar reprovado
- `server/internal/handler/ext_issue_status.go` — reprovado vira `cancelled`
- `server/cmd/server/{ext_flows,router}.go` — comentário e tarefa do agente
- `packages/ext-agents/approval-api.ts` — rótulo "Reprovado pelo cliente"
- `docker-compose.ext.yml`, `deploy/ext/env.example`, `FORK.md`

## Como testar
1. Abra um link de aprovação: os três botões explicam o que fazem.
2. Sem comentário, "Pedir ajuste" não envia.
3. Reprove um post: a issue vai para cancelada.
4. Com a flag ligada, peça um ajuste: o agente da arte recebe a tarefa e devolve o post em revisão interna.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco?
- [x] Requer variável de ambiente nova? `FF_EXT_CLIENT_AUTO_ADJUST`
- [x] Requer comunicar o time? Sim: texto de fora passa a chegar a um agente quando a flag está ligada.

# fix(ext): enviar ao cliente só o que está em revisão externa

**Data**: 01/01/2027
**Branch**: astx/envio-so-revisao-externa

## O que foi alterado
- O nó "Enviar para o cliente" não move mais os posts para revisão externa: envia só os que já estão nela.
- O nó segue em andamento enquanto houver post não enviado nem encerrado; os que chegarem depois vão em outro link.
- Os envios manuais (post único e lote) recusam post fora da revisão externa.

## Por que foi alterado
Posts em outro status chegavam ao link de aprovação do cliente sem que alguém os tivesse liberado.

## Arquivos modificados
- `server/internal/ext/flow_send_approval.go` — nova regra do nó
- `server/internal/ext/client_approval.go`, `client_approval_batch.go` — exigem revisão externa
- `server/internal/ext/flow_engine.go`, `server/cmd/server/ext_flows.go`, `server/internal/handler/ext_issue_status.go` — removida a mudança automática de status
- `server/internal/ext/flow_send_approval_test.go`, `figma_test.go` — testes
- `FORK.md` — regra documentada

## Como testar
1. Rodar um fluxo com o nó de envio e deixar um post em revisão interna e outro em revisão externa.
2. Só o de revisão externa vai no link; ao mover o outro, ele segue em um segundo link.

## Impacto
- [x] Quebra compatibilidade: os posts precisam ser movidos para revisão externa à mão
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time?

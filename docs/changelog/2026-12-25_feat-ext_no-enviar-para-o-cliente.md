# feat(ext): nó que envia os posts para o cliente pelo WhatsApp

**Data**: 25/12/2026
**Branch**: astx/no-enviar-cliente

## O que foi alterado
Novo nó de fluxo "Enviar para o cliente" (`send_approval`). Ele espera os posts de um passo
de agente ficarem prontos, move todos para "In Review - External", aguarda uma janela
(padrão 30 minutos) e o horário comercial e manda um link só ao contato do projeto. O mesmo
link leva os outros posts do projeto que estão em revisão externa e ainda não foram enviados.

## Por que foi alterado
O envio ao cliente era um clique manual no meio do fluxo, e cada envio virava uma mensagem.

## Arquivos modificados
- `server/internal/ext/flow_send_approval.go` — o nó (com testes)
- `server/internal/ext/client_approval_batch.go`, `client_approval.go` — criação e envio do link reaproveitados pelo nó
- `server/internal/ext/flow_graph.go`, `flow_engine.go` — tipo de nó e execução
- `server/internal/handler/ext_issue_status.go`, `server/cmd/server/ext_flows.go`, `router.go` — mudança de status e ligação com o Hermes
- `packages/ext-agents/` — paleta, painel do nó, importação de JSON, variáveis e renomear

## Como testar
1. Num fluxo, adicione "Enviar para o cliente" depois do passo que cria os posts.
2. O projeto precisa ter um contato. Publique e rode.
3. Resultado: os posts vão para "In Review - External" e, depois da janela, o contato recebe um link.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova? (usa as do Hermes e a flag de aprovação já ligadas)
- [ ] Requer comunicar o time?

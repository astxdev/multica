# fix(ext): parar a tarefa do agente ao cancelar um fluxo

**Data**: 17/12/2026
**Branch**: astx/fase-5-fluxos

## O que foi alterado
O executor de fluxos varre as execuções canceladas e cancela as tarefas de agente ainda ativas, antes de encerrar os nós abertos.

## Por que foi alterado
Cancelar um fluxo só mudava o status da execução; o agente continuava rodando e gastando.

## Arquivos modificados
- `server/internal/ext/flow_engine.go` — cancelamento das tarefas, com nova tentativa em caso de falha
- `server/internal/ext/flow_test.go` — testes com Postgres
- `server/cmd/server/ext_flows.go` — liga o executor ao `TaskService.CancelTask`
- `server/cmd/server/router.go` — passa o `TaskService`

## Como testar
1. Rode um fluxo com um nó de agente e cancele enquanto o agente trabalha
2. Em alguns segundos a tarefa do agente fica `cancelled`

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

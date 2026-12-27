# fix(ext): o fluxo pede as sub-issues quando um passo posterior depende delas

**Data**: 27/12/2026
**Branch**: astx/sub-issues-nos-fluxos

## O que foi alterado
O motor de fluxos acrescenta ao prompt do passo de agente a instrução de criar cada item como sub-issue, quando um nó de publicar, enviar para aprovação ou comentar lê as sub-issues desse passo.

## Por que foi alterado
Se o prompt do fluxo não pedia as sub-issues, o nó seguinte falhava com "o passo não criou sub-issues". Agora nenhum fluxo precisa ser editado.

## Arquivos modificados
- `server/internal/ext/flow_engine.go` — instrução automática no início do passo de agente
- `server/internal/ext/flow_nodes_test.go` — teste da detecção de dependência

## Como testar
1. Publicar um fluxo com um passo de agente seguido de um nó de publicação, sem pedir sub-issues no prompt.
2. Rodar o fluxo: a issue do passo traz a instrução e o agente cria as sub-issues.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

Vale a partir do deploy do servidor. Uma execução que já falhou precisa rodar de novo o passo que cria os itens.

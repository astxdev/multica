# feat(ext): agendar cada post assim que o cliente aprova

**Data**: 30/12/2026
**Branch**: astx/publicar-cada-aprovado

## O que foi alterado
Com a aprovação do cliente ligada (`FF_EXT_CLIENT_APPROVAL=true`), o nó de publicar passa a colocar cada post na fila assim que a sub-issue está concluída e o cliente aprovou o conteúdo atual. O nó só conclui quando todas as sub-issues estiverem na fila, publicadas ou canceladas.

## Por que foi alterado
O nó esperava o lote inteiro: um único post em ajuste segurava todos os aprovados.

## Arquivos modificados
- `server/internal/ext/social_node.go` — agendamento por post; post já enfileirado não é validado de novo; o resumo de saída soma todas as passagens
- `server/internal/ext/flow_engine.go` — comentário do campo de aprovação
- `server/internal/ext/social_node_partial_test.go` — testes do agendamento parcial
- `packages/ext-agents/flow-editor.tsx` — texto de ajuda do nó
- `FORK.md` — descrição da flag

## Como testar
1. Rode um fluxo com nó de publicar e aprove só um dos posts como cliente.
2. O post aprovado aparece na fila; o nó continua rodando até os demais serem aprovados ou cancelados.

## Impacto
- [x] Quebra compatibilidade com algo existente? Muda o comportamento: um post aprovado entra na fila na hora. Alterações posteriores não chegam à fila, e cancelar ou parar a execução não retira o que já foi enfileirado.
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? Sim: a janela para mexer em um post aprovado deixa de existir.

Sem a aprovação do cliente, e em execução de teste, o comportamento não muda.

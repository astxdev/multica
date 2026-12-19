# fix(ext): sub-issues em revisão contam como terminadas no nó de comentar

**Data**: 19/12/2026
**Branch**: astx/comentar-subissues-em-revisao

## O que foi alterado
O nó `comment_children` passa a considerar terminada a sub-issue em `in_review_internal`, `in_review`, `done` ou `cancelled` (antes, só `done` e `cancelled`). Comenta em todas, menos nas canceladas. Também entra o fluxo de exemplo `docs/fluxos/seo-artigos-agendados.json`, para importar no editor.

## Por que foi alterado
Os agentes deixam o trabalho em "Em revisão (interna)" e só marcam "Done" depois do agendamento, que é justamente a ação que o comentário dispara. Esperando "Done", o nó travava para sempre.

## Arquivos modificados
- `server/internal/ext/flow_engine.go` — `subIssueFinished` define quais status encerram a espera
- `server/internal/ext/flow_test.go` — teste usa sub-issues em revisão
- `docs/treinamento-fluxos.md` — explica quais status o nó espera
- `docs/fluxos/seo-artigos-agendados.json` — fluxo de exemplo importável

## Como testar
1. Rode um fluxo com o nó "Comentar nas sub-issues" e um agente que deixe as sub-issues em revisão.
2. Resultado esperado: assim que todas saírem de backlog, a fazer, em andamento e bloqueada, cada uma recebe o comentário com a menção.

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não
- [ ] Requer migration de banco? Não
- [ ] Requer variável de ambiente nova? Não
- [ ] Requer comunicar o time? Não

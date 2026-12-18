# feat(ext): nó que comenta nas sub-issues de um passo do fluxo

**Data**: 18/12/2026
**Branch**: astx/fluxos-variaveis-e-teste

## O que foi alterado
Novo tipo de nó `comment_children` ("Comentar nas sub-issues"). Ele espera todas as sub-issues da issue de um passo de agente terminarem (concluídas ou canceladas) e então comenta em cada sub-issue concluída, mencionando um agente (`mention://agent/...`), o que enfileira a tarefa dele.

## Por que foi alterado
O fluxo de SEO gerava as issues de artigo, mas nada acionava o SEO Writer para agendá-las no CMS. O motor só conhecia a issue de cada passo, não as issues que o agente criava depois.

## Arquivos modificados
- `server/internal/ext/flow_graph.go` — constante `NodeCommentChildren` e validação do nó
- `server/internal/ext/flow_engine.go` — espera pelas sub-issues, comenta e completa o nó (`commentChildren`, `IssueComment`, `CommentOnIssue`)
- `server/internal/ext/flow_api.go`, `flow_test_run_api.go` — aceitam o nó na publicação e no teste passo a passo, e checam o agente mencionado
- `server/cmd/server/ext_flows.go` — `commentAndMention`: cria o comentário, publica o evento e enfileira o agente, de forma idempotente
- `server/internal/ext/flow_test.go` — testes de validação, espera, comentário único e issues canceladas
- `packages/ext-agents/flow-editor.tsx`, `flow-import.ts`, `flow-variables.ts` — nó no editor, no import de JSON e no autocomplete
- `packages/ext-agents/flow-import.test.ts` — testes do import
- `docs/treinamento-fluxos.md` — seção 10 explicando o nó

## Como testar
1. No fluxo de SEO, ajuste o prompt do analista para criar cada artigo com `--parent` da issue do passo.
2. Adicione o nó "Comentar nas sub-issues" depois do analista, escolhendo o analista como origem e o SEO Writer como agente.
3. Publique e rode. Resultado esperado: quando todos os artigos terminam, cada issue ganha o comentário com `@SEO Writer` e o SEO Writer roda em cada uma.

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não: é um tipo de nó novo
- [ ] Requer migration de banco? Não
- [ ] Requer variável de ambiente nova? Não
- [x] Requer comunicar o time? Sim: o fluxo de SEO publicado precisa ser editado (nó novo e prompt do analista)

# feat(ext): testar um fluxo passo a passo

**Data**: 17/12/2026
**Branch**: astx/fluxos-variaveis-e-teste

## O que foi alterado
Botão "Testar passo a passo" no editor: roda o rascunho um nó por vez, mostra a saída dentro de cada nó e permite rodar um nó de novo ou seguir até o fim.

## Por que foi alterado
Para ver a saída de um nó era preciso publicar e rodar o fluxo inteiro, o que tornava caro ajustar a instrução de uma etapa.

## Arquivos modificados
- `server/migrations/9016_ext_flow_test_runs.*.sql` — grafo do teste, modo passo a passo e status `paused`
- `server/internal/ext/flow_engine.go` — pausa entre nós
- `server/internal/ext/flow_test_run_api.go` — iniciar, avançar e refazer um nó
- `server/internal/ext/flow_test_run_api_test.go` — testes
- `server/internal/ext/flow_api.go` — rotas e cancelamento de teste pausado
- `packages/ext-agents/flow-test-run.tsx` — diálogo, barra de controle e resultado por nó
- `packages/ext-agents/flow-editor.tsx` — integração e campo de entrada em rascunhos
- `packages/ext-agents/flows-api.ts`, `flows-api.test.ts` — chamadas novas e testes

## Como testar
1. Abra um fluxo, preencha "Entrada (JSON)" e clique em "Testar passo a passo"
2. O teste para antes do primeiro agente; clique em "Rodar este nó"
3. A saída aparece no nó; edite a instrução e clique em "Rodar de novo"

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco? 9016
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? Os agentes rodam de verdade durante o teste

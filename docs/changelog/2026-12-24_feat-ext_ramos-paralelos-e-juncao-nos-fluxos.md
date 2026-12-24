# feat(ext): ramos paralelos e junção nos fluxos

**Data**: 24/12/2026
**Branch**: astx/fluxos-paralelos

## O que foi alterado
- Uma saída pode ligar em vários nós, que rodam ao mesmo tempo.
- Nó novo **Junção**: espera os ramos percorridos e entrega a saída de cada um em `{{nos.<junção>.saida.<nó>}}`.
- O ramo que a condição não escolheu fica como **pulado** e não trava a junção.
- Se um ramo falha, a execução falha e os outros são **cancelados**. "Tentar de novo" mantém o que terminou.
- Cada aprovação pendente é decidida separadamente.
- A execução termina quando não resta nenhum ramo. Com mais de uma saída alcançada, o resultado vem separado por nó.
- No teste passo a passo, cada passo roda todos os nós prontos.
- Publicar passou a recusar referência a um nó que não vem antes no fluxo.

## Por que foi alterado
Primeira fase da lógica de fluxos no estilo n8n (RF-31). O executor conhecia um único nó atual por execução.

## Arquivos modificados
- `server/migrations/9021_ext_flow_parallel.*.sql` — status `skipped` e `cancelled`; coluna `active_nodes`
- `server/internal/ext/flow_state.go` — cálculo dos nós prontos e pulados (novo)
- `server/internal/ext/flow_engine.go` — executor com vários nós ativos
- `server/internal/ext/flow_graph.go` — validação de ramos, junção e referências
- `server/internal/ext/flow_api.go` — aprovação por nó e nova tentativa
- `server/internal/ext/flow_test_run_api.go` — teste passo a passo com ramos
- `server/internal/ext/social_node.go` — adaptado ao novo executor
- `packages/ext-agents/flow-editor.tsx`, `flow-test-run.tsx` — nó de junção, vários nós ativos, aprovações
- `packages/ext-agents/flow-variables.ts`, `flows-api.ts`, `flow-import.ts` — variáveis, `active_nodes` e importação
- Testes: `flow_parallel_test.go`, `flow-parallel.test.ts`

## Como testar
1. Aplique a migration (`make migrate-up`) e ligue a flag `ext_flows`.
2. No editor, ligue o gatilho em dois agentes, os dois em uma Junção e a Junção na Saída.
3. Publique e rode: os dois agentes começam juntos e a saída só aparece quando ambos terminam.

## Impacto
- [ ] Quebra compatibilidade com algo existente? Fluxos publicados rodam como antes. Republicar um fluxo com referência a um nó que não vem antes passa a dar erro.
- [x] Requer migration de banco? Sim, `9021_ext_flow_parallel`.
- [ ] Requer variável de ambiente nova? Não.
- [x] Requer comunicar o time? Apps antigos não conseguem escolher entre duas aprovações pendentes; precisam ser atualizados.

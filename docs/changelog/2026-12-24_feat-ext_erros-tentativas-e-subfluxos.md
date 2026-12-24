# feat(ext): tratamento de erro, novas tentativas e subfluxos

**Data**: 24/12/2026
**Branch**: astx/fluxos-erros

## O que foi alterado
- Saída **erro** nos nós de agente, código, HTTP e subfluxo: o fluxo continua por ela, lendo `{{nos.<nó>.saida.erro}}`.
- **Novas tentativas** (até 3) nesses nós. Uma requisição HTTP sem confirmação nunca é repetida sozinha.
- Nó **Chamar outro fluxo**: roda a versão publicada, espera e usa o resultado; aprovações aparecem no fluxo principal.
- Limites: 3 níveis de fluxos dentro de fluxos e 500 itens e subfluxos por execução.
- "Tentar de novo" e a exclusão de um fluxo passam a alcançar todos os níveis.

## Por que foi alterado
Última fase do plano de elementos do n8n.

## Arquivos modificados
- `server/internal/ext/flow_subflow.go` — subfluxo e limites
- `server/internal/ext/flow_engine.go`, `flow_state.go`, `flow_nodes.go`, `flow_graph.go` — erro e tentativas
- `server/internal/ext/flow_api.go`, `flow_loop.go` — tentar de novo, excluir, aprovações e custo por nível
- `server/migrations/9027_*` — coluna `attempt`
- `packages/ext-agents/` — editor, variáveis, importação e aprovações

## Como testar
1. Nó de código com `throw`, 2 tentativas e saída de erro ligada → o fluxo segue pelo erro.
2. Chamar um fluxo com aprovação → aprovar pelo fluxo principal → conclui.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco? (9027)
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? (cada nova tentativa de um agente cria outra issue)

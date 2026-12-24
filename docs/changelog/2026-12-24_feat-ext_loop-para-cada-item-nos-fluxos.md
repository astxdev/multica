# feat(ext): loop "para cada item" nos fluxos

**Data**: 24/12/2026
**Branch**: astx/fluxos-loop

## O que foi alterado
- Nó novo **Para cada item**, com as saídas **item** (o que repete) e **depois** (o que vem ao terminar).
- Dentro do loop, os nós usam `{{item}}`, `{{item.campo}}` e `{{indice}}` (começa em 1).
- Itens um de cada vez (padrão) ou todos ao mesmo tempo, com limite de itens (20 por padrão, 100 no máximo).
- O nó entrega `{{nos.<loop>.saida.itens}}` e `{{nos.<loop>.saida.total}}`.
- Aprovações dentro do loop aparecem por item. "Tentar de novo" mantém o que já terminou.
- Cada item é uma execução filha do trecho repetido: paralelo, condição e junção funcionam dentro do loop.

## Por que foi alterado
Fase 2 do plano de recursos de fluxo: repetir etapas sobre uma lista.

## Limitações
- Não há loop dentro de loop, nem nó de saída dentro do loop.
- Enquanto um item espera aprovação, a lista de execuções mostra "rodando"; o botão aparece ao abrir a execução.

## Arquivos modificados
- `server/internal/ext/flow_loop.go` — corpo do loop, execuções filhas e limite
- `server/internal/ext/flow_graph.go`, `flow_test_run_api.go` — validação e teste passo a passo
- `server/internal/ext/flow_engine.go`, `flow_api.go` — execução, cancelamento, nova tentativa e consulta
- `server/migrations/9022` a `9024` — colunas e índices
- `packages/ext-agents/` — editor, lista de itens, variáveis e importação

## Como testar
1. Crie um fluxo com gatilho → Para cada item (lista `entrada.itens`) → item: aprovação; depois: saída.
2. Publique e rode com `{"itens": ["a", "b"]}`: aparece um botão de aprovação por item.
3. Aprove os dois: o fluxo conclui com `total: 2`.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco? (9022, 9023, 9024)
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? (cada item com agente cria uma issue e consome tokens)

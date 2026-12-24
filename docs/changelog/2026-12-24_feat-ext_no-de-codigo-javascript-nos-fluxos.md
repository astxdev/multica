# feat(ext): nó de código JavaScript nos fluxos

**Data**: 24/12/2026
**Branch**: astx/fluxos-codigo

## O que foi alterado
- Nó novo **Código (JavaScript)**. O que o script devolver com `return` é a saída do nó.
- O script recebe `entrada`, `nos` e, dentro de um loop, `item` e `indice`.
- Ele roda em um processo separado (uma cópia do próprio servidor), sem variáveis de ambiente, rede ou arquivos, com limite de 3 segundos, 128 MB de memória e 1 MB de resultado.

## Por que foi alterado
Fase 3 do plano: tratar dados sem gastar um agente. O processo separado impede que um script mal escrito derrube o servidor.

## Arquivos modificados
- `server/internal/ext/flow_code*.go` — sandbox e limites (no Linux, limite de memória também no kernel)
- `server/internal/ext/flow_graph.go`, `flow_engine.go`, `flow_test_run_api.go` — nó no grafo e no executor
- `server/go.mod` — dependência `goja`
- `packages/ext-agents/` — editor, importação e renomeação dentro do código
- `FORK.md` — registro da dependência

## Como testar
1. Fluxo gatilho → código `return { total: entrada.valores.length }` → saída `{{nos.<nó>.saida.total}}`.
2. Rode com `{"valores": [1, 2, 3]}`: a saída é 3.
3. Um `while (true) {}` falha com a mensagem de tempo limite e o servidor segue no ar.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? (quem edita fluxos passa a poder executar JavaScript no servidor, dentro do isolamento descrito)

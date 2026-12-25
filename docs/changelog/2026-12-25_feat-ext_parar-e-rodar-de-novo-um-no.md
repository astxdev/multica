# feat(ext): parar um nó e rodar de novo com o fluxo corrigido

**Data**: 25/12/2026
**Branch**: astx/fluxos-parar

## O que foi alterado
- Nó rodando ou aguardando aprovação tem o botão **Parar**, na tela e na lista de Execuções.
- Depois que a execução termina, cada nó que rodou tem o botão **Rodar de novo**, com confirmação.
- "Tentar de novo" e "Rodar de novo" passam a usar a **versão publicada atual** do fluxo, não a versão em que a execução começou.
- "Rodar agora" abre a execução iniciada.

## Por que foi alterado
Uma etapa travada por causa de uma URL errada não podia ser interrompida, e tentar de novo repetia a versão antiga, com a mesma URL.

## Arquivos modificados
- `server/internal/ext/flow_rerun.go` — parar nó e reabrir execução (o antigo retry veio de `flow_api.go`)
- `server/internal/ext/flow_api.go` — rota `POST /flow-runs/{id}/stop`
- `server/internal/ext/flow_engine.go` — mantém "parado por você" no passo interrompido
- `server/internal/ext/flow_rerun_test.go` — testes
- `packages/ext-agents/flow-run-controls.tsx` e `.test.ts` — botões e confirmação
- `packages/ext-agents/flow-node.tsx`, `flow-editor.tsx`, `flows-api.ts` — ligação com o editor e a API

## Como testar
1. Publique um fluxo com um nó de espera e clique em "Rodar agora".
2. Clique em **Parar** no nó que está rodando: a execução fica como falha, "parado por você".
3. Corrija o nó, publique e clique em **Rodar de novo** nele.
4. O que rodou antes é mantido; o nó usa a configuração nova.

## Impacto
- [x] Quebra compatibilidade com algo existente? "Tentar de novo" agora usa a versão publicada atual. Se nós foram removidos ou renomeados, a retomada é recusada e é preciso iniciar uma execução nova.
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

Parar um nó interrompe a execução inteira (os outros ramos também), e não dispara o e-mail de erro.
Um envio HTTP que já saiu não pode ser desfeito.

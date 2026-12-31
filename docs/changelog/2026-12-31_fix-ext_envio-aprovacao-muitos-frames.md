# fix(ext): envio para aprovação com muitos frames do Figma

**Data**: 31/12/2026
**Branch**: astx/envio-aprovacao-figma

## O que foi alterado
A exportação do Figma passou a ser dividida em chamadas de até 8 frames, 4 ao mesmo tempo. O site espera o backend por até 5 minutos (antes 30 s), a sincronização por até 4 minutos (antes 90 s) e cada chamada ao Figma por até 2 minutos (antes 1). A tela avisa que está preparando o link.

## Por que foi alterado
Enviar vários posts num link falhava com erro 500: os frames iam todos num pedido só ao Figma, que não respondia em 60 s, e o site desistia aos 30 s. Entre 30 e 60 s o link podia ser enviado mesmo com erro na tela.

## Arquivos modificados
- `server/internal/ext/figma_sync.go` — exportação em blocos paralelos
- `server/internal/ext/figma.go` — limite de cada chamada
- `server/internal/ext/figma_api.go` — registra no log o motivo da recusa
- `server/internal/ext/figma_test.go` — teste da divisão em blocos
- `apps/web/next.config.ts` — `proxyTimeout`
- `packages/ext-agents/approval-batch.tsx`, `approval-section.tsx` — aviso de andamento
- `FORK.md` — documentação

## Como testar
1. `DATABASE_URL=... go test ./internal/ext` em `server/`.
2. Numa issue em revisão, usar "Enviar N posts em um link" com vários carrosséis: o link é criado sem erro.
3. No log do backend, `figma: exported` mostra os frames e o tempo.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

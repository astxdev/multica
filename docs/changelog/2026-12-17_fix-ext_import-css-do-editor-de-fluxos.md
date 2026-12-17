# fix(ext): corrigir o import do CSS do editor de fluxos

**Data**: 17/12/2026
**Branch**: astx/fase-5-fluxos

## O que foi alterado
O editor de fluxos importa o CSS de `@xyflow/react/dist/style.css`.

## Por que foi alterado
O caminho anterior não está no campo `exports` do pacote e quebrava o build de produção do app web.

## Arquivos modificados
- `packages/ext-agents/flow-editor.tsx` — caminho do import

## Como testar
1. `pnpm exec turbo build --filter=@multica/web`
2. O build termina sem erro

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

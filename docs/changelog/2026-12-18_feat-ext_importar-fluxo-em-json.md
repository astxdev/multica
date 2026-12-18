# feat(ext): importar um fluxo a partir de JSON

**Data**: 18/12/2026
**Branch**: astx/fluxos-variaveis-e-teste

## O que foi alterado
A aba Fluxos ganhou o botão "Importar JSON". O diálogo aceita um arquivo ou texto colado, valida o fluxo, liga os agentes pelo nome, organiza os nós automaticamente quando não há posições e cria o fluxo como rascunho.

## Por que foi alterado
Permitir levar fluxos entre workspaces e criar fluxos escritos à mão ou por IA sem montar nó a nó no editor.

## Arquivos modificados
- `packages/ext-agents/flow-import.ts` — formato portátil, validação, layout e resolução de agentes
- `packages/ext-agents/flow-import.test.ts` — 28 testes
- `packages/ext-agents/flow-import-dialog.tsx` — diálogo de importação
- `packages/ext-agents/flows-tab.tsx` — botão "Importar JSON"
- `packages/ext-agents/flows-api.ts` — `createWithId`

## Como testar
1. Aba Fluxos > Importar JSON, colar um fluxo com `nodes` e `edges`.
2. O fluxo abre no editor como rascunho, com os agentes ligados pelo nome.

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não
- [ ] Requer migration de banco? Não
- [ ] Requer variável de ambiente nova? Não
- [ ] Requer comunicar o time? Não

# feat(ext): permitir duplicar um fluxo

**Data**: 17/12/2026
**Branch**: astx/duplicar-fluxos

## O que foi alterado
Botão "Duplicar" na lista de fluxos: copia o rascunho para um fluxo novo e abre a cópia no editor. Inclui o guia de treinamento de como passar dados entre os nós.

## Por que foi alterado
Para reaproveitar um fluxo em outros clientes, trocando só os agentes e os parâmetros, sem montar tudo de novo.

## Arquivos modificados
- `packages/ext-agents/flows-tab.tsx` — botão "Duplicar"
- `packages/ext-agents/flows-api.ts` — criação da cópia, com remoção se o rascunho não salvar
- `packages/ext-agents/flows-api.test.ts` — testes da cópia, da falha parcial e de resposta malformada
- `docs/treinamento-fluxos.md` — guia da sintaxe de entrada e saída dos nós

## Como testar
1. Em Configurações > Fluxos, clique em "Duplicar" em um fluxo
2. A cópia abre como rascunho, com os mesmos nós e conexões, sem agenda nem webhook

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

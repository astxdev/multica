# feat(ext): nova visão do editor de fluxos

**Data**: 25/12/2026
**Branch**: astx/fluxos-ux

## O que foi alterado
- Nós quadrados com ícone, cor por grupo e nome embaixo; cada saída com seu rótulo.
- Barra lateral recolhível com os nós agrupados: clique adiciona no meio da tela, arrastar posiciona. Substitui a fileira de botões do topo.
- Painel à direita que abre e fecha, com o nó selecionado ou as abas Gatilhos, Avisos e Execuções.
- Conexões em ângulo com seta, avisos de contrato sobre o quadro e tema escuro no quadro.

## Por que foi alterado
A tela anterior misturava todas as ações em botões de texto e os nós não se distinguiam à primeira vista.

## Arquivos modificados
- `packages/ext-agents/flow-catalog.ts` — nome, ícone e grupo de cada tipo de nó
- `packages/ext-agents/flow-node.tsx` — o nó no quadro
- `packages/ext-agents/flow-palette.tsx` — barra lateral
- `packages/ext-agents/flow-editor.tsx` — leiaute, painel e inclusão de nós
- `packages/ext-agents/flow-catalog.test.ts` — todos os tipos do servidor têm entrada

## Como testar
1. Abra um fluxo em Configurações → Fluxos.
2. Clique e arraste nós da barra da esquerda; selecione um e edite no painel.
3. Rode "Testar passo a passo".

## Impacto
- [ ] Quebra compatibilidade com algo existente? (os fluxos salvos não mudam)
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? (os botões de adicionar mudaram de lugar)

# feat(ext): permitir renomear os nós de um fluxo

**Data**: 17/12/2026
**Branch**: astx/importar-agentes-zip

## O que foi alterado
O painel do nó no editor de fluxos ganhou o campo "Nome do nó". Ao renomear, as conexões e as referências ao nó em instruções e condições são atualizadas.

## Por que foi alterado
Os nós nasciam com nomes gerados (`agent_1`) e não havia como trocá-los.

## Arquivos modificados
- `packages/ext-agents/flow-editor.tsx` — campo de nome e renomeação no canvas
- `packages/ext-agents/flows-api.ts` — normalização do nome e reescrita das referências
- `packages/ext-agents/flows-api.test.ts` — testes da normalização e das referências

## Como testar
1. Abra um fluxo, clique em um nó e troque o nome para `pesquisa`
2. As referências `{{nos.agent_1.saida.texto}}` em outros nós passam a apontar para `pesquisa`

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

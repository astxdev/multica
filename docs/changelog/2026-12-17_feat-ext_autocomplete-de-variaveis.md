# feat(ext): autocomplete de variáveis no editor de fluxos

**Data**: 17/12/2026
**Branch**: astx/fluxos-variaveis-e-teste

## O que foi alterado
Ao digitar `{{` na instrução de um nó, abre uma lista com os dados do gatilho e as saídas dos nós anteriores. O campo da condição usa a mesma lista, sem chaves. Referências que certamente falhariam são avisadas embaixo do campo.

## Por que foi alterado
Era preciso decorar os nomes dos nós e dos campos, e um erro de digitação só aparecia com o fluxo rodando.

## Arquivos modificados
- `packages/ext-agents/flow-variables.ts` — variáveis disponíveis, inserção e validação de referências
- `packages/ext-agents/flow-variables.test.ts` — testes
- `packages/ext-agents/variable-field.tsx` — campo com a lista de sugestões
- `packages/ext-agents/flow-editor.tsx` — uso do campo nos nós

## Como testar
1. Abra um fluxo com dois agentes ligados e clique no segundo
2. Digite `{{` na instrução: a lista mostra a entrada e a saída do primeiro

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

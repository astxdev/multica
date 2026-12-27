# feat(ext): fluxos padrão de mídias sociais e SEO

**Data**: 27/12/2026
**Branch**: astx/fluxos-padrao

## O que foi alterado
- Fluxos padrão de mídias sociais (posts e reels) e de SEO, preenchidos pela ficha do cliente.
- Marcar um serviço novo na ficha e salvar cria sozinho projeto, skill, agentes, chave e fluxos.
- Saiu a escolha de "copiar o fluxo de outro cliente".

## Por que foi alterado
Copiar o fluxo de outro cliente trazia o ramo e o catálogo dele; o cliente novo precisa de um fluxo base pronto.

## Arquivos modificados
- `packages/ext-agents/flow-templates.ts` — os dois modelos
- `packages/ext-agents/squad-api.ts`, `squad-plan.ts`, `squad-section.tsx`, `clients-page.tsx`, `clients-api.ts`
- testes e `FORK.md`

## Como testar
1. Crie um cliente marcando Mídias sociais e SEO e salve.
2. A seção "Equipe do cliente" roda sozinha e mostra os passos.
3. Em Fluxos, abra "Social Media | <cliente>" e "SEO | <cliente>", em rascunho.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? Salvar um serviço novo passa a criar agentes e fluxos.

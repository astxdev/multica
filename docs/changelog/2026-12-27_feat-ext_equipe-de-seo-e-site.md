# feat(ext): equipe de SEO e site no botão do cliente

**Data**: 27/12/2026
**Branch**: astx/equipe-do-cliente (astx/equipe-seo-e-site)

## O que foi alterado
"Criar equipe do cliente" passa a atender os serviços SEO (analista, redator e rascunho do fluxo de SEO) e Site (agente de site), além de mídias sociais. A chave do cliente é copiada de um agente que já a tenha, sem trocar a atual.

## Por que foi alterado
Clientes de SEO e de site continuavam com a equipe montada à mão.

## Arquivos modificados
- `packages/ext-agents/squad-plan.ts` — papéis de SEO e site, fluxo de SEO, reconhecimento de agentes antigos
- `packages/ext-agents/squad-api.ts` — chave copiada, fluxo de SEO, agentes da plataforma antiga preservados
- `packages/ext-agents/squad-section.tsx` — opções por serviço
- testes e `FORK.md`

## Como testar
1. Marque SEO e/ou Site na ficha e salve.
2. Clique em "Criar equipe do cliente" e confira os agentes e o rascunho do fluxo "SEO | <cliente>".
3. Clique de novo: nada é duplicado.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

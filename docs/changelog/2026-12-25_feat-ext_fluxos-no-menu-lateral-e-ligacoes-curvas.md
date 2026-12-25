# feat(ext): fluxos no menu lateral e ligações curvas

**Data**: 25/12/2026
**Branch**: astx/fluxos-menu

## O que foi alterado
- "Fluxos" ganhou página própria (`/{workspace}/flows`) e item no menu lateral; a aba saiu das Configurações.
- As ligações entre os nós agora são curvas.
- O link do e-mail de aviso e o da ajuda apontam para a página nova.

## Por que foi alterado
Fluxos é uma área de trabalho, não uma configuração, e as linhas em ângulo reto quebravam o ritmo do desenho.

## Arquivos modificados
- `packages/views/layout/ext-nav.tsx`, `app-sidebar.tsx`, `index.ts` — espaço para itens do fork no menu
- `apps/web/app/[workspaceSlug]/(dashboard)/flows/page.tsx`, `layout.tsx`
- `packages/ext-agents/flows-page.tsx`, `flows-tab.tsx`, `index.tsx`, `flow-editor.tsx`, `help-widget.tsx`
- `server/internal/ext/flow_notify.go` — link do e-mail

## Como testar
1. Recarregue o app e clique em "Fluxos" no menu lateral.
2. Abra um fluxo: as ligações são curvas.

## Impacto
- [x] Quebra compatibilidade com algo existente? E-mails antigos apontam para a aba que saiu das Configurações.
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

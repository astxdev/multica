# feat(ext): adicionar widget flutuante de ajuda dos fluxos

**Data**: 17/12/2026
**Branch**: astx/ajuda-flutuante

## O que foi alterado
Botão flutuante acima do chat que abre um painel com o vídeo tutorial de fluxos (embed do YouTube), capítulos clicáveis, dúvidas rápidas e atalho para a aba Fluxos.

## Por que foi alterado
Dar ajuda dentro da plataforma para quem vai criar um fluxo. O menu de ajuda existente aponta para a documentação do upstream e não cobre os fluxos do fork.

## Arquivos modificados
- `packages/ext-agents/help-widget.tsx` — componente do botão e do painel
- `packages/ext-agents/index.tsx` — exporta o componente
- `apps/web/app/[workspaceSlug]/(dashboard)/layout.tsx` — monta o componente no dashboard
- `FORK.md` — registra o novo ponto de ligação no upstream

## Como testar
1. Com `FF_EXT_FLOWS=true`, entre como owner ou admin
2. Clique no botão de capelo acima do chat
3. Clique em um capítulo: o vídeo abre no trecho correspondente
4. Clique em "Abrir meus fluxos": abre Configurações > Fluxos

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

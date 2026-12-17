# feat(ext): importar agentes por .zip

**Data**: 17/12/2026
**Branch**: astx/importar-agentes-zip

## O que foi alterado
Botão "Importar .zip" na tela de Agentes (web e desktop), com prévia antes de criar. Cria o agente com descrição, orientação, arquivos de consulta e skills. O export de agentes passa a gerar `AGENT.md` com nome, descrição e modelo.

## Por que foi alterado
Agentes preparados fora do Multica precisavam ser recriados à mão, campo por campo e skill por skill.

## Arquivos modificados
- `packages/ext-agents/agent-import.ts` — leitura do .zip e ordem das escritas
- `packages/ext-agents/agent-import.test.ts` — testes de formatos e falhas parciais
- `packages/ext-agents/agent-import-dialog.tsx` — botão e prévia
- `packages/ext-agents/index.tsx`, `package.json` — export e dependência `fflate`
- `packages/views/agents/components/agents-page.tsx` — slot `headerExtra`
- `apps/web/.../agents/page.tsx`, `apps/desktop/...` — injeção do botão
- `server/internal/handler/agent_export_archive.go` — export em `AGENT.md`
- `server/internal/handler/agent_export_archive_test.go` — teste do formato
- `server/cmd/server/router.go` — comentário da rota

## Como testar
1. Em Agentes, clique em "Importar .zip" e escolha um zip com uma pasta contendo `AGENT.md` ou `AGENTE.md`
2. Escolha o runtime e importe: o agente aparece como privado, com as skills vinculadas
3. Exporte o agente e importe o arquivo gerado: nome, descrição e modelo são preservados

## Impacto
- [x] Quebra compatibilidade com algo existente? O export troca `INSTRUCTIONS.md` por `AGENT.md` (o importador lê os dois)
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

# fix(ext): não entregar skill nunca publicada aos agentes

**Data**: 17/12/2026
**Branch**: astx/fase-5-fluxos

## O que foi alterado
Com `FF_EXT_VERSIONS` ligada, uma skill sem nenhuma versão publicada não é entregue ao agente. Uma migration publica como v1 as skills que já existem.

## Por que foi alterado
O rascunho de uma skill nunca publicada chegava ao agente, contrariando o RF-16.

## Arquivos modificados
- `server/internal/ext/versions.go` — erro `ErrSkillUnpublished`
- `server/internal/service/task.go` — omite a skill não publicada na entrega
- `server/internal/ext/versions_test.go` — testes da regra e da migration
- `server/migrations/9015_ext_skill_version_baseline.*.sql` — v1 das skills existentes
- `packages/ext-agents/versions-tabs.tsx` — texto da tela
- `FORK.md` — comportamento e tetos de custo

## Como testar
1. Crie uma skill, atribua a um agente e rode uma tarefa: a skill não chega
2. Publique em Configurações > Versões de skills e rode de novo: a skill chega

## Impacto
- [x] Quebra compatibilidade com algo existente? Skills novas precisam ser publicadas antes de chegar ao agente
- [x] Requer migration de banco? 9015
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? Sim, por causa do passo de publicação

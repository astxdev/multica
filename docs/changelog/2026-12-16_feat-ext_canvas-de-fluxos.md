# feat(ext): adicionar editor visual de fluxos

**Data**: 16/12/2026
**Branch**: astx/fase-5-fluxos

## O que foi alterado
Aba "Fluxos" com editor em tela cheia (React Flow): nós, conexões, painel lateral, publicação, gatilhos, execuções com status por nó e aviso de contrato incompatível.

## Por que foi alterado
RF-24, RF-27 e RF-30 (Fase 5, interface).

## Arquivos modificados
- `packages/ext-agents/flow*.ts(x)` — tela, parsers e testes
- `packages/ext-agents/package.json`, `pnpm-lock.yaml` — `@xyflow/react`
- `docker-compose.ext.yml`, `deploy/ext/env.example`, `FORK.md` — flag e documentação

## Como testar
1. `FF_EXT_FLOWS=true`
2. Configurações > Fluxos: criar, montar, publicar e rodar

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [x] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

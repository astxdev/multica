# feat(ext): adicionar executor de fluxos e API

**Data**: 16/12/2026
**Branch**: astx/fase-5-fluxos

## O que foi alterado
Modelo de grafo, executor persistido no Postgres, API de fluxos, publicação como serviço, gatilhos manual, webhook e agendado, aprovação humana e retry por nó.

## Por que foi alterado
RF-25, RF-26, RF-28 e RF-29 (Fase 5, backend).

## Arquivos modificados
- `server/internal/ext/flow_*.go` — grafo, executor, API e testes
- `server/migrations/9010_*` a `9014_*` — tabelas e índices
- `server/cmd/server/ext_flows.go`, `router.go` — ligação com o IssueService

## Como testar
1. `FF_EXT_FLOWS=true`
2. Criar, publicar e rodar um fluxo pela API `/api/ext/flows`

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco?
- [x] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

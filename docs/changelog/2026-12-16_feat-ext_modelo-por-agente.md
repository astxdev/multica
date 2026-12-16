# feat(ext): modelo por agente via LiteLLM

**Data**: 16/12/2026
**Branch**: astx/multica

## O que foi alterado
Catálogo de modelos por workspace, vínculo agente × modelo e injeção do gateway no claim da task: o agente recebe uma chave virtual de 24h, restrita a um modelo e com orçamento por task.

## Por que foi alterado
RF-01 a RF-04 de REQUISITOS-n8n.

## Arquivos modificados
- `server/internal/ext/gateway.go` — resolução do modelo e emissão da chave
- `server/internal/ext/api.go` — rotas `/api/ext` (owner/admin, só humanos)
- `server/internal/ext/gateway_test.go` — testes de integração
- `server/internal/handler/handler.go`, `daemon.go` — gancho no claim (FORK)
- `server/cmd/server/router.go` — ligação do gateway e das rotas (FORK)

## Como testar
1. `cd server && DATABASE_URL=... go test ./internal/ext/`
2. Esperado: agente vinculado recebe chave virtual; LiteLLM fora do ar faz a task falhar, sem cair nas credenciais do host

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não, desligado por padrão
- [ ] Requer migration de banco? Não além das 9001/9002
- [x] Requer variável de ambiente nova? Sim: `FF_EXT_MODEL_GATEWAY`, `MULTICA_EXT_LITELLM_URL`, `MULTICA_EXT_LITELLM_AGENT_URL`, `MULTICA_EXT_LITELLM_MASTER_KEY`
- [ ] Requer comunicar o time?

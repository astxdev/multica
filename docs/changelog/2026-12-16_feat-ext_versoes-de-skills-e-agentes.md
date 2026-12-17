# feat(ext): adicionar versões de skills, versões de agentes e histórico de execuções

**Data**: 16/12/2026
**Branch**: astx/fase-3-skills

## O que foi alterado
Publicação de versões imutáveis de skills, fixação de versão por agente, registro da versão do agente em cada task e tela com as últimas execuções.

## Por que foi alterado
RF-16, RF-17, RF-22 e parte do RF-32 (Fases 3 e 4).

## Arquivos modificados
- `server/internal/ext/versions*.go` — domínio, API e testes
- `server/migrations/9006_*` a `9008_*` — tabelas e índices `ext_*`
- `server/internal/service/task.go`, `server/internal/handler/*`, `server/cmd/server/router.go` — pontos de ligação
- `packages/ext-agents/*` — abas "Versões de skills" e "Execuções"

## Como testar
1. Ligar `FF_EXT_VERSIONS=true`
2. Publicar uma skill, editá-la e rodar um agente: ele recebe a versão publicada

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco?
- [x] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

# feat(ext): adicionar ficha do agente e ligar a flag de versões

**Data**: 16/12/2026
**Branch**: astx/fase-3-skills

## O que foi alterado
Aba "Equipe de agentes" com a ficha de cada agente, responsável humano e contratos de entrada/saída. Mudança na ficha gera nova versão do agente. `FF_EXT_VERSIONS` ligada no compose do fork.

## Por que foi alterado
RF-21 e RF-22, fechando a Fase 3.

## Arquivos modificados
- `server/internal/ext/agent_card.go` — API da ficha
- `server/internal/ext/versions.go` — ficha entra no fingerprint da versão
- `server/migrations/9009_*` — tabela `ext_agent_profile`
- `packages/ext-agents/agent-cards-*` — tela, parser e testes
- `docker-compose.ext.yml`, `deploy/ext/env.example`, `FORK.md` — flag e documentação

## Como testar
1. Configurações > Equipe de agentes
2. Definir responsável e um contrato de saída, salvar
3. Rodar o agente: a versão dele sobe

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco?
- [x] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

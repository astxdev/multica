# chore(ext): adicionar compose do LiteLLM e FORK.md

**Data**: 16/12/2026
**Branch**: astx/multica

## O que foi alterado
Overlay de Docker Compose com o LiteLLM e seu banco, variáveis e flags do fork, config de exemplo dos modelos e o `FORK.md`.

## Por que foi alterado
Fase 0 de REQUISITOS-n8n. O compose de self-host do upstream não repassa as variáveis `FF_EXT_*` ao backend.

## Arquivos modificados
- `docker-compose.ext.yml` — LiteLLM, banco do LiteLLM e env do backend
- `deploy/ext/litellm-config.yaml` — modelos de exemplo
- `deploy/ext/env.example` — variáveis necessárias
- `FORK.md` — módulos, pontos de ligação, como subir, limitações

## Como testar
1. Preencher no `.env` as variáveis de `deploy/ext/env.example`
2. Rodar o comando de "Subir com o fork" do `FORK.md`
3. Esperado: `litellm` fica healthy e a aba "Modelos e limites" aparece para owner/admin

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não, é um overlay opcional
- [ ] Requer migration de banco? Não
- [x] Requer variável de ambiente nova? Sim, ver `deploy/ext/env.example`
- [ ] Requer comunicar o time?

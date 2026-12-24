# feat(ext): nó de requisição HTTP nos fluxos

**Data**: 24/12/2026
**Branch**: astx/fluxos-http

## O que foi alterado
- Nó novo **Requisição HTTP** (GET, POST, PUT, PATCH, DELETE), com variáveis no endereço, cabeçalhos e corpo. Saída: `status`, `corpo` e `tipo`.
- **Credenciais** em Configurações → Fluxos: um cabeçalho cifrado, enviado só por HTTPS ao domínio cadastrado.
- Endereços da rede interna são recusados, conferidos no IP já resolvido.
- A requisição não é reenviada sozinha: se o servidor cair no meio, o nó falha pedindo para conferir no destino.
- Resposta fora de 2xx faz o nó falhar; limite de 30 segundos e 1 MB. Redirecionamento só é seguido em GET sem credencial.

## Por que foi alterado
Fase 4 do plano: integrar com outros sistemas sem um nó por integração.

## Arquivos modificados
- `server/internal/ext/flow_http.go`, `flow_credentials.go` — nó, proteção de rede e credenciais
- `server/migrations/9025`, `9026` — tabela de credenciais
- `server/cmd/server/ext_flows.go` — envio fora do ciclo do executor
- `packages/ext-agents/` — editor, credenciais e importação

## Como testar
1. Nó HTTP com `https://example.com` → saída com `status: 200`.
2. Com `http://localhost:8080/health` → falha "rede interna".
3. Cadastre uma credencial e use-a em um endereço de outro domínio → falha antes de enviar.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco? (9025, 9026)
- [ ] Requer variável de ambiente nova? (usa a `EXT_SECRETS_KEY` das redes sociais, só para credenciais)
- [x] Requer comunicar o time? (fluxos passam a chamar sistemas externos, inclusive no teste passo a passo)

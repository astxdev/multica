# fix(web): aumenta o limite de upload do proxy para 100 MB

**Data**: 26/12/2026
**Branch**: fix/limite-upload-proxy

## O que foi alterado
`experimental.proxyClientMaxBodySize` passou a ser `100mb` no `next.config.ts` do app web, o mesmo teto do servidor (`maxUploadSize`).

## Por que foi alterado
O `proxy.ts` guarda o corpo das requisições de `/api` antes de repassar ao backend, e o Next corta em 10 MB por padrão. Um reel de 30 MB falhou três vezes com erro 500 em `POST /api/upload-file`; comprimido para 6,5 MB, subiu.

## Arquivos modificados
- `apps/web/next.config.ts`: limite do corpo no proxy
- `FORK.md`: registro do ponto de ligação no upstream

## Como testar
1. Publicar a imagem nova do web.
2. Anexar em uma issue um arquivo entre 10 MB e 100 MB.
3. O anexo sobe sem erro e o arquivo baixado tem o mesmo tamanho.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

Observação: o proxy guarda o corpo em memória, então envios grandes simultâneos usam mais RAM no container web.

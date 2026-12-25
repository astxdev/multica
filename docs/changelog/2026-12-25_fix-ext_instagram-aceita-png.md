# fix(ext): converter a arte para JPEG na publicação

**Data**: 25/12/2026
**Branch**: astx/instagram-jpeg

## O que foi alterado
A Meta passa a buscar a arte em `/api/ext-media/{id}.jpg`, que converte PNG e GIF para JPEG.

## Por que foi alterado
O Instagram só aceita JPEG: artes em PNG falhavam na publicação.

## Arquivos modificados
- `server/internal/ext/social_jpeg.go` — conversão
- `server/internal/handler/ext_social_media.go` — rota assinada
- `server/cmd/server/router.go` — registro da rota
- `deploy/ext/agente-social.md`, `FORK.md` — documentação

## Como testar
1. Publicar no Instagram, por um fluxo, um post com arte em PNG.
2. O post sai no perfil.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova? Não, mas o Instagram exige `MULTICA_PUBLIC_URL` definida.
- [ ] Requer comunicar o time?

# feat(ext): publicar reels e aprovar vídeo pelo link do cliente

**Data**: 26/12/2026
**Branch**: astx/reels-publicacao

## O que foi alterado
- Um vídeo MP4/MOV entregue na issue vira um reel: entra no envio por WhatsApp, na aprovação e na publicação.
- A página de aprovação do cliente mostra o vídeo com player.
- O publicador envia reels ao Instagram e ao Facebook (com agendamento no Facebook).

## Por que foi alterado
Os fluxos de social passaram a produzir reels, que antes só podiam ser publicados à mão.

## Arquivos modificados
- `server/internal/ext/social_node.go` — escolha da mídia (imagens ou o vídeo mais recente)
- `server/internal/ext/social_meta.go`, `social_meta_reels.go` — chamadas de Reels à Meta
- `server/internal/ext/social_publisher.go` — entrega de reels
- `server/internal/ext/client_approval*.go` — player na página e mensagens
- `server/internal/handler/ext_social_media.go`, `server/cmd/server/ext_flows.go` — URL pública do vídeo
- `server/internal/ext/social_reels_test.go`, `social_published_test.go` — testes
- `deploy/ext/agente-social.md`, `FORK.md` — documentação

## Como testar
1. Anexar um MP4 num post com o bloco json e enviar para aprovação.
2. Abrir o link no celular: o vídeo toca e os botões de aprovar aparecem.
3. Aprovar e conferir o reel agendado nas duas redes.

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não (links e posts de imagem continuam iguais)
- [ ] Requer migration de banco? Não
- [ ] Requer variável de ambiente nova? Não (`MULTICA_PUBLIC_URL` em https é obrigatória para reels)
- [ ] Requer comunicar o time? Sim: vídeo anexado numa issue de post passa a ser publicado como reel

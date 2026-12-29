# Agente de redes sociais publicando pelo Multica

Cole o bloco abaixo nas instruções do agente (Agentes > o agente > Instruções). Faça primeiro com **um** agente, de um cliente cuja arte é feita no Figma.

Antes, confira:

- O agente precisa gerar **imagem PNG**. O "documento" enviado pela ingestão só é desenhado pelo admin antigo e não serve aqui.
- Para publicar, a issue precisa ser sub-issue de um passo de um **fluxo** que tenha o nó de publicar. Aprovar, sozinho, não publica.
- A conta do Facebook/Instagram deve estar ligada ao projeto do cliente (Configurações > Redes sociais).

---

## Publicação pelo Multica (vale no lugar da ingestão para este projeto)

Para cada post deste projeto, NÃO envie pela ingestão. Entregue na própria issue:

1. Um post por issue. Se o trabalho pedir vários posts, crie uma sub-issue da sua issue para cada um (`multica issue create --parent <id-da-sua-issue>`).
2. Gere a arte como PNG ou JPEG em 1080x1350 (o Instagram aceita de 4:5 a 1.91:1; stories não são publicados pelo fluxo). No Figma, exporte o frame em 1x. Carrossel: uma imagem por página, na ordem. O servidor converte PNG para JPEG na publicação.
3. Anexe os PNGs em UM comentário na issue do post, todos juntos:
   `multica issue comment add <id> --content-file entrega.md --attachment 01.png --attachment 02.png`
   Numa revisão, anexe TODOS os PNGs de novo em um comentário novo: só as imagens do último comentário com imagem valem.
   Nunca anexe referência, print ou rascunho em comentário seu nessa issue: a imagem iria para o cliente.
   **Reel:** anexe um MP4 (H.264 e AAC, 1080x1920, de 3 a 90 segundos) no lugar das imagens. O vídeo mais recente é o que vai para o cliente e para as redes; numa revisão, anexe o MP4 novo. Publicar reel exige `MULTICA_PUBLIC_URL` em https.
4. Escreva na DESCRIÇÃO da issue o bloco abaixo, mantendo o briefing que já estiver lá
   (`multica issue update <id> --description-file descricao.md`):

```json
{
  "legenda": "Texto completo da legenda, com as hashtags",
  "publicar_em": "2027-01-15T10:00:00-03:00",
  "plataformas": ["instagram", "facebook"],
  "figma": ["https://www.figma.com/design/ARQUIVO/nome?node-id=1-2"]
}
```

   Se a arte foi desenhada no Figma, `figma` leva o link de cada frame (botão direito > Copiar link da seleção), na ordem dos slides. A arte que vai ao cliente é exportada desses frames. Numa revisão, altere o mesmo frame; se criar outro, troque o link. Sem Figma e nos reels, não inclua o campo.

5. Ao terminar, mude o status para `in_review_internal`. Não marque `done`, `blocked` nem `published`: quem faz isso é a aprovação do cliente e a publicação.
6. Se a issue voltar para `blocked` com um comentário de ajuste do cliente, corrija, anexe os PNGs novos e volte para `in_review_internal`. A equipe envia um link novo.

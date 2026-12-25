# feat(ext): aprovação em lote e nova tela do cliente

**Data**: 25/12/2026
**Branch**: astx/aprovacao-lote

## O que foi alterado
- Issue em "In Review - External" sempre mostra a seção de aprovação, dizendo o que falta quando o post não está pronto.
- "Enviar N posts em um link": os posts em revisão externa do mesmo projeto vão em um link só, com um lembrete só.
- Tela do cliente refeita para celular, com a marca ASTX: carrossel, comentário, aprovar ou pedir ajuste por post e "aprovar todos".
- O comentário do cliente também é registrado na issue quando ele aprova.

## Por que foi alterado
Com vários posts, o cliente recebia um link por post, e a tela era muito simples.

## Arquivos modificados
- `server/internal/ext/client_approval_batch.go` — posts candidatos e link em lote
- `server/internal/ext/client_approval_page.go` e `approval_assets/` — nova tela, logo e fontes (OFL)
- `server/internal/ext/client_approval.go`, `client_approval_send.go` — contato compartilhado e lembrete por lote
- `server/cmd/server/ext_flows.go` — comentário da aprovação
- `server/migrations/9036_*`, `9037_*` — coluna `batch_hash` e índice
- `packages/ext-agents/approval-section.tsx`, `approval-batch.tsx`, `approval-api.ts`
- `packages/views/issues/components/ext-issue-slot.tsx`, `issue-detail.tsx` — a seção recebe o status

## Como testar
1. Deixe duas issues do mesmo projeto, com bloco do post e arte, em "In Review - External".
2. Abra uma delas e clique em "Enviar 2 posts em um link".
3. Abra o link no celular, peça ajuste em um post e aprove o outro.
4. A primeira issue vai para "Blocked" com o comentário, a segunda para "Done".

## Impacto
- [ ] Quebra compatibilidade com algo existente? Links antigos continuam funcionando.
- [x] Requer migration de banco? Sim, 9036 e 9037.
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

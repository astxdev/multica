# feat(ext): limite da assinatura Claude e custo por cliente nos relatórios

**Data**: 31/12/2026
**Branch**: astx/limite-claude-e-custo-por-cliente

## O que foi alterado
A aba "Relatórios" dos fluxos ganhou o limite da sessão de 5 horas e da semana e uma tabela que divide a mensalidade da assinatura entre os clientes. A tabela de preços do app recebeu os modelos 5.5 e 5.6. Na VPS, um timer lê o limite a cada 30 minutos.

## Por que foi alterado
O custo do relatório é uma estimativa a preço de API, muito acima do que se paga na assinatura, e não havia como ver quanto do limite resta nem quanto cada cliente consome.

## Arquivos modificados
- `server/migrations/9052_ext_claude_subscription.*` — tabelas `ext_claude_limit` e `ext_subscription`
- `server/internal/ext/subscription_api.go` (+ teste) — `GET/PUT /api/ext/claude-subscription`
- `server/internal/ext/flow_api.go`, `workspace.go` — rotas e limpeza na exclusão do workspace
- `server/internal/handler/workspace_delete_manifest_test.go` — classifica as tabelas novas
- `packages/ext-agents/subscription-api.ts`, `subscription-section.tsx` (+ teste) — leitura, rateio e tela
- `packages/ext-agents/reports-view.tsx`, `keys.ts` — inclui a seção na aba
- `packages/views/runtimes/utils.ts` (+ teste) — preços dos modelos 5.5 e 5.6
- `deploy/ext/claude-limit.{sh,service,timer}` — leitura do limite na VPS
- `FORK.md` — documentação, inclusive o ajuste do Claude Code na VPS

## Como testar
1. `DATABASE_URL=... go test ./internal/ext ./internal/handler` em `server/` e `pnpm test` e `pnpm typecheck` na raiz.
2. Na VPS: `systemctl start claude-limit.service` e conferir `ext_claude_limit`.
3. Abrir Fluxos > Relatórios: os dois cartões de limite e a tabela por cliente aparecem.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco? (9052, só tabelas novas)
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? (o Claude Code da VPS passou para 2.1.358, com tarefas em segundo plano desligadas)

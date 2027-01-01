# FORK.md

O que este fork (astx) acrescenta ao Multica e onde ele encosta no código do upstream. Consulte antes de fazer merge do upstream.

## Módulos próprios

| Caminho | Conteúdo |
| --- | --- |
| `server/internal/ext/` | Feature flags, catálogo de modelos, gateway LiteLLM, limite por runtime, API `/api/ext` |
| `server/internal/ext/client/`, `client_*.go` | Ficha do cliente (marca, pastas do Drive, arquivos, catálogo) e a API `/api/ext-brand` lida pelos agentes |
| `server/internal/ext/subscription_api.go`, `deploy/ext/claude-limit.*` | Limite da assinatura Claude e custo por cliente (ver seção abaixo) |
| `deploy/ext/import-astx.py` | Recria clientes a partir de um backup do banco da plataforma ASTX |
| `server/internal/ext/client_approval*.go` | Aprovação do post pelo cliente: links, página pública `/api/ext-approval/{token}` e barreira no nó de publicar |
| `server/internal/ext/client_adjust.go` | O que a resposta do cliente vira na issue: comentário e, no pedido de ajuste, tarefa para o agente que fez a arte |
| `server/migrations/9001_*` em diante | Tabelas `ext_*` (migrations do fork começam em 9001) |
| `server/pkg/db/generated/ext_dbtx.go` | Expõe o `DBTX` do sqlc para o módulo `ext`. Arquivo próprio dentro de um diretório gerado |
| `packages/ext-agents/` | Abas "Modelos e limites", "Guardrails", "Equipe de agentes", "Versões de skills", "Execuções" e "Fluxos" nas Configurações do app web |
| `docker-compose.ext.yml`, `deploy/ext/` | LiteLLM e variáveis do fork para self-host |

## Pontos de ligação no upstream

Todos levam um comentário `FORK:` (exceto JSON, que não aceita comentário). `grep -rn "FORK:"` encontra os demais.

| Arquivo | Mudança |
| --- | --- |
| `server/cmd/server/router.go` | Liga o gateway, o limitador e as rotas `/api/ext` e `/api/ext-brand` (`ext_clients.go`, arquivo próprio) |
| `server/internal/handler/handler.go` | Campos `ModelGateway` e `Guardrails` |
| `server/internal/handler/daemon.go` | No claim da task: modelo do gateway e argumentos dos guardrails |
| `server/internal/handler/workspace.go` | Limpa as tabelas `ext_*` ao excluir o workspace |
| `server/internal/handler/workspace_delete_manifest_test.go` | Classifica as tabelas `ext_*` no manifesto de exclusão |
| `server/pkg/agent/claude.go` | Propaga o subtype `error_max_budget_usd` do Claude Code (RF-12) |
| `server/cmd/server/ext_flows.go` | Arquivo próprio: liga o executor de fluxos ao `IssueService` e inicia o publicador de redes sociais (`startSocialPublisher`, chamado no `router.go`) |
| `server/internal/handler/ext_social_media.go` | Arquivo próprio: entrega ao publicador de redes sociais o link público e os bytes dos anexos |
| `server/internal/handler/ext_figma.go` | Arquivo próprio: grava no post, como comentário com anexos, a arte exportada do Figma |
| `server/internal/service/task.go` | Hook `ClaimGuard` dentro da transação de claim; `SkillVersions` na entrega das skills |
| `packages/core/api/client.ts` | Métodos `extRequest` e `extUpload` |
| `packages/views/runtimes/utils.ts` | Preços dos modelos Claude 5.5 e 5.6 |
| `apps/web/app/[workspaceSlug]/(dashboard)/settings/page.tsx` | Injeta a aba via `extraAccountTabs` |
| `apps/web/app/[workspaceSlug]/(dashboard)/layout.tsx` | Monta o botão flutuante de ajuda (o vídeo é um embed do YouTube) e preenche o espaço da lateral da issue |
| `packages/views/issues/components/issue-detail.tsx` (+ `ext-issue-slot.tsx`, `index.ts`) | Espaço na lateral da issue, usado pela seção "Aprovação do cliente" |
| `apps/web/next.config.ts` | `@multica/ext-agents` em `transpilePackages`; `proxyClientMaxBodySize` em 100 MB (o padrão de 10 MB do Next derrubava o envio de vídeos); `proxyTimeout` em 5 min (o padrão de 30 s cortava o envio para aprovação, que antes exporta a arte do Figma em blocos de 8 frames, 4 de cada vez) |
| `apps/web/app/globals.css` | `@source` do Tailwind para o pacote do fork |
| `apps/web/package.json` | Dependência `@multica/ext-agents` |
| `Dockerfile.web` | Copia o `package.json` de `packages/ext-agents` |
| `server/go.mod` | Dependência `github.com/dop251/goja` (nó de código dos fluxos), que atualiza `golang.org/x/text` e `x/sync` |

## Feature flags

Desligadas por padrão no servidor. O `docker-compose.ext.yml` liga todas.

- `FF_EXT_MODEL_GATEWAY=true`: catálogo de modelos e modelo por agente
- `FF_EXT_RUNTIME_LIMITS=true`: limite de execuções paralelas por runtime
- `FF_EXT_GUARDRAILS=true`: perfis de guardrail, aprovação humana e teto de custo
- `FF_EXT_VERSIONS=true`: ficha do agente, versões de skills e de agentes, histórico de execuções
- `FF_EXT_FLOWS=true`: fluxos de agentes (canvas, executor, webhook em `/api/ext-hooks/{token}` e agenda)
- `FF_EXT_CLIENT_APPROVAL=true`: o nó de publicar só enfileira posts aprovados pelo cliente, cada um assim que aprovado (o nó conclui quando todos estiverem na fila, publicados ou cancelados). Desligada também no compose: ao ligar, fluxos com publicação passam a esperar o cliente. Envio e lembrete por WhatsApp: `deploy/ext/HERMES.md`
- `FF_EXT_CLIENT_AUTO_ADJUST=true`: um pedido de ajuste do cliente aciona o agente que entregou a última arte ou vídeo do post; o resultado volta para a revisão interna e nada é reenviado sozinho. O texto do cliente vem de um link público: ele vai citado, sem menções, e a tarefa se limita àquele post, o que reduz mas não elimina o risco de instrução maliciosa. Desligada por padrão.

## Status "published" e regras da publicação

- Status próprio do fork, depois de `done` (migrations 9033/9034). Conta como concluído em todo lugar onde `done` conta. **No merge do upstream:** uma migration nova que recrie `issue_status_check` precisa manter `published`, e todo ponto novo que compare `status = 'done'` precisa incluí-lo.
- Resposta do cliente: aprovar leva a `done`, pedir ajuste leva a `blocked`. Com todos os posts no ar, a issue vai para `published`.
- Arte do post: imagens do último comentário de agente que tenha imagens, ou as anexadas na própria issue depois dele. Imagens em comentários de pessoas não entram.
- Uma conta social pode ser ligada a um projeto; o nó de publicar recusa posts de outro projeto.
- Instruções para os agentes: `deploy/ext/agente-social.md`.
- **Importar páginas** (`social_import.go`, `social-import-dialog.tsx`): um token de usuário estendido ou de usuário do sistema cria uma conexão por Página; só o token de cada Página é guardado, a menos que a pessoa marque para salvar o da conta (`ext_social_account`, `social_account.go`): cifrado, um por workspace, nunca devolvido pela API.
- **Reels:** um vídeo MP4/MOV entregue na issue vira reel no Instagram e no Facebook (`social_meta_reels.go`) e aparece com player na página do cliente. A Meta baixa o arquivo pela rota `signed-download` já existente; não há envio por upload, então `MULTICA_PUBLIC_URL` é obrigatória.
- O Instagram só aceita JPEG: a Meta busca a arte em `/api/ext-media/{id}.jpg` (rota em `router.go`), que converte na entrega.

## Envio para o cliente (`FF_EXT_CLIENT_APPROVAL`)

- Só vai no link o post que está em revisão externa (`in_review`), no nó "Enviar para o cliente", no "Gerar link", no "Enviar no WhatsApp" e no envio em lote. O servidor não move o post para lá: é decisão de uma pessoa.
- O nó segue em andamento enquanto houver post do passo que ainda não foi enviado nem encerrado; os que chegarem depois vão em outro link.

## Arte vinda do Figma (`FF_EXT_CLIENT_APPROVAL`)

- O post que tem `"figma": [links]` no bloco json usa o Figma como fonte da arte. Antes de criar um link para o cliente (nó "Enviar para o cliente", "Gerar link", "Enviar no WhatsApp" e envio em lote) o servidor exporta os frames em PNG 1x (`figma.go`, `figma_sync.go`). No fluxo, isso acontece quando o post chega à revisão externa.
- Só há entrega nova quando os pixels mudam: um comentário "Arte atualizada a partir do Figma", em nome de quem pediu, registrado em `ext_figma_export`. É essa tabela que faz as imagens de um comentário de pessoa contarem como arte.
- Se a exportação falhar, nenhum link é criado e o nó falha: o cliente não recebe arte antiga.
- Botão **Atualizar do Figma** na seção "Aprovação do cliente" da issue. Token pessoal (escopo `file_content:read`) em Configurações > Redes sociais, cifrado com `EXT_SECRETS_KEY`.
- Com o campo `figma`, uma arte anexada à mão é substituída no próximo envio. Para usar o arquivo anexado, apague o campo.
- O limite de chamadas do Figma depende do assento e do plano onde está o arquivo; assentos View e Collab não servem.

## Ficha do cliente (`FF_EXT_CLIENTS`)

- Tela **Clientes** na barra lateral, só para dono e admin.
- Cada cliente tem uma chave própria, guardada só como hash e mostrada uma vez. Ela lê apenas aquele cliente.
- `/api/ext-brand` responde no mesmo formato da API de ingestão da plataforma ASTX. Para um agente passar a ler do Multica, troque `ASTX_BRAND_URL` (termina em `/api/ext-brand/brand-assets`) e `ASTX_INGEST_KEY`. Só leitura de marca e registro de catálogo: não há entrega de posts nem envio de arquivos por essa API.
- Os links de download valem 1 hora e caem quando a chave é trocada ou revogada. `MULTICA_PUBLIC_URL` define o endereço deles.
- Excluir o workspace apaga as linhas, mas não os objetos no armazenamento. Excluir o cliente apaga os dois.
- **Criar equipe do cliente** (`squad-plan.ts`, `squad-api.ts`, `squad-section.tsx`): a ficha cria, pelas APIs que já existem, o que faltar entre projeto, skill `brand-<cliente>`, os agentes dos serviços marcados (mídias sociais, SEO e site), a chave (copiada de um agente do cliente quando houver), e os fluxos padrão de mídias sociais e SEO (`flow-templates.ts`) em rascunho. Marcar um serviço novo na ficha e salvar dispara a criação sozinho. Um "video editor" antigo com a skill da marca conta como o agente de vídeo. Não regrava agente, skill nem fluxo existente, e não altera agente que ainda usa a skill `astx-agencia`. Exige a skill `entrega-multica` no workspace.

## Ligar sem o LiteLLM

Guardrails e limite por runtime não dependem do LiteLLM. Sem o `docker-compose.ext.yml`, basta passar as flags ao backend no seu `docker-compose.override.yml`:

```yaml
services:
  backend:
    environment:
      FF_EXT_GUARDRAILS: "true"
      FF_EXT_RUNTIME_LIMITS: "true"
```

## Como os guardrails funcionam

No claim da task, o servidor acrescenta aos `custom_args` do agente um `--settings` com um hook `PreToolUse` (e `--max-turns` / `--max-budget-usd` quando há teto). O hook consulta `POST /api/ext-guard/check` com o token da task antes de cada ferramenta e nega se o servidor não responder. O daemon não é modificado; o host dele precisa de `sh` e `curl`.

## Subir com o fork

As imagens oficiais não têm o código do fork: o build precisa sair deste checkout.

1. Acrescente as variáveis de `deploy/ext/env.example` ao `.env` e preencha.
2. Ajuste os modelos em `deploy/ext/litellm-config.yaml`.
3. Suba:

```bash
docker compose -f docker-compose.selfhost.yml \
  -f docker-compose.selfhost.build.yml \
  -f docker-compose.ext.yml up -d --build
```

4. No app web, em Configurações > Modelos e limites, cadastre os modelos usando como "ID no gateway" o `model_name` do LiteLLM. A aba só aparece para owner/admin.

## Custo por nó dos fluxos

A aba "Custos" de `/flows` (`GET /api/ext/flow-costs`) mostra tokens e custo por fluxo, nó, execução e modelo. A tarefa de um agente conta no nó que abriu a issue, inclusive as sub-issues criadas a partir dela; a tarefa acionada por um comentário do nó "Comentar nas sub-issues" conta nesse nó (o comentário traz a marca `flow-step:`); o passo de um fluxo chamado conta no nó que o chamou. A aba "Relatórios" usa a mesma regra. O valor é uma estimativa pela tabela de preços do app quando o runtime não informa o custo, e não inclui serviços fora dos modelos (ElevenLabs, Higgsfield, Pexels).

## Assinatura Claude: limite e custo por cliente

A aba "Relatórios" de `/flows` mostra quanto resta da sessão de 5 horas e da semana e divide a mensalidade entre os clientes (`GET/PUT /api/ext/claude-subscription`).

- **Limite:** o timer `claude-limit.timer` roda na VPS a cada 30 minutos, faz uma chamada mínima no Haiku com o login do daemon e grava o percentual em `ext_claude_limit`. Instalação: copiar `claude-limit.sh` para `/opt/multica-ext/`, os dois arquivos do systemd para `/etc/systemd/system/` e `systemctl enable --now claude-limit.timer`. O percentual vem do evento `rate_limit_event`, que a Anthropic não documenta.
- **Cliente:** a tarefa conta no cliente do projeto da issue (ou da issue pai); sem projeto, o app reconhece o cliente pelo nome do agente.
- **Valores:** a mensalidade do período é dividida pelo consumo a preço de API. O "% do limite" estima a capacidade semanal a partir da última leitura com pelo menos 10% de uso; o uso fora do Multica é o percentual informado na tela. A conta do Claude é do servidor inteiro: com mais de um workspace, o limite aparece em todos.

### Claude Code na VPS

O daemon 0.4.43 encerra a tarefa no primeiro resultado, e o Claude Code 2.1.358 roda subagentes em segundo plano por padrão: a tarefa terminava antes da resposta, marcada como concluída. Por isso `/etc/systemd/system/multica-daemon.service.d/claude.conf` define `CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1`, `ANTHROPIC_MODEL=claude-opus-5[1m]` (o padrão que os agentes já usavam) e `DISABLE_AUTOUPDATER=1`. Para voltar à versão anterior: mover `~multica/.local/bin/claude-2.1.220` para `claude`, apagar o `claude.conf`, `systemctl daemon-reload` e reiniciar o daemon.

## Limitações conhecidas

- Só agentes com runtime Claude Code usam o gateway.
- O `modelo_fallback` é armazenado, mas a troca automática (RF-05) não está implementada.
- A aba existe só no app web; o desktop não foi alterado.
- Há dois tetos de custo: o do perfil de guardrail (`--max-budget-usd`, RF-12) e o `max_budget` da chave virtual do LiteLLM, que vale por task.
- Com `FF_EXT_VERSIONS` ligada, uma skill nunca publicada não é entregue aos agentes. A migration 9015 publica como v1 as skills que já existiam; skills criadas depois precisam ser publicadas em Configurações > Versões de skills.
- Guardrails valem para agentes com runtime Claude Code. Em outro runtime, ou em agente com skills do runtime desativadas, a task falha em vez de rodar sem guardrail.
- Regras `Bash(trecho)` comparam texto: servem para pedir aprovação de ações comuns, não contêm um agente hostil com Bash liberado. Para isso use "Somente leitura".
- Ao atingir o teto de custo a task termina como `failed` no upstream, com `error_max_budget_usd` na mensagem; a tela Execuções mostra "custo excedido". Exige daemon compilado deste fork.

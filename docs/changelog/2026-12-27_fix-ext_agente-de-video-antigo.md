# fix(ext): não criar um segundo agente de vídeo quando o cliente já tem um antigo

**Data**: 27/12/2026
**Branch**: astx/video-editor-antigo

## O que foi alterado
"Criar equipe do cliente" passa a contar um agente `social-media-video-editor-*` com a skill da marca do cliente como o agente de vídeo dele.

## Por que foi alterado
O nome antigo não era reconhecido, e o botão criaria um segundo agente de vídeo.

## Arquivos modificados
- `packages/ext-agents/squad-plan.ts` — regra de reconhecimento
- `packages/ext-agents/squad-api.ts` — usa a regra antes de criar
- `packages/ext-agents/squad-api.test.ts` — teste
- `FORK.md` — documentação

## Como testar
1. Abra um cliente cujo agente de vídeo tem o nome antigo.
2. Clique em "Criar equipe do cliente": o agente antigo aparece como "Já existia" e nenhum outro é criado.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

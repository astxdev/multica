# feat(ext): botão de criar a equipe do cliente

**Data**: 27/12/2026
**Branch**: astx/equipe-do-cliente

## O que foi alterado
A ficha do cliente ganhou o botão "Criar equipe do cliente". Ele cria o que faltar: projeto (e o liga à ficha), skill da marca, três agentes de mídias sociais, chave do cliente e um rascunho do fluxo copiado de outro cliente.

## Por que foi alterado
Cadastrar um cliente não criava nada; cada agente, skill, chave e fluxo era montado à mão.

## Arquivos modificados
- `packages/ext-agents/squad-plan.ts` — regras: nomes, instruções, skill da marca e cópia do fluxo
- `packages/ext-agents/squad-api.ts` — execução dos passos, repetível
- `packages/ext-agents/squad-section.tsx` — seção na ficha
- `packages/ext-agents/clients-page.tsx` — inclui a seção e recarrega o formulário quando o projeto é ligado
- `packages/ext-agents/squad-plan.test.ts`, `squad-api.test.ts` — testes
- `FORK.md` — documentação

## Como testar
1. Em Clientes, abra um cliente com o serviço Mídias sociais.
2. Clique em "Criar equipe do cliente": cada passo aparece como criado, já existia ou falhou.
3. Clique de novo: tudo aparece como já existia e nada é duplicado.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

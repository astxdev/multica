# feat(projects): contatos do cliente na barra lateral do projeto

**Data**: 19/12/2026
**Branch**: astx/contatos-do-projeto

## O que foi alterado
- Nova seção "Contatos do cliente" na barra lateral do projeto (web e desktop): vários contatos, cada primeiro nome ligado ao seu telefone/WhatsApp, com adicionar, editar e remover.
- Os contatos são resources do projeto com o tipo novo `contact` (`resource_ref: {name, phone}`). O servidor valida e padroniza o telefone no formato com país e sem símbolos (ex.: `5531971304754`): número com 10 ou 11 dígitos é tratado como brasileiro e recebe `55`, um `+` inicial mantém o país digitado, e `55` seguido de tamanho errado é recusado. Assim o mesmo número digitado de formas diferentes é reconhecido como duplicado.
- Todo agente que roda uma tarefa do projeto recebe os contatos no contexto (`.multica/project/resources.json` e seção Project Context), com a instrução de tratar a pessoa pelo primeiro nome e usar só o número ao lado dele.
- A seção Resources deixa de listar os contatos.

## Por que foi alterado
O agente que responde as mensagens do cliente (Hermes) precisa saber com quem fala e qual número é de cada pessoa, e isso ficava solto na descrição do projeto.

## Arquivos modificados
- `server/internal/handler/project_resource.go` — tipo `contact`, `validateContactRef` e `normalizePhone`
- `server/internal/handler/project_resource_test.go` — testes de validação, normalização e ciclo de vida
- `server/internal/daemon/execenv/runtime_config.go`, `runtime_config_sections.go`, `runtime_config_test.go` — linha do contato e orientação no contexto do agente
- `server/internal/service/builtin_skills/multica-projects-and-resources/` — `SKILL.md` e source map com o tipo novo
- `packages/core/types/project.ts`, `index.ts` — `ContactResourceRef` e o tipo `contact`
- `packages/views/projects/components/project-contacts-section.tsx` (+ teste) — a seção
- `packages/views/projects/components/project-resources-section.tsx`, `project-detail.tsx` (+ teste) — filtra contatos e monta a seção
- `packages/views/locales/{en,zh-Hans,ja,ko}/projects.json` — textos

## Como testar
1. Abra um projeto e, na barra lateral, clique em "Add contact" em "Client contacts".
2. Adicione "Maria" com `(11) 99999-8888` e "João" com `5521988887777`; ambos aparecem como `+55 (DD) ...`. Tente repetir o mesmo número de outra forma: deve ser recusado.
3. Rode uma tarefa de agente no projeto e confira os contatos em `.multica/project/resources.json`.

## Impacto
- [ ] Quebra compatibilidade com algo existente? Não: tipo de resource novo, sem mudança de schema
- [ ] Requer migration de banco? Não
- [ ] Requer variável de ambiente nova? Não
- [x] Requer comunicar o time? Sim: no app mobile os contatos aparecem como linha genérica em Resources (mobile não foi alterado)

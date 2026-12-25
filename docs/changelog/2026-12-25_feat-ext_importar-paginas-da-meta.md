# feat(ext): importar várias Páginas com um token da Meta

**Data**: 25/12/2026
**Branch**: astx/importar-paginas

## O que foi alterado
Botão **Importar páginas** em Configurações > Redes sociais: cola o token uma vez, escolhe as Páginas e o projeto de cada uma.

## Por que foi alterado
A agência atende muitos clientes, e copiar o token de cada Página é lento e sujeito a erro.

## Arquivos modificados
- `server/internal/ext/social_import.go` — listagem e importação
- `server/internal/ext/social_api.go` — rotas novas
- `packages/ext-agents/social-import-dialog.tsx`, `social-tab.tsx`, `social-api.ts` — tela

## Como testar
1. Gerar um token de usuário e estendê-lo no Depurador de token da Meta.
2. Importar páginas, escolher uma Página e um projeto.
3. Clicar em **Testar** na conexão criada.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [x] Requer comunicar o time? Sim, há um botão novo.

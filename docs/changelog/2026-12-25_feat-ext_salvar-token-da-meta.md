# feat(ext): salvar o token da Meta para importar Páginas

**Data**: 25/12/2026
**Branch**: astx/salvar-token

## O que foi alterado
Em **Importar páginas**, o token pode ser salvo (cifrado) e reaproveitado, trocado ou esquecido.

## Por que foi alterado
Conectar um cliente novo sem gerar e colar o token a cada vez.

## Arquivos modificados
- `server/migrations/9042_ext_social_account.*` — tabela nova
- `server/internal/ext/social_account.go`, `social_import.go`, `social_api.go`, `workspace.go` — guardar, usar e apagar
- `packages/ext-agents/social-import-dialog.tsx`, `social-api.ts`, `keys.ts` — tela

## Como testar
1. Importar páginas colando o token, com "Salvar este token" marcado.
2. Abrir de novo: aparece o token salvo e a validade. Buscar sem colar nada.
3. Clicar em **Esquecer token**: volta a pedir o token.

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [x] Requer migration de banco? Sim, aplicada ao subir o backend.
- [ ] Requer variável de ambiente nova? Não; usa `EXT_SECRETS_KEY`.
- [x] Requer comunicar o time? O token salvo alcança todas as Páginas do login usado.

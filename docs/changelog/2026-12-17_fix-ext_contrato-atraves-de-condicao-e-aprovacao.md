# fix(ext): avisar contrato incompatível através de condição e aprovação

**Data**: 17/12/2026
**Branch**: astx/fase-5-fluxos

## O que foi alterado
O aviso de compatibilidade de contratos (RF-27) passa a atravessar nós de condição e de aprovação humana.

## Por que foi alterado
Só conexões diretas entre dois agentes eram comparadas. Em `A → condição → B` ou `A → aprovação → B` nenhum aviso aparecia.

## Arquivos modificados
- `packages/ext-agents/flows-api.ts` — busca o próximo agente ignorando nós intermediários
- `packages/ext-agents/flows-api.test.ts` — casos com condição, aprovação, ramos e ciclo

## Como testar
1. Ligue A → condição → B, com B exigindo um campo que A não declara
2. O editor mostra o aviso no painel lateral

## Impacto
- [ ] Quebra compatibilidade com algo existente?
- [ ] Requer migration de banco?
- [ ] Requer variável de ambiente nova?
- [ ] Requer comunicar o time?

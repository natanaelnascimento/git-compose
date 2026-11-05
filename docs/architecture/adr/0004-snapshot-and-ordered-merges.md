# ADR-0004 — Snapshot e reconstrução com merges ordenados

- Status: aceito
- Data: 2026-11-04

**Evolução em 2026-11-05:** o escopo original abaixo é detalhado pelos [ADR-0007](0007-shared-revisions-and-atomic-promotion.md) e [ADR-0008](0008-checkpoint-resolution.md), que fecham D-02/D-03/D-04/D-06 para colaboração e promoção manual. Políticas automáticas permanecem futuras.

## Contexto

Atualizações de branches móveis e reuso de uma composição antiga tornam difícil explicar quais fontes entraram no resultado. A ordem dos merges influencia conflitos e resultado. Rebase ou squash alteraria o histórico esperado e poderia dificultar rastreamento.

## Decisão

Cada composição do MVP usa um repositório, uma branch-base explícita e uma lista ordenada de nomes de branches fonte. A execução resolve nomes para SHAs completos e os fixa num snapshot com a versão da definição.

Reconstruir a candidata num workspace isolado a partir do SHA da base, com merges convencionais `--no-ff` dos SHAs das fontes na ordem declarada. Não alterar, fazer rebase ou force push nas fontes. Uma fonte já ancestral do resultado gera etapa sem mudanças, conforme o comportamento de Git.

Capturar último resultado válido e fonte na primeira etapa conflitante. A branch de resolução parte desse resultado; desenvolvedor faz merge e resolve nela, e a ferramenta valida o vínculo estrutural ao snapshot antes de retomar. O [modelo de domínio](../domain-model.md) especifica a proposta mínima; transporte e permissões são D-04.

## Alternativas e consequências

Reaproveitar o resultado anterior reduz custo, mas deixa mudanças removidas e histórico residual. Rebase/squash altera semântica e fica fora do MVP. Recriar desde a base custa mais trabalho, mas fornece uma explicação consistente das entradas.

Tree SHA identifica a árvore preservada; commit SHA inclui pais e metadados. Datas, identidade, estratégia, versão do Git e atributos podem afetar reconstruções. Registrar o contexto e preservar objetos originais, sem prometer identidade binária universal. Histórico não relacionado falha de forma explícita; não habilitar sua fusão automaticamente.

Referência técnica: [Git merge](https://git-scm.com/docs/git-merge).

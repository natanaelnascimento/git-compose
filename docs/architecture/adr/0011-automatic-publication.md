# ADR-0011 — Promoção automática conservadora na reconciliação

- Status: aceito e implementado no terceiro incremento da etapa 3
- Data: 2026-11-15
- Resolve parcialmente: D-07; complementa os ADRs 0007, 0009 e 0010

**Evolução MR:** o [ADR-0012](0012-merge-request-evidence.md) acrescenta evidências opcionais de integração; mantém bloqueio por fonte ausente e remoção explícita. As menções a MR futuro abaixo registram o escopo original deste ADR.

**Evolução de remoção:** o [ADR-0013](0013-integrated-source-removal.md) permite remoção opt-in de fontes integradas e `sources: []`. Menções ao bloqueio obrigatório e remoção futura abaixo registram o contrato anterior.

## Contexto

O runner e o acompanhamento local já preparam/reutilizam revisões, mas sempre exigiam promoção manual. Automatizar essa decisão precisa de consentimento compartilhado, evidência atual e do mesmo protocolo de propriedade/CAS, sem tornar uma candidata divergente elegível apenas por repetir a rodada.

## Decisão

`share --mode manual|automatic` registra o modo na definição canônica. O padrão, inclusive ao editar uma composição automática sem a flag, é `manual`. Modo inválido é recusado antes de acessar o remoto. Alterar o modo usa o CAS de `share` e gera nova versão da definição; revisões de versões anteriores não são promovidas. O YAML local v1 não muda.

Somente `reconcile` e `watch` aplicam a política automática. `compose` continua local; `prepare` e `resume` apenas preservam; `promote` permanece uma escolha manual explícita em ambos os modos. Não adicionar uma flag local que contorne o modo compartilhado.

Após preservar ou reutilizar uma revisão pronta, comparar o snapshot com o da revisão **publicada**, restaurando seus objetos. Para branches presentes nos dois snapshots, aceitar apenas SHA igual ou avanço comprovado por ancestralidade; divergência ou evidência inconclusiva bloqueia a automação. A candidata continua preservada. Novas branches explicitamente incluídas por `share` não têm histórico anterior a comparar. Sem publicação anterior, uma candidata válida pode criar o destino se ele estiver ausente; não se presume propriedade de branch preexistente. Não consultar somente a candidata mais recente como referência de segurança: isso liberaria uma divergência na segunda rodada.

Consultar novamente as refs de base/fontes imediatamente antes de chamar o caso de uso `Promote`. Ausência ou qualquer diferença do snapshot produz `snapshot_changed` sem publicação. A promoção revalida versão da definição, tag/metadados e propriedade do destino; controle e branch estável são atualizados atomicamente com leases de SHAs explícitos. Preservar e promover continuam sendo duas operações: falha após a primeira deixa a candidata recuperável.

Se o destino já contém o resultado esperado e o adaptador confirma controle/destino, tratar `same_result` como sucesso sem escrita. Preservar o vínculo da publicação existente, inclusive se outra revisão tiver o mesmo resultado; Git não consegue proteger uma atualização de destino omitida por ser no-op. Não avançar metadados fingindo nova promoção.

O relatório local registra `reconciliation.publication` com `state` (`promoted`, `unchanged`, `blocked` ou `failed`), `target`, `revision` quando confirmada, `previousRevision` e `changes` da comparação com a publicação anterior, e `observedAt` da consulta final quando realizada. O bloco não entra nos metadados da revisão. `state: blocked` local pode coexistir com uma candidata remota `ready`: o bloqueio descreve a decisão automática desta rodada.

Histórico divergente/inconclusivo retorna `automatic_blocked`, saída 4, e encerra `watch` para inspeção. Promoção manual pode aprovar o snapshot e estabelecer uma nova referência publicada. `snapshot_changed` retorna 3 e permite uma nova rodada com backoff; CAS perdido, destino divergente, metadados incompatíveis ou resultado de push desconhecido encerram o acompanhamento. Nunca repetir cegamente o push. Os demais códigos e comportamentos seguem os ADRs anteriores.

## Alternativas e consequências

Uma flag apenas local permitiria instalações discordarem sobre a intenção de publicar; o modo canônico permite revisão e CAS. Bloquear toda automação até existir publicação manual reduziria a utilidade inicial, sem melhorar a prova de propriedade de um destino ausente. Comparar com a última candidata seria mais simples, mas enfraqueceria o bloqueio de histórico após preservação.

O schema de controle continua v1 com mais um valor conhecido de `mode`. Clientes antigos recusam `automatic` e revisões que o contenham, falhando de forma conservadora; atualizar todos os clientes antes de ativar. Voltar a `manual` não elimina revisões históricas automáticas nem restaura compatibilidade com clientes antigos. O limite de 8 MiB e a retenção sem GC continuam.

A consulta de entradas é evidência, não transação com as fontes. Branches podem mudar após a observação final; publica-se o snapshot validado e a próxima rodada observa mudanças posteriores. O CAS protege controle/definição e destino, sem bloquear escritores das fontes. O produto não executa builds, testes de negócio ou deploys, nem garante aprovação de CI/MR. Uso automático exige que o operador aceite esse critério de elegibilidade.

Fontes ausentes continuam bloqueando mesmo quando integradas por ancestralidade. Remoção automática, evidências MR, servidor e integrações de provedor continuam pendentes. Testes bare cobrem publicação, repetição, divergência persistente, ausência, conflito e corridas; não comprovam proteções/ACLs de um provedor real.

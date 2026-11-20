# Decisões arquiteturais

Um ADR **aceito** registra uma direção estabelecida, não comprova por si só uma funcionalidade pronta. Os ADRs 0006–0019 registram os escopos local, compartilhado, de reconciliação finita/contínua, de promoção automática, do servidor e da primeira bancada web implementados. Detalhes ainda não fechados aparecem nas consequências e no [registro de pendências](../pending-decisions.md). Propostas não devem ser promovidas a decisões apenas porque um exemplo as utiliza.

| ADR | Decisão | Status |
| --- | --- | --- |
| [0001](0001-local-first.md) | Local-first com Composition Core compartilhado e servidor opcional | Aceito |
| [0002](0002-git-source-of-truth.md) | Git remoto como autoridade de definições e revisões compartilhadas | Aceito; detalhado no ADR-0007 |
| [0003](0003-publication-and-coordination.md) | Revisões preservadas, promoção separada e publicação otimista em branch gerenciada | Aceito; protocolo no ADR-0007 |
| [0004](0004-snapshot-and-ordered-merges.md) | Snapshot de SHAs, base explícita e reconstrução por merges ordenados | Aceito |
| [0005](0005-polling-and-provider-adapters.md) | Reconciliação por polling com provedores e webhooks opcionais | Aceito |
| [0006](0006-local-cli-contract.md) | Versões, CLI local, schema v1, relatórios e retenção de workspaces | Aceito e implementado no escopo local |
| [0007](0007-shared-revisions-and-atomic-promotion.md) | Controle canônico, revisões duráveis e promoção manual atômica com CAS | Aceito e implementado; contrato do provedor a validar |
| [0008](0008-checkpoint-resolution.md) | Resolução local de dois pais ligada ao checkpoint preservado | Aceito e implementado |
| [0009](0009-finite-reconciliation.md) | Reconciliação finita, deduplicação e bloqueio conservador de fontes ausentes | Aceito e implementado no primeiro incremento da etapa 3 |
| [0010](0010-local-continuous-reconciliation.md) | Acompanhamento local sequencial, backoff/jitter e interrupção para inspeção | Aceito e implementado no segundo incremento da etapa 3 |
| [0011](0011-automatic-publication.md) | Promoção automática opt-in, histórico ancorado na publicação e CAS | Aceito e implementado no terceiro incremento da etapa 3 |
| [0012](0012-merge-request-evidence.md) | Diagnóstico MR opcional, correlação de snapshot e fonte ausente preservada | Aceito e implementado no quarto incremento da etapa 3 |
| [0013](0013-integrated-source-removal.md) | Remoção opt-in com prova dos snapshots vigentes e CAS de definição/candidata; composição só da base | Aceito e implementado no quinto incremento da etapa 3 |
| [0014](0014-optional-server.md) | API autenticada, fila PostgreSQL, worker, recuperação conservadora e Docker Compose | Aceito e implementado no primeiro incremento da etapa 4 |
| [0015](0015-central-polling.md) | Polling central opt-in, fila compartilhada e reconhecimento durável de inspeção | Aceito e implementado no segundo incremento da etapa 4 |
| [0016](0016-gitlab-webhooks.md) | Webhooks GitLab autenticados, deduplicados e limitados a avisos pela fila existente | Aceito e implementado no terceiro incremento da etapa 4 |
| [0017](0017-operational-retention.md) | Retenção opt-in de resultados/workspaces prontos, idempotência permanente e limites operacionais | Aceito e implementado no quarto incremento da etapa 4 |
| [0018](0018-operational-backup-restore.md) | Backup offline, bundles verificáveis e restauração com bloqueio durável até inspeção do Git atual | Aceito e implementado no quinto incremento da etapa 4 |
| [0019](0019-operator-web-interface.md) | Bancada React, sessão de operador, origem/CSRF e inspeção/promoção pela mesma fila | Aceito e implementado no primeiro incremento da etapa 5 |

Data de registro: 2026-11-04. Para uma nova decisão, documentar contexto, alternativas relevantes, decisão, consequências e critérios que permitam revisá-la. Se uma decisão for substituída, manter o ADR anterior e apontar seu sucessor.

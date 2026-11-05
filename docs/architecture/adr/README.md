# Decisões arquiteturais

Um ADR **aceito** registra uma direção estabelecida, não comprova por si só uma funcionalidade pronta. O ADR-0006 registra o escopo local já implementado. Detalhes ainda não fechados aparecem nas consequências e no [registro de pendências](../pending-decisions.md). Propostas não devem ser promovidas a decisões apenas porque um exemplo as utiliza.

| ADR | Decisão | Status |
| --- | --- | --- |
| [0001](0001-local-first.md) | Local-first com Composition Core compartilhado e servidor opcional | Aceito |
| [0002](0002-git-source-of-truth.md) | Git remoto como autoridade de definições e revisões compartilhadas | Aceito; layout/protocolo pendentes |
| [0003](0003-publication-and-coordination.md) | Revisões preservadas, promoção separada e publicação otimista em branch gerenciada | Aceito; atomicidade pendente |
| [0004](0004-snapshot-and-ordered-merges.md) | Snapshot de SHAs, base explícita e reconstrução por merges ordenados | Aceito |
| [0005](0005-polling-and-provider-adapters.md) | Reconciliação por polling com provedores e webhooks opcionais | Aceito |
| [0006](0006-local-cli-contract.md) | Versões, CLI local, schema v1, relatórios e retenção de workspaces | Aceito e implementado no escopo local |

Data de registro: 2026-11-04. Para uma nova decisão, documentar contexto, alternativas relevantes, decisão, consequências e critérios que permitam revisá-la. Se uma decisão for substituída, manter o ADR anterior e apontar seu sucessor.

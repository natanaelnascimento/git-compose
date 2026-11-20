# Roadmap incremental

As etapas indicam dependências, não datas ou compromisso de entrega. Os critérios detalhados estão nos [requisitos](requirements.md).

| Etapa | Entrega | Critério de saída |
| --- | --- | --- |
| 0 — Fundação, concluída | Documentação, ADRs, exemplos conceituais, critérios de aceite e skills próprias | Decisões aceitas e pendências explícitas |
| 1 — Primeira composição local, implementada | CLI em Go resolve SHAs, compõe em workspace isolado e relata sucesso/conflito | Sem PostgreSQL, servidor ou escrita remota; testes Git reais cobrem os casos de [first-increment.md](../development/first-increment.md) |
| 2 — Revisões e colaboração, implementada | Definições/revisões no mesmo remoto, tags duráveis, retomada local e promoção manual atômica com CAS | D-02, D-03, D-04 e D-06 resolvidas nos ADRs 0007/0008; testes bare de concorrência e falhas; ver [escopo e limites](../deployment/collaboration.md) |
| 3 — Reconciliação local e runner, implementada no escopo conservador | `reconcile` finito e `watch` local com intervalo/backoff/jitter, deduplicação, diagnóstico de histórico/exclusão, preservação, promoção e remoção de fontes integradas opt-in com CAS | [Contratos finito e contínuo](../deployment/reconciliation.md) entregues; [promoção automática](../architecture/adr/0011-automatic-publication.md) e [evidência MR opcional](../architecture/adr/0012-merge-request-evidence.md) entregues; [remoção opt-in](../architecture/adr/0013-integrated-source-removal.md) entregue; ausência ambígua bloqueia; contratos de provedores reais ainda precisam de validação |
| 4 — Servidor opcional, parcial | [API autenticada, fila PostgreSQL, worker, Docker Compose, polling central opt-in e webhooks GitLab](../deployment/server.md) implementados; expansão operacional e contrato do provedor pendentes | [ADRs 0014–0016](../architecture/adr/0016-gitlab-webhooks.md): instância única, idempotência, recuperação sem replay e bloqueio automático até reconhecimento de inspeção; CLI independente; Git continua autoridade. Evoluções de retenção, startup e acesso permanecem em D-05/D-08/D-09 |
| 5 — Interface web | React + TypeScript/Vite com identidade própria e fluxos de inspeção e promoção | Estados reais, acessibilidade e testes web; frontend servido pelo app; considerar modo web local pelo executável Go |
| Depois do MVP | Bundles/releases multi-repositório, possível `git rerere` e otimizações demonstradas | Novos requisitos e ADRs; sem alterar implicitamente a semântica das revisões existentes |

A operação manual vem antes da automática para validar o motor e, na etapa 2, o contrato de promoção. A fase de servidor não é pré-requisito para adoção local nem para o runner. CLI usa flags padrão e arquivos; Cobra, Chi e SQLite só serão reavaliados diante de necessidade concreta.

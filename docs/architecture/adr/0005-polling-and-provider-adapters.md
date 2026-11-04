# ADR-0005 — Polling e integrações opcionais

- Status: aceito
- Data: 2026-11-04

## Contexto

Localhost normalmente não recebe callbacks do provedor. Exigir túnel ou endpoint público bloquearia a instalação individual. Webhooks também podem atrasar, duplicar ou faltar; o estado real continua no remoto Git.

## Decisão

Reconciliar periodicamente refs exatas de base e fontes usando `git ls-remote`, com intervalo configurável, jitter/backoff e fetch sob demanda dos objetos necessários. Considerar alterações na definição e políticas, não apenas nos SHAs. Agrupar consultas de composições do mesmo remoto quando houver benefício real.

No servidor, webhooks são opcionais e antecipam a reconciliação; não substituem a consulta ao remoto nem o controle de concorrência. Localhost funciona sem webhook e sem túnel obrigatório. No runner, reconciliar uma vez e terminar, com agendamento sob responsabilidade do CI.

Operações Git usam Git CLI. GitLab Self-Managed será o primeiro adaptador opcional de metadados de MR e eventos. Nenhuma regra de composição depende diretamente da API de um provedor.

## Exclusão e histórico

SHA alterado sempre indica uma nova entrada. Ancestralidade entre antigo e novo pode mostrar avanço ou divergência; não diagnostica a causa exata. Branch ausente após consulta bem-sucedida é diferente de erro de acesso ou rede.

Verificar integração pela ancestralidade do último SHA conhecido contra a base e por evidência correlacionada de MR quando disponível para squash/rebase. Não remover fonte silenciosamente. Preservar a revisão atual, alertar e aplicar uma política explícita que, se alterar as fontes, gere nova versão da definição.

## Alternativas e consequências

Somente webhooks reduz consultas, mas exige infraestrutura pública e não atende o modo local. Polling é portátil e recupera eventos perdidos, com latência e custo de rede. Intervalos e backoff serão escolhidos com testes; não prometer sincronização instantânea. Deduplicação por snapshot/definição deve impedir geração repetida de candidatas.

Referência técnica: [Git ls-remote](https://git-scm.com/docs/git-ls-remote).

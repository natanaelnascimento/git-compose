# Arquitetura

## Direção aceita

Implementado hoje: CLI local, validação YAML v1, captura verificada de snapshot, merges isolados, relatórios, coordenação/revisões compartilhadas, resolução local, promoção manual, reconciliação finita e acompanhamento contínuo local. Promoção automática opt-in está implementada no [ADR-0011](adr/0011-automatic-publication.md); diagnóstico opcional de integração MR está implementado no [ADR-0012](adr/0012-merge-request-evidence.md). Remoção opt-in de fontes integradas está implementada no [ADR-0013](adr/0013-integrated-source-removal.md); o primeiro incremento de servidor está implementado no [ADR-0014](adr/0014-optional-server.md), com polling central opt-in no [ADR-0015](adr/0015-central-polling.md) e webhooks GitLab opcionais no [ADR-0016](adr/0016-gitlab-webhooks.md). O [ADR-0017](adr/0017-operational-retention.md) implementa retenção operacional opt-in e limites de capacidade sem coletar revisões Git nem apagar chaves de idempotência. Veja os [ADRs](adr/README.md) para os contratos de cada incremento.

Monólito modular em Go, local-first e com servidor opcional. Composition Core concentra domínio e casos de uso; adaptadores lidam com Git CLI, configuração, armazenamento, HTTP e provedores. CLI, servidor e runner compartilham a mesma semântica.

```mermaid
flowchart TB
  CLI[CLI local] --> CORE[Composition Core em Go]
  RUNNER[Execução finita em CI/CD] --> CORE
  WEB[React + TypeScript / Vite] --> HTTP[API Go opcional]
  HTTP --> CORE
  WORKER[Reconciliador / workers opcionais] --> CORE
  CORE --> GIT[Adaptador Git CLI]
  CORE --> STORE[Portas de estado e configuração]
  CORE --> PROVIDER[Porta opcional de metadados]
  GIT --> REMOTE[Git remoto: definições, revisões e publicação]
  STORE --> LOCAL[YAML + estado/cache local]
  STORE --> PG[PostgreSQL no servidor]
  PROVIDER --> GL[GitLab Self-Managed opcional]
```

O diagrama representa dependências lógicas. O Core define as necessidades; não importa bibliotecas de HTTP, SQL ou clientes de GitLab. O adaptador Git executa o processo externo com argumentos separados e interpreta seus resultados. CLI usa flags padrão; O servidor usa net/http padrão, sem Chi, e pgx apenas no adaptador PostgreSQL.

## Limites dos módulos propostos

| Responsabilidade | Conteúdo | Não deve conhecer |
| --- | --- | --- |
| Composition Core | Definição, snapshot, etapas, conflitos, elegibilidade, revisão e promoção | HTTP, GitLab, PostgreSQL, React, flags de framework |
| Casos de uso | Resolver entradas, compor, reconciliar, preservar, validar resolução e promover | Detalhes de transporte e schema de banco |
| Adaptador Git | Refs exatas, objetos, merges, ancestralidade, workspaces, fetch e pushes com CAS | Regras de UI ou pipeline de deploy |
| Estado local | Configuração de instalação, cache e execuções locais | Autoridade sobre definições compartilhadas |
| Servidor | API, agendamento, controle de acesso, workers e projeções SQL | Uma semântica de composição própria |
| Adaptador GitLab | Metadados MR, webhooks e capacidades do provedor | Alteração da verdade Git com base apenas em evento |
| Frontend | Inspeção, edição, conflitos e promoção | Execução direta de comandos Git ou inferência de publicação por cache |

Começar com pacotes pequenos guiados pelo primeiro caso de uso. Não criar uma interface para cada função ou transportar padrões de aplicações Java para Go. A [estrutura planejada](../development/repository-structure.md) é uma direção, não um gerador de scaffolding.

## Fonte da verdade e persistência

O remoto de coordenação é a autoridade compartilhada das definições e revisões; a branch de destino é a evidência do resultado efetivamente publicado. Na etapa 2, controle em `refs/heads/git-compose/control` e tags `refs/tags/git-compose/revisions/<id>` ficam no mesmo remoto, conforme o [ADR-0007](adr/0007-shared-revisions-and-atomic-promotion.md). O PostgreSQL do primeiro incremento guarda pedidos e resultados operacionais, não uma definição editável independente; inspeção lê o Git diretamente. Projeções adicionais continuam futuras. Cache offline é explicitamente antigo; publicar exige reconciliação online.

Na máquina local, YAML pode registrar catálogo de remotos, caminhos, políticas de instalação e referência à coordenação. Estado mínimo em arquivos vem antes de adotar SQLite. Segredos são referências a mecanismos de credenciais, nunca conteúdo compartilhado. No servidor, PostgreSQL não substitui a necessidade de preservar objetos e refs Git.

Uma execução fixa a versão da definição e um vetor de SHAs observados. `git ls-remote` informa pontas; fetch fornece objetos. Uma corrida entre observar e buscar exige verificar os objetos obtidos e repetir a captura de forma limitada, ou relatar erro de snapshot. Git não oferece uma transação de leitura entre branches independentes: não prometer um instante global único.

## Reconciliação e concorrência

Reconciliar é comparar a definição e seus SHAs com revisões preservadas. A rodada finita do [ADR-0009](adr/0009-finite-reconciliation.md) reutiliza snapshots, prepara novas candidatas com CAS e bloqueia fontes ausentes. No modo manual, não promove; no modo automático explícito, valida elegibilidade e usa o mesmo caso de uso de promoção. `watch` agenda rodadas sequenciais com intervalo/backoff/jitter e timeout por rodada, conforme o [ADR-0010](adr/0010-local-continuous-reconciliation.md). Cada rodada relê o controle e usa workspace próprio; concorrência de escrita ou resultado desconhecido encerram o acompanhamento para inspeção. O [ADR-0015](adr/0015-central-polling.md) agenda rodadas no servidor pela mesma fila, com backoff apenas para falhas seguras da leitura inicial e bloqueio durável até reconhecimento explícito das operações incertas. Agrupamento de consultas permanece futuro. Uma falha de rede não prova exclusão de branch. Webhooks GitLab são sinais autenticados para antecipar essa mesma reconciliação pela fila, conforme o [ADR-0016](adr/0016-gitlab-webhooks.md); não fornecem SHAs de execução e respeitam os bloqueios de inspeção.

Execuções paralelas usam workspaces próprios. Um cache de objetos compartilhado precisa serializar mutações locais ou ser adiado em favor de clones isolados. Locks locais ou de PostgreSQL reduzem colisões em uma instalação, mas não coordenam outras máquinas. A proteção final de escrita está no remoto via CAS; geração/ID de execução impede um worker atrasado de promover trabalho obsoleto.

A promoção manual valida a versão da definição e atualiza controle/destino com push atômico e leases de SHAs explícitos. Preservação cria tag e atualiza controle em outra operação atômica anterior. Remoto sem atomicidade é recusado; resposta perdida exige consulta, sem repetição cega. A releitura é diagnóstica, enquanto o CAS multi-ref protege a escrita. Resolução local segue o [ADR-0008](adr/0008-checkpoint-resolution.md).

## Modos de operação

- **Local:** CLI + Git + configuração/cache local; sem PostgreSQL. Modo web local, depois, pode servir o mesmo frontend pelo executável Go, com acesso por loopback e proteção de sessão/origem a definir.
- **Runner:** execução finita, com credenciais fornecidas pelo CI e o mesmo protocolo de coordenação. Não depende de servidor próprio.
- **Central:** API e worker no mesmo app Go e PostgreSQL em segundo container já disponíveis no [primeiro incremento](../deployment/server.md). A [bancada web opt-in](../deployment/web.md) já é servida pelo app, com sessão de operador e as mesmas operações API/Core (ADR-0019). Sem Redis, broker ou worker separado no MVP.

O [ADR-0001](adr/0001-local-first.md) explica os trade-offs. Startup e operação de cada modo estão em [deployment](../deployment/local.md).

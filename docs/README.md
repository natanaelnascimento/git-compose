# Documentação do Git Compose

Documentação do produto e de sua evolução incremental. CLI local, compartilhamento, revisões, retomada, promoção manual e reconciliação finita/contínua local estão implementados. Promoção automática, remoção de fontes integradas opt-in e diagnóstico MR opcional de GitLab estão disponíveis na reconciliação. API autenticada, fila PostgreSQL e worker estão disponíveis no primeiro incremento de servidor. Polling central opt-in usa a mesma fila e exige reconhecimento de operações incertas. Webhooks GitLab opcionais antecipam reconciliação com autenticação e deduplicação. Retenção operacional opt-in compacta resultados e execuções prontas sem apagar identidades de pedidos ou revisões Git; limites de capacidade pausam trabalho novo. [Backup/restauração offline](deployment/server.md#backup-e-restauração-offline) preserva dados operacionais, estado e bundles Git, com bloqueio durável até inspeção após restore. A [bancada web opt-in](deployment/web.md) oferece inspeção e promoção com sessão de operador. Comece pelo [README](../README.md), pelo [contrato local](deployment/local.md) e pelo [guia de colaboração](deployment/collaboration.md).

## Produto

- [Visão, público e limites](product/vision.md)
- [Requisitos e critérios de aceite](product/requirements.md)
- [Roadmap incremental](product/roadmap.md)

## Arquitetura

- [Visão geral](architecture/overview.md)
- [Domínio, estados e resolução de conflitos](architecture/domain-model.md)
- [Registro de decisões arquiteturais](architecture/adr/README.md)
- [Decisões pendentes, alternativas e trade-offs](architecture/pending-decisions.md)

## Desenvolvimento e experiência

- [Estrutura atual e estrutura futura do código](development/repository-structure.md)
- [Primeiro incremento técnico](development/first-increment.md)
- [Estratégia e matriz de testes](development/testing.md)
- [Plano de skills do Codex](development/codex-skills.md)
- [Princípios do design system](design/design-system.md)
- [Contribuição](../CONTRIBUTING.md) e [orientações para agentes](../AGENTS.md)

## Operação local e modos futuros

- [Uso local e startup](deployment/local.md)
- [Revisões, conflitos e promoção manual](deployment/collaboration.md)
- [Reconciliação local, acompanhamento contínuo e runner](deployment/reconciliation.md)
- [Servidor opcional, API e recuperação](deployment/server.md)
- [Bancada web e sessão de operador](deployment/web.md)
- [Validação contratual de GitLab real (pendente)](deployment/provider-validation.md)
- [Instalação por Docker Compose](deployment/docker.md)
- [Execução em CI/CD e integração com pipelines existentes](deployment/ci.md)
- [Exemplos de definições](../examples/README.md)

Os documentos de requisitos concentram os critérios verificáveis. ADRs explicam decisões e consequências; o registro de pendências impede que exemplos sejam confundidos com contratos definitivos.

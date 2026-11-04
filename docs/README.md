# Documentação do Git Compose

Documentação inicial de 4 de novembro de 2026. Descreve o produto acordado e a sequência de implementação; não representa uma versão executável.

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

## Operação planejada

- [Uso local e startup](deployment/local.md)
- [Servidor opcional e Docker Compose](deployment/docker.md)
- [Execução em CI/CD e integração com pipelines existentes](deployment/ci.md)
- [Exemplos de definições](../examples/README.md)

Os documentos de requisitos concentram os critérios verificáveis. ADRs explicam decisões e consequências; o registro de pendências impede que exemplos sejam confundidos com contratos definitivos.

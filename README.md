# Git Compose

**Git Branch Composition Manager**

Componha branches de várias squads para homologar um conjunto de mudanças sem alterar as branches de origem. Cada composição parte de uma branch-base explícita, aplica fontes em ordem e preserva revisões rastreáveis. A publicação em uma branch estável permite aproveitar o CI/CD que a equipe já utiliza.

**Estado atual:** fundação documental e estrutura inicial. Ainda não há executável, API, interface web ou imagem de aplicação. Os exemplos representam contratos propostos, não comandos ou configurações de uma versão disponível.

## O problema

Uma homologação pode depender de mudanças de financeiro, cadastro e pagamentos antes que todas estejam integradas à branch principal. Manter manualmente uma branch compartilhada dificulta saber o que foi testado, repetir a composição e incorporar atualizações sem perder a versão em validação.

O Git Compose separa a composição candidata da revisão publicada: novas mudanças podem ser preparadas enquanto a homologação continua na revisão anterior.

## Decisões de produto

- Uma instalação atende vários repositórios; cada composição do MVP utiliza **um único repositório**. Bundles e releases entre repositórios ficam para depois.
- Arquitetura **local-first**, com CLI em Go sem PostgreSQL obrigatório e servidor opcional. Git CLI executa as operações; integrações com provedores são adaptadores opcionais, começando por GitLab Self-Managed.
- Base separada das fontes, que são nomes de branches em uma lista ordenada. A ferramenta captura seus SHAs e reconstrói cada candidata desde a base com merges convencionais `--no-ff`.
- Definições e revisões compartilhadas vivem no Git remoto. O banco do servidor mantém estado operacional e projeções; não estabelece uma segunda versão da verdade.
- Polling configurável reconcilia SHAs remotos. Webhooks podem acelerar o servidor; localhost não exige webhook nem túnel.
- Publicação manual ou automática em branch configurável, como `compose/hml-01/financeiro`, com preservação de revisões e controle otimista de concorrência.
- O produto termina na composição e publicação Git. Builds, deploys e ambientes de homologação continuam sob responsabilidade dos sistemas existentes.

## Um exemplo

```text
Repositório financeiro
  base: main
  fontes, nesta ordem:
    1. feature/cadastro
    2. feature/pagamentos
  publicação: compose/hml-01/financeiro

snapshot de SHAs → merges em workspace isolado → candidata
                                             ↓ promoção
                           revisão preservada + branch estável
                                             ↓
                                  CI/CD existente da equipe
```

Veja a [definição ilustrativa](examples/composition.example.yaml) e o [modelo de domínio](docs/architecture/domain-model.md). Um conflito interrompe a candidata e abre um fluxo explícito de resolução; não muda as fontes nem a publicação atual.

## Por onde começar

| Necessidade | Documento |
| --- | --- |
| Entender o produto e seus limites | [Visão](docs/product/vision.md) |
| Consultar requisitos verificáveis | [Requisitos](docs/product/requirements.md) |
| Entender a arquitetura e as decisões | [Arquitetura](docs/architecture/overview.md) e [ADRs](docs/architecture/adr/README.md) |
| Ver opções ainda em aberto | [Decisões pendentes](docs/architecture/pending-decisions.md) |
| Preparar o primeiro incremento | [Plano da CLI](docs/development/first-increment.md) e [testes](docs/development/testing.md) |
| Trabalhar com Codex | [AGENTS.md](AGENTS.md) e [plano de skills](docs/development/codex-skills.md) |
| Preparar a futura interface | [Princípios de design](docs/design/design-system.md) |
| Entender os modos de instalação | [Local](docs/deployment/local.md), [Docker](docs/deployment/docker.md) e [CI](docs/deployment/ci.md) |

O [índice completo](docs/README.md) inclui o roadmap e a estrutura planejada do código. Não há instrução de instalação do produto nesta etapa porque ainda não existe uma implementação para instalar.

## Contribuição e licença

Leia [CONTRIBUTING.md](CONTRIBUTING.md). O repositório está sob [Apache License 2.0](LICENSE), preservada do repositório existente. O código-fonte deste projeto está no [GitHub](https://github.com/natanaelnascimento/git-compose); a hospedagem do projeto não restringe os provedores Git dos usuários.

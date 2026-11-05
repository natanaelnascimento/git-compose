# Git Compose

**Git Branch Composition Manager**

Componha branches de várias squads para homologar um conjunto de mudanças sem alterar as branches de origem. Cada composição parte de uma branch-base explícita, aplica fontes em ordem e preserva revisões rastreáveis. A publicação em uma branch estável permite aproveitar o CI/CD que a equipe já utiliza.

**Estado atual:** primeira CLI local implementada. Lê configuração YAML, captura SHAs, compõe em um repositório isolado e entrega relatório de sucesso, conflito ou falha. Publicação remota, retomada de conflitos, polling, runner de reconciliação, API, frontend e imagem de aplicação continuam planejados.

## Executar a CLI

Requisitos: **Go 1.26+** para compilar e **Git 2.39+** para executar. Linux e macOS são os alvos iniciais; a suíte foi validada em Linux. Um binário compilado não exige Go, PostgreSQL ou Docker na máquina de uso.

```sh
mkdir -p bin
go build -o bin/git-compose ./cmd/git-compose
cp examples/installation.local.example.yaml installation.local.yaml
cp examples/composition.example.yaml composition.local.yaml
# Ajuste os remotos e as branches nos dois arquivos antes de executar.
./bin/git-compose compose --config installation.local.yaml --definition composition.local.yaml
```

A execução não escreve refs remotas. Por padrão, preserva o repositório e `report.json` em `.git-compose/runs/<id>/`, relativo à configuração. Use `--format json` para saída estruturada; `--keep-workspace on-failure` remove o repositório após sucesso, conservando o relatório. Veja o [contrato completo da CLI](docs/deployment/local.md), inclusive códigos de saída, autenticação e inspeção.

```sh
go test ./...
go test -race ./...
go vet ./...
```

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

O [índice completo](docs/README.md) inclui o roadmap e a estrutura do código. As decisões do primeiro comando estão no [ADR-0006](docs/architecture/adr/0006-local-cli-contract.md). As demais capacidades listadas como decisões de produto descrevem a evolução planejada, não recursos já disponíveis.

## Contribuição e licença

Leia [CONTRIBUTING.md](CONTRIBUTING.md). O repositório está sob [Apache License 2.0](LICENSE), preservada do repositório existente. O código-fonte deste projeto está no [GitHub](https://github.com/natanaelnascimento/git-compose); a hospedagem do projeto não restringe os provedores Git dos usuários.

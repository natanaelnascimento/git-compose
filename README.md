# Git Compose

**Git Branch Composition Manager**

Componha branches de várias squads para homologar um conjunto de mudanças sem alterar as branches de origem. Cada composição parte de uma branch-base explícita, aplica fontes em ordem e preserva revisões rastreáveis. A publicação em uma branch estável permite aproveitar o CI/CD que a equipe já utiliza.

**Estado atual:** CLI local com revisões, colaboração, reconciliação finita e acompanhamento contínuo. Além da composição isolada, compartilha definições, preserva revisões/checkpoints no mesmo remoto, retoma resolução local e promove manualmente com push atômico e CAS. `reconcile` executa uma rodada; `watch` acompanha uma composição com intervalo, backoff e jitter. Ambos reutilizam snapshots existentes ou preparam uma nova candidata; composições registradas com `share --mode automatic` podem promover revisões elegíveis com CAS. O padrão continua manual. A integração opcional GitLab enriquece o diagnóstico de fontes ausentes com evidências de MR, inclusive squash/rebase, e pode fundamentar a [remoção opt-in de fontes integradas](docs/deployment/reconciliation.md#remoção-de-fontes-integradas-opt-in), com nova definição e candidata atômicas. O primeiro incremento do [servidor opcional](docs/deployment/server.md) oferece API autenticada, fila PostgreSQL e worker, com Docker Compose executável. O [polling central opt-in](docs/deployment/server.md#polling-central-opt-in) acompanha os escopos pela mesma fila, com bloqueio durável para inspeção. Os [webhooks GitLab opcionais](docs/deployment/server.md#webhooks-gitlab-opt-in) antecipam rodadas pela mesma fila, com autenticação própria e deduplicação. A [retenção operacional opt-in](docs/deployment/server.md#retenção-e-capacidade-opt-in) compacta resultados e limpa execuções prontas do servidor, mantendo chaves de idempotência e revisões Git. Limites configuráveis de capacidade pausam novas operações. [Backup e restauração offline](docs/deployment/server.md#backup-e-restauração-offline) preservam pedidos, estado local e bundles Git; escritas após restore exigem inspeção explícita. A [bancada web opt-in](docs/deployment/web.md) oferece sessão de operador, inspeção de fontes/revisões e promoção pela mesma fila; edição e resolução continuam na CLI.

## Executar a CLI

Requisitos: **Go 1.26+** para compilar e **Git 2.39+** para executar. Linux e macOS são os alvos iniciais; a etapa 1 foi validada em Linux e a etapa 2 em macOS arm64. Um binário compilado não exige Go, PostgreSQL ou Docker na máquina de uso. Operações compartilhadas exigem remoto com push atômico.

```sh
mkdir -p bin
go build -o bin/git-compose ./cmd/git-compose
cp examples/installation.local.example.yaml installation.local.yaml
cp examples/composition.example.yaml composition.local.yaml
# Ajuste os remotos e as branches nos dois arquivos antes de executar.
./bin/git-compose compose --config installation.local.yaml --definition composition.local.yaml
```

`compose` não escreve refs remotas. Por padrão, preserva o repositório e `report.json` em `.git-compose/runs/<id>/`, relativo à configuração. Use `--format json` para saída estruturada; `--keep-workspace on-failure` remove o repositório após sucesso, conservando o relatório. Veja o [contrato local](docs/deployment/local.md), inclusive códigos de saída, autenticação e inspeção.

Para colaborar, `share` registra a definição e o destino; `prepare` preserva a candidata ou checkpoint; `resume` valida um merge de resolução e continua; `promote` publica uma revisão pronta. `inspect` mostra a versão canônica e as revisões. O [guia de colaboração](docs/deployment/collaboration.md) descreve o fluxo, permissões remotas e recuperação. Promoção é manual por padrão e recusa destinos preexistentes sem prova de gestão. A [política automática opt-in](docs/deployment/reconciliation.md#promoção-automática-opt-in) também verifica o histórico contra a publicação e reconsulta os SHAs antes de promover.

Para reconciliar uma composição compartilhada em uma execução local ou num job agendado:

```sh
./bin/git-compose reconcile --config installation.local.yaml --repository financeiro \
  --composition hml-01-financeiro --format json
```

O comando termina após uma rodada. Sem mudanças, reutiliza uma revisão e mantém as refs remotas. Mudanças geram uma candidata preservada com CAS; ausência de base/fonte bloqueia a rodada por padrão; remoção exige política explícita e prova de integração. Veja [reconciliação e runner](docs/deployment/reconciliation.md) para estados, evidências e códigos de saída.

Para acompanhar a mesma composição em primeiro plano:

```sh
./bin/git-compose watch --config installation.local.yaml --repository financeiro \
  --composition hml-01-financeiro --interval 30s --max-backoff 5m --jitter 0.2
```

Cada rodada relê a definição remota e usa um workspace próprio. `--timeout` limita cada rodada; Ctrl+C encerra o acompanhamento. `--format json` emite um objeto por linha. Perda de CAS ou resultado de push desconhecido exigem inspeção e encerram o processo. Workspaces e relatórios são conservados a cada rodada; monitore o uso de disco. Consulte o [contrato contínuo](docs/deployment/reconciliation.md#acompanhamento-contínuo-local).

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
| Usar a interface de operador | [Bancada web](docs/deployment/web.md) e [design](docs/design/design-system.md) |
| Entender os modos de instalação | [Local](docs/deployment/local.md), [servidor](docs/deployment/server.md), [Docker](docs/deployment/docker.md) e [CI](docs/deployment/ci.md) |

O [índice completo](docs/README.md) inclui o roadmap e a estrutura do código. Contrato local, protocolo compartilhado e resolução estão nos [ADRs](docs/architecture/adr/README.md). O [diagnóstico MR opcional](docs/deployment/reconciliation.md#evidência-opcional-de-merge-requests-gitlab) já está disponível. A política de remoção está no [ADR-0013](docs/architecture/adr/0013-integrated-source-removal.md); o servidor inicial está no [ADR-0014](docs/architecture/adr/0014-optional-server.md) o polling central no [ADR-0015](docs/architecture/adr/0015-central-polling.md) e os webhooks no [ADR-0016](docs/architecture/adr/0016-gitlab-webhooks.md).

## Contribuição e licença

Cada nova tarefa ou alteração independente deve usar uma nova branch e ser entregue por pull request para a `main`. Não faça commits nem push diretamente na branch principal. Leia o [fluxo de contribuição](CONTRIBUTING.md#fluxo-de-branches-e-pull-requests); agentes devem seguir também o [AGENTS.md](AGENTS.md#branches-commits-e-pull-requests).

O repositório está sob [Apache License 2.0](LICENSE), preservada do repositório existente. O código-fonte deste projeto está no [GitHub](https://github.com/natanaelnascimento/git-compose); a hospedagem do projeto não restringe os provedores Git dos usuários.

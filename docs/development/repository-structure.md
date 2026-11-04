# Estrutura do repositório

## Estrutura atual

```text
.
├── .agents/skills/             Skills próprias e específicas do projeto
├── .editorconfig
├── .gitignore
├── AGENTS.md                   Invariantes e orientações para agentes
├── CONTRIBUTING.md
├── LICENSE                     Apache 2.0 do repositório existente
├── README.md
├── deploy/docker/              Modelo conceitual de dois containers
├── docs/
│   ├── product/                Visão, requisitos e roadmap
│   ├── architecture/           Domínio, pendências e ADRs
│   ├── development/            Primeiro incremento, testes e skills
│   └── design/ e deployment/   Experiência e operação planejadas
├── examples/                   Configuração/definição ilustrativas
└── tests/                      Entrada para a matriz de testes futura
```

Não há código de aplicação, módulos de dependências, banco/migrações, Dockerfile, pipelines ou testes executáveis. Os diretórios existentes têm arquivos úteis; não foram criados pacotes vazios para antecipar camadas.

## Estrutura candidata para o primeiro código

```text
cmd/git-compose/               Entrada e composição das dependências da CLI
internal/composition/          Domínio e casos de uso do Composition Core
internal/gitcli/               Adaptador de processos Git e workspaces
internal/config/               Leitura e validação da configuração local
internal/report/               Relatórios locais de execução
```

Criar apenas os pacotes necessários ao primeiro fluxo. O Core não importa `gitcli` ou bibliotecas de UI/banco; define interfaces pequenas no ponto em que as consome. O adaptador pode depender dos tipos do Core. Não criar bibliotecas públicas em `pkg/` até existir um consumidor real.

`go.mod` será criado com o caminho verificado `github.com/natanaelnascimento/git-compose` no primeiro incremento técnico, após escolher a versão mínima de Go. A escolha de Cobra deve ser justificada pelo comando implementado.

## Crescimento posterior

API, workers, persistência PostgreSQL, integração GitLab e frontend em `web/` surgem quando seus casos de uso entrarem no roadmap. Servidor e runner reutilizam o Core, sem copiar a lógica da CLI. Não decidir uma árvore completa de pacotes ou schemas de banco antes desses incrementos.

# Estrutura do repositório

## Código atual

```text
cmd/git-compose/               Entrada da CLI, flags e composição de dependências
cmd/git-compose-server/        Entrada do servidor opcional
internal/server/               API/webhooks net/http, adaptador SQL/pgx, fila, polling, worker e backup/restauração offline
internal/composition/          Domínio, snapshot, revisão, resolução e promoção manual/automática opt-in
internal/gitcli/               Processos Git, merges isolados, controle e push atômico/CAS
internal/gitlab/               Leitura opcional de metadados MR, sem escrita ou política de remoção
internal/config/               Leitura e validação do YAML v1 e dos remotos
internal/report/               Saída legível, JSON e gravação sem sobrescrita
internal/workspace/            Estado gerenciado, IDs e limpeza limitada por execução
internal/polling/              Agendamento sequencial, espera cancelável e backoff/jitter
web/                          React/TypeScript/Vite, testes Playwright e assets incorporados no Go
```

Testes ficam próximos aos pacotes. Integração em `internal/gitcli/client_test.go` cria remotos bare e clones temporários; a coordenação e recuperação são cobertas em `internal/gitcli/coordination_test.go`; a CLI tem testes de contrato em `cmd/git-compose/*_test.go`.

O Core não importa `gitcli`, YAML ou bibliotecas de UI/banco; define portas pequenas para composição, coordenação e importação de resolução no ponto de consumo. O fluxo exclusivamente local não ganha operações de push. Adaptadores dependem dos tipos do Core. Não há bibliotecas públicas em `pkg/`. API e PostgreSQL ficam no adaptador opcional `internal/server`, sem dependência da CLI. O módulo é `github.com/natanaelnascimento/git-compose`, com Go mínimo 1.26; YAML v3 e pgx v5 (apenas servidor) são as dependências diretas. CLI usa flags padrão, conforme o [ADR-0006](../architecture/adr/0006-local-cli-contract.md).

## Documentação e operação

- `.agents/skills/`: instruções próprias para testes Git, arquitetura e design.
- `docs/`: produto, arquitetura/ADRs, desenvolvimento, design e operação.
- `examples/`: YAML v1 consumido pela CLI, com domínios reservados.
- `deploy/docker/`: Docker Compose executável e configurações de servidor/instalação.
- `tests/README.md`: entrada para a estratégia de testes.

Estado em `.git-compose/`, binários em `bin/` e fixtures de runtime não são versionados. `go.mod`/`go.sum` registram as dependências reais; Dockerfile constrói os binários reais; `web/package.json` e o lockfile registram dependências reais do frontend; não há pipeline fictício.

## Crescimento posterior

API, worker, persistência PostgreSQL, polling central e webhooks GitLab opt-in estão implementados no servidor. A bancada em `web/` implementa inspeção/promoção conforme ADR-0019; edição, resolução e modo web local seguem futuros. Servidor e runner reutilizam o Core, sem copiar a lógica da CLI. Não decidir uma árvore completa de pacotes ou schemas de banco antes desses incrementos.

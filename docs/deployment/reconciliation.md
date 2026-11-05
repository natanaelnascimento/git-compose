# Reconciliação finita e runner

Disponível no primeiro incremento da etapa 3. O comando `reconcile` lê uma definição já compartilhada, compara entradas remotas com revisões preservadas e termina após uma rodada. Usa o mesmo Core, workspaces exclusivos e preservação atômica com CAS da [colaboração](collaboration.md). Não promove revisões.

```sh
./bin/git-compose reconcile --config installation.local.yaml --repository financeiro \
  --composition hml-01-financeiro --format json --timeout 5m
```

`--repository` seleciona um alias local; `--composition` identifica a definição canônica no remoto. Use `share` antes da primeira rodada. Configuração, autenticação e dependências são as do [modo local](local.md): Git 2.39+, Linux/macOS e acesso Git ao remoto. O binário não exige Go, Docker, PostgreSQL ou API de provedor.

## Resultado de uma rodada

| Situação | Comportamento | Saída |
| --- | --- | --- |
| Snapshot novo, sem conflito | Reconstrói da base e preserva revisão pronta; publicação permanece | 0 |
| Snapshot já preservado e pronto | Recupera e valida revisão; não cria outra nem altera refs | 0 |
| Primeiro conflito, novo ou já preservado | Preserva ou reutiliza checkpoint; fontes seguintes não são aplicadas | 1 |
| Argumentos/configuração inválidos | Diagnóstico sem executar a composição | 2 |
| Acesso, timeout, tag incompatível ou push inconclusivo | Falha operacional; consulte relatório e `inspect` | 3 |
| Base/fonte ausente, definição inexistente ou CAS perdido | Rodada bloqueada ou rejeitada; inspecione o remoto | 4 |
| Cancelamento antes de push | Interrompe os processos; durante push, resultado pode ser desconhecido e retornar 3 | 130 |

Sem mudança na versão/digest da definição e nos nomes/SHAs ordenados, uma revisão existente é reutilizada. Se houver resolução pronta desse snapshot, ela tem preferência sobre checkpoints, mesmo que uma preparação manual posterior tenha criado outro conflito. Uma alteração da versão da definição impede reutilização, inclusive quando seu conteúdo foi repetido.

Reutilização consulta o remoto e valida a tag/metadados da revisão. Não executa merges nem fetch de branches de entrada; ainda recupera os objetos preservados. Uma mudança entre a consulta inicial e o fetch passa pela captura verificada, e a deduplicação considera o snapshot efetivamente capturado.

Duas instalações podem iniciar com a mesma versão do controle. O CAS permite somente uma preservação; a perdedora conserva a candidata local, retorna 4 e não repete o push. Na próxima chamada, releia o remoto: a revisão vencedora poderá ser reutilizada. Falha de resposta pode acontecer após sucesso remoto; em resultado desconhecido, use `inspect` antes de decidir outra operação.

## Relatório e evidência

Cada rodada iniciada após a leitura do controle conserva `report.json` no diretório exclusivo da execução, indicado no terminal/JSON. Erros anteriores, como acesso ao controle, não produzem relatório de candidata. O relatório local v1 contém `reconciliation`:

- `reused`: se a revisão já existia. `runId` é a nova rodada; `revisionId` identifica a revisão original.
- `previousRevision`: revisão de referência usada para comparação, quando disponível.
- `observedAt` e `observedInputs`: instante e entradas consultadas, inclusive refs ausentes. Observação parcial não preenche `snapshot`.
- `changes`: entradas na ordem declarada, com nome, posição, SHA anterior/atual e estado `new`, `unchanged`, `advanced`, `diverged`, `unknown` ou `missing`.
- `integration`: para fonte ausente, `integrated`, `unproven` ou `unknown`.

A referência é escolhida por `finishedAt`, com desempate por ID, entre revisões da mesma composição. Relógios diferentes podem escolher uma referência mais antiga; seu ID e SHAs são a evidência explícita, sem afirmar ordem global de escritas. `diverged` significa que o SHA anterior não é ancestral do atual, sem concluir rebase ou force push. `unknown` indica evidência insuficiente.

`missing` só aparece após consulta remota bem-sucedida; o SHA atual fica vazio em `changes` e `observedInputs`. Base ausente bloqueia a candidata. Fonte ausente também bloqueia, mesmo com `integration: integrated`. `unproven` significa que não houve prova por ancestralidade, inclusive em possíveis squash/rebase; não prova que a fonte não foi integrada. Falha de acesso não é classificada como exclusão. Remover uma fonte exige editar a definição com `share`, gerando outra versão e candidata.

O snapshot anterior e a publicação continuam no remoto. O bloco `reconciliation` é diagnóstico local e não entra nos metadados canônicos; não reescreve revisões nem publica estados de bloqueio. Uma falha de tag/metadados interrompe a rodada, em vez de produzir evidência fictícia de integração.

O workspace de uma revisão reutilizada contém objetos para inspeção, sem checkout ou merge aberto. Para resolver um checkpoint reutilizado, siga a [restauração e retomada](collaboration.md#resolver-e-retomar); não suponha que basta editar os arquivos do novo diretório de transporte. Para promover uma revisão pronta, confira seu snapshot e use explicitamente `promote` com o SHA atual do controle. A promoção manual não é invalidada automaticamente por um diagnóstico local de reconciliação.

## Agendamento e limites

O mesmo comando pode ser executado manualmente ou por um job agendado. O CI fornece binário, Git, configuração e credenciais para ler controle/entradas e preservar revisões. Trate saídas 1 e 4 como necessidade de intervenção, e retenha o relatório como artefato conforme o ambiente. O Git Compose não cria o agendamento, não inicia daemon e não executa builds/deploys.

Não há promoção automática, remoção automática de fontes, coleta de revisões ou dependência de GitLab. Intervalo, backoff/jitter e políticas contínuas continuam em D-07. A captura tem limite de três tentativas; o timeout total padrão continua `5m`. O protocolo e os limites de 8 MiB seguem a colaboração. A [decisão](../architecture/adr/0009-finite-reconciliation.md) registra o escopo e os trade-offs.

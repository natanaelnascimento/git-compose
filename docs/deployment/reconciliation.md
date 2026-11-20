# Reconciliação local e runner

Disponível no primeiro incremento da etapa 3. O comando `reconcile` lê uma definição já compartilhada, compara entradas remotas com revisões preservadas e termina após uma rodada. Usa o mesmo Core, workspaces exclusivos e preservação atômica com CAS da [colaboração](collaboration.md). O padrão manual não promove revisões; o modo automático exige [adesão explícita](#promoção-automática-opt-in).

```sh
./bin/git-compose reconcile --config installation.local.yaml --repository financeiro \
  --composition hml-01-financeiro --format json --timeout 5m
```

`--repository` seleciona um alias local; `--composition` identifica a definição canônica no remoto. Use `share` antes da primeira rodada. Configuração, autenticação e dependências são as do [modo local](local.md): Git 2.39+, Linux/macOS e acesso Git ao remoto. O binário não exige Go, Docker, PostgreSQL ou API de provedor.

## Resultado de uma rodada

| Situação | Comportamento | Saída |
| --- | --- | --- |
| Snapshot novo, sem conflito | Reconstrói da base e preserva revisão pronta; promove somente sob a política automática elegível | 0 |
| Snapshot já preservado e pronto | Recupera e valida revisão; modo manual não altera refs; automático pode promover | 0 |
| Primeiro conflito, novo ou já preservado | Preserva ou reutiliza checkpoint; fontes seguintes não são aplicadas | 1 |
| Argumentos/configuração inválidos | Diagnóstico sem executar a composição | 2 |
| Acesso, timeout, tag incompatível ou push inconclusivo | Falha operacional; consulte relatório e `inspect` | 3 |
| Base/fonte ausente sem remoção elegível, definição inexistente ou CAS perdido | Rodada bloqueada ou rejeitada; inspecione o remoto | 4 |
| Histórico divergente/inconclusivo contra a publicação, no modo automático | Candidata preservada, publicação anterior mantida; exige decisão manual | 4 |
| Cancelamento antes de push | Interrompe os processos; durante push, resultado pode ser desconhecido e retornar 3 | 130 |

Sem mudança na versão/digest da definição e nos nomes/SHAs ordenados, uma revisão existente é reutilizada. Se houver resolução pronta desse snapshot, ela tem preferência sobre checkpoints, mesmo que uma preparação manual posterior tenha criado outro conflito. Uma alteração da versão da definição impede reutilização, inclusive quando seu conteúdo foi repetido.

Reutilização consulta o remoto e valida a tag/metadados da revisão. Não executa merges nem fetch de branches de entrada; ainda recupera os objetos preservados. No modo automático, também verifica elegibilidade e consulta novamente os SHAs antes de promover. Uma mudança entre a consulta inicial e o fetch passa pela captura verificada, e a deduplicação considera o snapshot efetivamente capturado.

Duas instalações podem iniciar com a mesma versão do controle. O CAS permite somente uma preservação; a perdedora conserva a candidata local, retorna 4 e não repete o push. Na próxima chamada, releia o remoto: a revisão vencedora poderá ser reutilizada. Falha de resposta pode acontecer após sucesso remoto; em resultado desconhecido, use `inspect` antes de decidir outra operação.

## Relatório e evidência

Cada rodada iniciada após a leitura do controle conserva `report.json` no diretório exclusivo da execução, indicado no terminal/JSON. Erros anteriores, como acesso ao controle, não produzem relatório de candidata. O relatório local v1 contém `reconciliation`:

- `reused`: se a revisão já existia. `runId` é a nova rodada; `revisionId` identifica a revisão original.
- `previousRevision`: revisão de referência usada para comparação, quando disponível.
- `observedAt` e `observedInputs`: instante e entradas consultadas, inclusive refs ausentes. Observação parcial não preenche `snapshot`; retirada elegível gera um novo snapshot completo das entradas restantes.
- `changes`: entradas na ordem declarada, com nome, posição, SHA anterior/atual e estado `new`, `unchanged`, `advanced`, `diverged`, `unknown` ou `missing`.
- `integration`: para fonte ausente, `integrated`, `unproven` ou `unknown`.

A referência é escolhida por `finishedAt`, com desempate por ID, entre revisões da mesma composição. Relógios diferentes podem escolher uma referência mais antiga; seu ID e SHAs são a evidência explícita, sem afirmar ordem global de escritas. `diverged` significa que o SHA anterior não é ancestral do atual, sem concluir rebase ou force push. `unknown` indica evidência insuficiente.

`missing` só aparece após consulta remota bem-sucedida; o SHA atual fica vazio em `changes` e `observedInputs`. Base ausente bloqueia a candidata. No padrão `block`, fonte ausente também bloqueia, mesmo com `integration: integrated`. `unproven` significa que não houve prova por ancestralidade, inclusive em possíveis squash/rebase; não prova que a fonte não foi integrada. Falha de acesso não é classificada como exclusão. Remover uma fonte exige edição por `share` ou a [política opt-in](#remoção-de-fontes-integradas-opt-in), gerando outra versão e candidata.

O snapshot anterior e a publicação continuam no remoto. O bloco `reconciliation` é diagnóstico local e não entra nos metadados canônicos; não reescreve revisões nem publica estados de bloqueio. Uma falha de tag/metadados interrompe a rodada, em vez de produzir evidência fictícia de integração.

O workspace de uma revisão reutilizada contém objetos para inspeção, sem checkout ou merge aberto. Para resolver um checkpoint reutilizado, siga a [restauração e retomada](collaboration.md#resolver-e-retomar); não suponha que basta editar os arquivos do novo diretório de transporte. Para promover uma revisão pronta, confira seu snapshot e use explicitamente `promote` com o SHA atual do controle. A promoção manual não é invalidada automaticamente por um diagnóstico local de reconciliação.

## Agendamento e limites

O mesmo comando pode ser executado manualmente ou por um job agendado. O CI fornece binário, Git, configuração e credenciais para ler controle/entradas e preservar revisões. Trate saídas 1 e 4 como necessidade de intervenção, e retenha o relatório como artefato conforme o ambiente. O Git Compose não cria o agendamento, não inicia daemon e não executa builds/deploys.

Não há coleta de revisões nem dependência de GitLab; remoção de fontes exige a política opt-in descrita abaixo. Promoção automática exige a política descrita abaixo. A captura tem limite de três tentativas; o timeout total padrão de `reconcile` continua `5m`. O protocolo e os limites de 8 MiB seguem a colaboração. A [decisão finita](../architecture/adr/0009-finite-reconciliation.md) registra o escopo e os trade-offs.

## Acompanhamento contínuo local

`watch` acompanha uma composição já compartilhada, em primeiro plano, até cancelamento ou uma falha que exija inspeção:

```sh
./bin/git-compose watch --config installation.local.yaml --repository financeiro \
  --composition hml-01-financeiro --interval 30s --max-backoff 5m --jitter 0.2 \
  --timeout 5m --format json
```

A primeira rodada começa imediatamente. As seguintes começam depois da conclusão da anterior e da espera calculada; não se sobrepõem nem acumulam atrasos. Cada uma relê o controle/definição no remoto, usa o mesmo `Reconcile`, preserva com CAS e mantém seu próprio workspace/relatório. A definição YAML v1 não muda; a configuração local pode optar pelo diagnóstico MR descrito abaixo. Catálogo e caminhos locais são carregados no início; reinicie o processo após alterar a configuração de instalação.

| Opção | Padrão | Contrato |
| --- | --- | --- |
| `--interval` | `30s` | Espera após sucesso, conflito ou ausência; mínimo `1s` |
| `--max-backoff` | `5m` | Teto de espera após falhas operacionais; deve ser >= intervalo |
| `--jitter` | `0.2` | Reduz a espera por fração aleatória de 0 até o valor; finito, >= 0 e < 1; `0` desativa |
| `--timeout` | `5m` | Limite de cada rodada, incluindo leitura do controle; não limita a sessão inteira |

Sucesso, conflito e ausência de base/fonte/definição mantêm o intervalo normal. Conflito pode ser resolvido por outro cliente; uma definição ausente pode ser compartilhada depois. Falhas `git_failed`, `timeout` e `snapshot_changed` dobram o backoff, limitado pelo teto. A primeira falha espera `min(2 × intervalo, teto)`; uma rodada sem essas falhas reinicia o backoff. O jitter padrão mantém a espera entre 80% e 100% do valor calculado. Se aumentar `--interval` além de `5m`, aumente também `--max-backoff`.

Cada retentativa começa pela leitura do controle remoto. Perda de CAS, proteção/permissão recusando push, resultado de push desconhecido, metadados incompatíveis, erro de relatório ou outra falha fora da lista acima encerram `watch` com o código correspondente. Use `inspect` antes de decidir reiniciar. Não há repetição automática do push anterior. Promoção depende do modo canônico; `automatic_blocked` encerra com 4 para inspeção.

Em texto, cada relatório é seguido por número/saída da rodada e próxima espera ou encerramento. Em JSON, a saída é **JSON Lines**, um objeto compacto por rodada:

```json
{"round":2,"exitCode":3,"nextDelay":"1m0s","failure":{"code":"git_failed","message":"Git falhou ao consultar refs; verifique acesso, conectividade, espaço em disco e versão do Git"}}
```

O exemplo mostra falha de leitura antes de obter o controle, com jitter desativado: não há relatório de candidata nesse caso. Quando disponível, `report` contém o relatório v1 completo e `reportPath` aponta para sua cópia local. `exitCode` descreve a rodada; 1 e 4 nos eventos de conflito e ausência não encerram a sessão. `nextDelay` aparece quando haverá nova espera, que pode ser interrompida por sinal. O bloco de evento não é publicado no controle Git.

Ctrl+C e SIGTERM cancelam também a espera e retornam 130 quando o resultado é conhecido. Interrupção durante push pode encerrar com 3 por resultado desconhecido. Falha ao escrever a saída encerra com 3; a revisão pode já ter sido preservada, então confira o remoto. Reiniciar deduplica usando o estado remoto, sem cursor local.

Cada rodada conserva workspace e relatório, mesmo sem mudanças. Monitore o disco e encerre o acompanhamento antes de limpar execuções locais manualmente; não existe GC automático. Erro genérico de Git pode representar rede, permissões ou capacidade e continuar com backoff até intervenção. Agrupamento de composições e cache compartilhado continuam pendentes; [webhooks GitLab](server.md#webhooks-gitlab-opt-in) já podem antecipar rodadas no servidor. O [servidor](server.md#polling-central-opt-in) recebe pedidos por API e oferece polling central opt-in pela mesma fila, com bloqueio durável até reconhecimento de operações incertas. O runner de CI pode seguir com `reconcile` finito. O [ADR-0010](../architecture/adr/0010-local-continuous-reconciliation.md) registra as decisões deste incremento.

## Promoção automática opt-in

Disponível no terceiro incremento da etapa 3, conforme o [ADR-0011](../architecture/adr/0011-automatic-publication.md). Atualize todas as instalações antes de ativar: clientes antigos recusam controles/revisões com o valor `automatic`. Voltar ao modo manual mantém essas revisões históricas e não restaura compatibilidade com clientes antigos.

Registre a política explicitamente, com a versão atual obtida por `inspect` (`absent` somente ao criar o primeiro controle):

```sh
./bin/git-compose share --config installation.local.yaml --definition composition.local.yaml \
  --target compose/hml-01/financeiro --mode automatic --expected SHA_ATUAL_DO_CONTROLE
./bin/git-compose reconcile --config installation.local.yaml --repository financeiro \
  --composition hml-01-financeiro --format json
```

`watch` usa a mesma política a cada rodada. `share --mode manual` desabilita a automação com CAS e nova versão; omitir `--mode` também registra `manual`. `prepare` e `resume` apenas preservam em ambos os modos; `compose` continua sem escrita remota. A alteração da versão exige nova candidata, sem reaproveitar revisões da configuração anterior.

Uma revisão pronta precisa estar preservada antes da tentativa. Base/fontes presentes são comparadas ao snapshot **publicado**: SHAs iguais, avanços comprovados e branches novas explicitamente incluídas na definição são elegíveis. Divergência ou ancestralidade inconclusiva produz `automatic_blocked`, saída 4, e encerra `watch`. A candidata remota permanece `ready`, mas o relatório local fica `blocked`. Repetir a rodada não remove esse bloqueio. Inspecione e, se apropriado, use `promote` manualmente com a versão atual; a revisão aprovada passa a ser a referência publicada para rodadas futuras. Ausência e conflito continuam impedindo promoção.

Sem publicação anterior, uma candidata válida pode criar o destino se ele estiver ausente; uma branch preexistente sem gestão é recusada. Antes de promover, uma nova consulta deve confirmar exatamente os SHAs capturados. Se mudarem ou desaparecerem, a rodada retorna `snapshot_changed` (3), conserva a candidata e permite que `watch` recomece com backoff. A consulta não bloqueia escritores das fontes: alterações posteriores podem ocorrer antes do push. A promoção publica o snapshot validado, com CAS protegendo definição/controle e destino, e a próxima rodada observa novas mudanças.

O relatório JSON local inclui `reconciliation.publication`: `state` (`promoted`, `unchanged`, `blocked`, `failed`), `target`, `revision` quando confirmada, `previousRevision` e `changes` da comparação com a publicação anterior, e `observedAt` da consulta final quando realizada. O texto também mostra o resultado. `unchanged` confirma o resultado já publicado sem alterar refs/metadados; o ID publicado pode ser de outra revisão com o mesmo commit. A evidência local não entra no controle nem na revisão preservada.

Falha após preservação não descarta a candidata. CAS perdido, destino divergente, tag incompatível e resultado desconhecido encerram o acompanhamento; use `inspect` antes de decidir outra operação. Falha ao gravar relatório/saída pode ocorrer após uma promoção bem-sucedida e não desfaz o remoto. A promoção não executa nem valida builds, CI, deploys ou aprovações MR. O operador opta por esse critério de elegibilidade; remoção de fontes exige uma política independente, descrita abaixo.


## Evidência opcional de merge requests GitLab

Disponível em `reconcile` e `watch`, conforme o [ADR-0012](../architecture/adr/0012-merge-request-evidence.md). Configure o repositório local como no [exemplo GitLab](../../examples/installation.gitlab.example.yaml):

```yaml
schemaVersion: 1
repositories:
  - id: financeiro
    remote: https://gitlab.example.com/equipe/financeiro.git
    gitlab:
      url: https://gitlab.example.com
      project: equipe/financeiro
      tokenEnvironment: GITLAB_READ_TOKEN
stateDirectory: ./.git-compose
```

Forneça o valor de `GITLAB_READ_TOKEN` pelo mecanismo de segredos do seu ambiente, com acesso de leitura da API ao projeto. O arquivo contém somente o nome da variável. Se ela estiver configurada mas vazia/ausente, a evidência fica indisponível. Para acesso anônimo a projeto público, omita `tokenEnvironment`. Autenticação Git permanece independente. Sem `gitlab`, nenhum acesso à API é feito.

A URL exige HTTPS com certificado confiável pelo sistema, pode ter prefixo como `/gitlab` e não aceita credenciais, query ou fragmento. `project` usa caminho com namespace/subgrupos, correspondente ao remoto; IDs numéricos não são aceitos. SSH exige mesmo hostname/projeto da API, podendo ter porta diferente. Hosts SSH separados e aliases não são suportados neste incremento. Remotos HTTPS precisam corresponder também à origem e ao prefixo. Configuração incompatível é recusada antes da execução. Clientes antigos recusam o campo `gitlab` local; os formatos compartilhados continuam compatíveis.

A consulta ocorre somente para fonte ausente, com SHA preservado e base disponível, quando ancestralidade ainda não comprova integração. Um MR deve estar integrado no mesmo projeto, sem fork, com origem/destino correspondentes e `sha` exatamente igual ao SHA preservado. O commit resultante de merge ou squash precisa ser ancestral da base observada. Isso permite identificar squash e rebase com metadados correspondentes. Head diferente, inclusive após rebase, não comprova o snapshot anterior. Objetos ausentes não são buscados por SHAs da API.

O relatório JSON ganha `reconciliation.changes[].mergeRequests` e a saída em texto mostra o estado, o projeto, o número do MR e os SHAs correlacionados. `observedAt` registra o início da consulta desta fonte. Os estados são:

| Estado | Significado |
| --- | --- |
| `integrated` | Resultado do MR correlacionado pertence à base observada; `integration` também indica `integrated` |
| `unproven` | MR corresponde ao snapshot, mas seus resultados disponíveis não são ancestrais da base |
| `unknown` | MR corresponde ao snapshot, mas faltam resultado ou objetos para concluir |
| `not_found` | Consulta completa sem MR correspondente ao SHA preservado; não significa que a fonte não foi integrada |
| `unavailable` | API, credencial, resposta ou paginação indisponível/inconclusiva; evidência Git continua válida |

No padrão `block`, mesmo com `integrated`, a fonte continua ausente e a rodada retorna **4**, sem alterar fontes, definição, revisões ou publicação. Para retirar a fonte, revise e edite a definição por `share`, criando nova versão e candidata. Evidência MR isolada não autoriza promoção automática nem aprova CI. A política `remove-integrated` pode usar essa prova, conforme o contrato abaixo. Só relatórios locais contêm essa consulta; `inspect` mostra o estado canônico, sem ela.

A API usa apenas GET, sem redirecionamento ou retry. Os limites são 5s por requisição, 10s por busca/fonte, cinco páginas de 100 registros e 2 MiB por resposta, sempre respeitando o timeout total/cancelamento da rodada. Busca incompleta é descartada. Falhas 401/403/404/429/5xx ou timeout próprio do adaptador não transformam ausência em integração. `watch` mantém o intervalo normal da fonte ausente e consulta novamente na próxima rodada; reinicie após mudar a configuração local. Os testes usam HTTP/TLS locais e Git bare, sem validação de uma instalação GitLab real.

## Remoção de fontes integradas opt-in

Disponível conforme o [ADR-0013](../architecture/adr/0013-integrated-source-removal.md). Atualize todas as instalações antes de ativar: clientes anteriores recusam o campo compartilhado `missingSourcePolicy` e composições sem fontes. Desativar não remove as revisões históricas incompatíveis.

```sh
./bin/git-compose share --config installation.local.yaml --definition composition.local.yaml \
  --target compose/hml-01/financeiro --missing-source remove-integrated \
  --expected SHA_ATUAL_DO_CONTROLE
./bin/git-compose reconcile --config installation.local.yaml --repository financeiro \
  --composition hml-01-financeiro --format json
```

A política é independente da promoção: acrescente `--mode automatic` se também quiser essa automação; o padrão continua manual. `share --missing-source block` ou omitir a flag numa edição desabilita a remoção. `prepare`, `resume` e `compose` não retiram fontes.

Após ativar/editar a definição, preserve uma revisão enquanto as fontes ainda existem. A remoção exige snapshots da versão/digest vigentes e prova de integração de **todos os SHAs preservados** de cada fonte ausente, inclusive checkpoints, contra a mesma base capturada. Pode usar ancestralidade Git ou MR com head exato e merge/squash ancestral da base. Sem snapshot vigente, com base ausente, prova ambígua ou API necessária indisponível, mantém definição e publicação, saída 4. Uma única fonte sem prova bloqueia toda a retirada.

Antes de gravar, a rodada reconsulta as ausências/SHAs e captura as fontes remanescentes. Mudança de entrada retorna 3 (`snapshot_changed`), sem editar a definição; `watch` recomeça com backoff. A nova definição mantém a ordem restante e é preservada junto com a candidata/checkpoint em **um único CAS atômico**. Conflito retorna 1, com checkpoint da nova versão; falha operacional antes da preservação não publica a definição. CAS perdido retorna 4; resultado desconhecido exige inspeção. As revisões antigas continuam recuperáveis.

Se todas as fontes saírem, a definição passa a `sources: []`: candidata igual à base, zero etapas. Campo ausente/nulo continua inválido. A próxima rodada reutiliza o snapshot ou acompanha a base. No modo manual, a publicação anterior permanece; no automático, a candidata preservada passa pelas verificações usuais de histórico e promoção.

O relatório local inclui `reconciliation.sourceRemoval` com estado `blocked`, `failed` ou `preserved`, versões, fontes e prova por revisão/SHA. Texto mostra a transição e as referências; JSON inclui os MRs correlacionados. `preserved` não significa promovida. `failed` pode ter resultado remoto desconhecido: use `inspect`. A consulta detalhada fica no relatório local; Git conserva o histórico da definição e os snapshots das revisões.

O consentimento cobre os snapshots conhecidos; commits nunca preservados não podem ser inferidos após exclusão. Branch pode reaparecer depois da última observação, pois CAS protege controle/candidata, sem bloquear fontes. A retirada não apaga branches remotas nem se desfaz sozinha. Para reintroduzir uma fonte ou remover uma fonte sem prova automática, edite explicitamente a definição por `share`.

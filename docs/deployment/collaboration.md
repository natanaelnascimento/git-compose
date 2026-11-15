# Revisões e colaboração pela CLI

Disponível na etapa 2, com Git 2.39+, sem servidor ou banco. Usa a branch `git-compose/control` e tags `git-compose/revisions/<id>` no **mesmo remoto selecionado pelo catálogo**. Push atômico é obrigatório; não há fallback. O comando `compose` continua exclusivamente local. As decisões estão nos [ADRs 0007](../architecture/adr/0007-shared-revisions-and-atomic-promotion.md) e [0008](../architecture/adr/0008-checkpoint-resolution.md).

## Compartilhar e preparar

Use os [YAMLs v1](../../examples/README.md), ajustando remoto e branches. Para o primeiro registro em um remoto sem controle:

```sh
./bin/git-compose share --config installation.local.yaml --definition composition.local.yaml \
  --target compose/hml-01/financeiro --expected absent
./bin/git-compose inspect --config installation.local.yaml --repository financeiro
./bin/git-compose prepare --config installation.local.yaml --repository financeiro \
  --composition hml-01-financeiro
```

`share` grava a definição e o destino, com modo manual por padrão. `--expected absent` só vale quando a branch de controle ainda não existe. Para qualquer edição, inclusive adicionar outra composição, obtenha o SHA atual por `inspect` e passe-o em `--expected`. Divergência exige revisar o estado remoto e reapresentar a alteração; a CLI não repete a escrita automaticamente. O destino de uma composição existente não pode ser trocado nesta etapa.

`--repository` é o alias do catálogo da instalação. O controle cria uma identidade compartilhada de repositório; outra instalação pode usar alias diferente apontando para o mesmo remoto. `--composition` é o ID da definição compartilhada, não um caminho YAML. `prepare` lê a definição do remoto, captura base/fontes, compõe e preserva uma revisão pronta ou checkpoint de conflito. Falha de composição não cria revisão nem altera publicação. Conflito preservado retorna 1.

O relatório de `prepare` contém `revisionId`, `controlVersion`, `preserved` e `snapshot.definitionVersion`. Seus objetos e metadados ficam em tag durável; o relatório local fica no diretório exclusivo da execução. Remover esse workspace não remove a revisão remota. Cada chamada de `prepare` cria outra candidata; use [reconcile](reconciliation.md) para reutilizar um snapshot existente ou preparar outro somente quando necessário.

## Promover manualmente

Escolha uma revisão `ready` de `inspect`, confira seu snapshot, resultado e árvore. Use seu ID em `REVISION_ID` e o SHA atual do controle em `CONTROL_SHA` nos comandos abaixo; essas variáveis devem ser preenchidas com os valores reais exibidos pela CLI.

```sh
./bin/git-compose promote --config installation.local.yaml --repository financeiro \
  --revision "$REVISION_ID" --expected "$CONTROL_SHA"
```

A promoção valida a versão da definição, recupera a tag e compara seus metadados. A primeira publicação exige destino ausente. Uma branch preexistente é recusada mesmo com prefixo `compose/`; não há adoção automática. Publicações seguintes comparam a ponta remota com o commit registrado anteriormente. O push atômico atualiza controle e destino juntos; mudança concorrente em qualquer um impede a operação. Proteção que proíbe non-fast-forward não é desativada pela ferramenta.

Uma revisão com versão antiga da definição ou conflito não é promovida. Resultado igual ao já publicado retorna `same_result` (saída 4), sem alterar metadados. Promoção é uma escolha explícita do snapshot preservado: não faz polling nem recaptura automaticamente fontes mais novas. `reconcile` e `watch` detectam alterações/exclusões e, no modo explícito `automatic`, podem promover revisões elegíveis, conforme o [contrato de reconciliação](reconciliation.md#promoção-automática-opt-in). `share --mode manual` é o padrão; `--mode automatic` registra a política e uma nova versão por CAS. `prepare` e `resume` apenas preservam em ambos os modos. Clientes anteriores ao ADR-0011 recusam controles com modo/revisões automáticos; atualizar todas as instalações antes de ativar.

## Resolver e retomar

No conflito, o relatório informa checkpoint, último commit válido, SHA da fonte conflitante e caminhos. O workspace preservado contém o merge interrompido: resolva os arquivos e conclua um commit de merge ali, com Git e sua identidade. `resume` apenas lê esse repositório para importar os objetos; não modifica o checkout usado para a resolução.

Se o workspace já foi removido, em um clone local de resolução busque a tag `refs/tags/git-compose/revisions/<checkpoint-id>`. Ela fornece os objetos do checkpoint. Crie uma branch a partir do último commit válido e faça merge `--no-ff` do **SHA capturado da fonte conflitante**, resolvendo e concluindo o merge. Esses são passos humanos; não execute merge na fonte ou na publicação.

Preencha `CHECKPOINT_ID` e `RESOLUTION_SHA` com o ID preservado e o SHA completo do merge concluído; ajuste o caminho local:

```sh
./bin/git-compose resume --config installation.local.yaml --repository financeiro \
  --revision "$CHECKPOINT_ID" --resolution-repository /caminho/do/clone-de-resolucao \
  --resolution-commit "$RESOLUTION_SHA"
```

O merge deve ter exatamente dois pais: último commit válido e SHA da fonte conflitante, nessa ordem. Commits extras, squash, pais invertidos ou outra versão/snapshot são recusados. Antes de importar, a CLI recaptura todas as entradas e exige os mesmos SHAs e versão da definição. Mudança exige preparar e resolver outra candidata; erro de rede não autoriza continuar com informação antiga. Alterações humanas dentro do merge são aceitas e preservadas, sem validação funcional.

Uma nova execução aplica as fontes restantes. Sua revisão registra `parentRevision`; o checkpoint anterior permanece inalterado. Novo conflito gera outro checkpoint. Sucesso continua aguardando `promote`, sem atualizar a publicação automaticamente.

## Saída, falhas e recuperação

Todos esses comandos aceitam `--format text|json` (padrão `text`) e `--timeout` positivo (padrão `5m`). Flags desconhecidas e argumentos extras são recusados. `prepare`/`resume` sempre conservam seus repositórios exclusivos e relatórios; `share`, `inspect` e `promote` usam repositórios privados de transporte. Não há limpeza automática dos diretórios dessas operações.

`share`, `inspect` e `promote` em JSON retornam `version` (SHA do controle ou `absent`) e `state` (metadados canônicos). `inspect` também informa `observedRefs`: pontas observadas dos destinos e tags de revisão; valor vazio significa ref ausente. Compare essas pontas com os registros do controle para identificar alteração externa. A observação remota não é uma transação global de leitura. `prepare`/`resume` retornam relatório JSON v1 com campos compartilhados adicionais. Erros vão para stderr, sem valores sensíveis ou stderr bruto do Git. Erro antes da composição não produz relatório de candidata.

| Saída | Significado |
| --- | --- |
| 0 | Operação concluída; em `prepare`/`resume`, revisão pronta e preservada |
| 1 | Checkpoint de conflito preservado |
| 2 | Flags, configuração, definição ou identificadores inválidos |
| 3 | Falha operacional, acesso, timeout, metadados incompatíveis ou resultado de push desconhecido |
| 4 | Concorrência, revisão obsoleta/não pronta, destino divergente/não gerenciado ou resultado já publicado; inspecionar e reconciliar |
| 130 | Cancelamento antes de push; durante push, resultado pode ser desconhecido e retornar 3 |

Preservação e promoção são operações separadas: falha na promoção deixa a revisão recuperável e a publicação anterior. Uma resposta de push pode se perder após sucesso. O adaptador consulta as refs afetadas antes de confirmar ou recusar; nunca repete o push cegamente. Em `outcome_unknown`, execute `inspect` e confira refs, IDs de operação e revisão. Erros de escrita de `share`/`promote` informam o ID da operação em stderr: compare-o à versão da definição ou ao campo `operation` da publicação. Para preservação, o ID é `runId` do relatório. Se o controle avançou por outra operação, reveja o estado antes de decidir qualquer nova escrita. Uma falha em salvar o relatório local pode ocorrer depois de a revisão já estar preservada; `inspect` continua sendo a fonte compartilhada.

Se `prepare` perdeu o CAS durante a composição, a candidata permanece local e a CLI retorna erro. Inspecione o remoto e execute nova preparação com a definição atual; não há importação genérica de relatório local nem retomada de uma preservação incompleta nesta entrega.

## Proteções e limites operacionais

Reserve `git-compose/control` e as tags de revisão. Restrinja escrita no controle a operadores autorizados e proteja tags contra alteração/exclusão. Destinos gerenciados precisam permitir substituição com lease; não remova regras de proteção automaticamente. Outros clientes privilegiados ainda podem mudar refs: a ferramenta detecta divergências, mas não promete imutabilidade absoluta.

Exclua controle e tags de metadados dos pipelines existentes. O texto `[skip ci]` dos commits é uma indicação e depende do provedor; não garante exclusão universal. A ferramenta não executa builds, deploys, hooks, drivers/filtros externos ou scripts dos sistemas compostos. Autenticação usa os mecanismos Git do [contrato local](local.md), também no push.

Sem GC, expiração ou adoção automática: todas as revisões e checkpoints permanecem preservados. Cada JSON de controle/metadados tem limite de 8 MiB; exceder esse limite interrompe a escrita e não remove objetos. Retenção avançada, backup de servidor e capacidade maior continuam em D-05. A [remoção opt-in](reconciliation.md#remoção-de-fontes-integradas-opt-in) usa nova versão da definição e mantém revisões históricas. Não prometa mesma identidade de commit em reconstruções; recuperação de uma revisão usa seus objetos originais.

Os testes usam remotos bare locais, SHA-1 e SHA-256. Não comprovam ACLs, proteção de tags, credenciais, atomicidade ou configuração de pipeline de uma instalação GitLab/GitHub. Esses contratos precisam ser verificados no remoto escolhido antes de uso compartilhado.

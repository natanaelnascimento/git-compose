# Servidor opcional

Disponível: API HTTP autenticada, fila PostgreSQL e worker sequencial para
inspeção, reconciliação e promoção. Compartilhamento/edição de definição e resolução
continuam na CLI. Polling central e webhooks GitLab opt-in estão disponíveis; a [bancada web opt-in](web.md) oferece sessão de operador, inspeção e promoção.
Os [ADRs 0014](../architecture/adr/0014-optional-server.md), [0015](../architecture/adr/0015-central-polling.md), [0016](../architecture/adr/0016-gitlab-webhooks.md) e [0017](../architecture/adr/0017-operational-retention.md) registram os contratos.

## Executar sem Docker

Requisitos: Linux/macOS, Go 1.26+ para compilar, Git 2.39+ e PostgreSQL 17.
A CLI local continua funcionando sem PostgreSQL. Registre primeiro a composição
com [share](collaboration.md#compartilhar-e-preparar), usando suas credenciais Git.

```sh
go build -o bin/git-compose-server ./cmd/git-compose-server
cp examples/server.example.yaml server.local.yaml
./bin/git-compose-server --config server.local.yaml
```

Antes de executar, ajuste o arquivo: `installation` aponta para o catálogo existente,
relativo ao YAML do servidor; cada scope contém o alias, ID da composição e destino
exatos. Defina `GIT_COMPOSE_DATABASE_URL` e `GIT_COMPOSE_API_TOKEN` no ambiente por
seu mecanismo de segredos. A primeira contém a URL PostgreSQL com acesso ao schema;
a segunda deve ser aleatória, com ao menos 32 caracteres (por exemplo, gerada por
`openssl rand -hex 32`). Os YAMLs guardam somente nomes das variáveis, nunca valores.
O token concede acesso de operador a todos os scopes; a escrita Git usa a conta
de serviço e os mecanismos de autenticação do Git. O servidor não aceita URLs,
caminhos de resolução ou novos destinos em pedidos HTTP.

O padrão é `127.0.0.1:8080`, timeout por operação 300s. Listen exige IP explícito;
para acesso remoto use proxy TLS e mantenha a porta interna sem exposição direta.
Não há sessões de navegador, cookies ou CORS; pedidos com `Origin` são recusados.
Configuração, token e catálogo são carregados no startup; reinicie após alterá-los.

## API v1

Todos os endpoints `/v1/` exigem `Authorization: Bearer TOKEN`. `/livez` e `/readyz`
são públicos e informam apenas status. DB indisponível torna readiness/API 503.
Inspeção consulta o Git; uma falha remota não fornece cache como se fosse atual.

| Método e caminho | Resultado |
| --- | --- |
| GET `/v1/scopes` | Allowlist do operador |
| GET `/v1/repositories/{repo}/compositions/{id}` | Controle canônico filtrado, versão e refs observadas |
| POST `/v1/repositories/{repo}/compositions/{id}/reconcile` | Enfileira uma rodada; corpo `{}` |
| POST `/v1/repositories/{repo}/compositions/{id}/promote` | Enfileira promoção; corpo `{"revision":"ID","expected":"SHA_DO_CONTROLE"}` |
| GET `/v1/jobs/{id}` | Estado e resultado durável do pedido |
| GET `/v1/repositories/{repo}/compositions/{id}/jobs` | Até 50 jobs recentes, sem resultados; `?state=needs_inspection` lista até 50 pendências não reconhecidas, mais antigas primeiro |
| GET `/v1/repositories/{repo}/compositions/{id}/recovery` | Barreira após restauração; ausência retorna `{"required":false}` |
| POST `/v1/repositories/{repo}/compositions/{id}/recovery/acknowledge` | Libera a barreira do scope após inspeção do Git atual com `{"expected":"SHA_ATUAL_DO_CONTROLE"}` |
| POST `/v1/jobs/{id}/acknowledge` | Reconhece inspeção com corpo `{"expected":"SHA_ATUAL_DO_CONTROLE"}`; não repete o job |

POST de reconcile/promote exige JSON e `Idempotency-Key`: ID único de 16–100 caracteres (letras/números,
ponto, hífen ou sublinhado; primeiro caractere alfanumérico). Reutilize a mesma chave
quando a resposta HTTP se perder. Outro payload com a mesma chave retorna 409.
Um pedido ativo por alias de repositório evita colisões locais; outro cliente ainda
pode escrever Git, então CAS permanece obrigatório. Repositório/composição fora da
allowlist retorna 404. Destino remoto diferente do configurado impede execução.

Exemplo após fornecer o token ao ambiente e ajustar o scope:

```sh
curl --fail-with-body http://127.0.0.1:8080/v1/scopes \
  -H "Authorization: Bearer $GIT_COMPOSE_API_TOKEN"

# Conserve a chave para consultar/repetir o mesmo pedido.
job_id=$(openssl rand -hex 16)
curl --fail-with-body -X POST \
  http://127.0.0.1:8080/v1/repositories/financeiro/compositions/hml-01-financeiro/reconcile \
  -H "Authorization: Bearer $GIT_COMPOSE_API_TOKEN" \
  -H 'Content-Type: application/json' -H "Idempotency-Key: $job_id" -d '{}'

curl --fail-with-body "http://127.0.0.1:8080/v1/jobs/$job_id" \
  -H "Authorization: Bearer $GIT_COMPOSE_API_TOKEN"
```

202 significa pedido registrado, não publicação. O header `Location` aponta para o
job. Estados: queued, running, completed, needs_inspection. Consulte `result`:
reconciliação pronta preserva candidata; conflito conserva checkpoint. No modo
manual, publique depois com promote usando a revisão e versão atual obtidas pela
inspeção. No modo automático, reconcile reutiliza a política já registrada no Git.
Um erro/CAS perdido exige inspeção, sem retry automático. Falhas de promoção
informam `result.operation`, correlacionável com a publicação Git em caso de
resposta perdida. Reconciliações identificam a execução em `result.runId`.

## Startup, restart e indisponibilidade

Schema v5 preserva os jobs, a origem e o reconhecimento de inspeção existentes e
mantém `result_compacted` para distinguir resultados resumidos e acrescenta barreiras duráveis de restauração em `git_compose_recovery`. A migração preserva hashes de webhook, chaves de idempotência e reconhecimentos de inspeção. Faça backup antes de atualizar; não há downgrade e o binário anterior
recusa esse schema. A versão do YAML permanece 1.

O app obtém um advisory lock de sessão exclusivo por banco, inicializa schema v5
ou migra v1/v2/v3/v4→v5 numa transação e valida acesso às composições/destinos no Git antes de abrir HTTP.
Uma segunda instância ou schema incompatível impede startup. O lock é monitorado
a cada segundo; perda da conexão cancela o servidor e os processos Git.

Ao reiniciar, pedidos queued continuam; running vira needs_inspection. Nunca se
repete um push apenas porque a execução foi interrompida. Inspecione a composição,
versão, revisão preservada e destino efetivo. Só então decida um novo pedido com
nova chave; para promoção use o SHA atual do controle. Repetir a chave antiga
retorna seu estado histórico, sem reexecução. Falha SQL após um push pode deixar
running no banco embora o Git já tenha mudado. Uma restauração de backup tem os
mesmos limites: SQL não desfaz nem confirma publicação Git.

SIGINT/SIGTERM cancelam trabalho, encerram processos Git e drenam HTTP. Relatórios
locais continuam em `stateDirectory/runs/<id>/report.json`; resultados SQL omitem
paths locais. Para resolver checkpoint use [resume](collaboration.md#resolver-e-retomar)
na CLI com o acesso Git adequado. Nenhum build/deploy/script das aplicações é executado.

## Backup e capacidade

O operador deve monitorar espaço de banco, estado local e remoto Git. Por padrão,
jobs, resultados (máximo 8 MiB por reconciliação), workspaces e revisões são mantidos.
A [retenção opt-in](#retenção-e-capacidade-opt-in) compacta resultados e remove
execuções prontas do servidor; revisões Git e identidades de pedidos permanecem.
O limite de 8 MiB dos metadados canônicos também continua valendo. Falha de espaço
interrompe a operação e pode exigir inspeção do remoto.

Pare o app para backup/restauração operacional. Faça dump PostgreSQL com as ferramentas
da versão 17, preserve catálogo/configuração e segredos em canal protegido, e
mantenha backup independente das refs de controle, tags de revisão e objetos Git.
Retenha relatórios/workspaces de resoluções pendentes. Ao restaurar, inicie uma única
instância, inspecione jobs interrompidos e compare Git antes de novas escritas.
Os comandos de [backup/restauração offline](#backup-e-restauração-offline) automatizam a captura e a importação dos dados do aplicativo, estado e bundles. Agendamento, armazenamento externo e backups completos do PostgreSQL/provedor permanecem responsabilidade operacional. Retenção operacional é opt-in e não substitui backups.

## Polling central opt-in

Acrescente ao YAML do servidor e reinicie:

```yaml
polling:
  enabled: true
  interval: 30s
  maxBackoff: 5m
  jitter: 0.2
```

Ausente ou `enabled: false` desabilita o agendamento periódico; API e webhooks
configurados continuam disponíveis. Todos os scopes
autorizados são acompanhados; a primeira tentativa é imediata, quando a fila permite.
Intervalo mínimo 1s, teto >= intervalo e jitter >=0 e <1. Os valores acima são padrões.
O intervalo começa depois de concluir o job; rodadas perdidas não se acumulam.
Há um job ativo por alias de repositório e um worker para a instalação; uma operação
manual ou outro scope ocupado adia a rodada. Não há garantia de latência sob carga.

Cada pedido tem ID novo e `trigger: poll`, mas consulta Git novamente e reutiliza
snapshots existentes. Só uma alteração exige nova candidata. Promoção continua
manual por padrão; política automática já registrada no Git pode promover com CAS.
Conflitos preservados continuam em acompanhamento e exigem `resume` pela CLI.

Uma falha Git na leitura inicial do controle, sem cancelamento e antes de entrar no
Core, pode terminar com `result.retryable: true`. Backoff dobra até o teto e jitter
subtrai até a fração configurada; uma rodada normal reseta o backoff. Outras falhas,
inclusive fonte ausente, CAS perdido e resultado de push desconhecido, permanecem
`needs_inspection`. Nenhum push é repetido automaticamente por causa de falha.

Qualquer job não reconhecido em `needs_inspection`, inclusive pedido de API ou
interrompido no restart, pausa novas rodadas automáticas de **todo o alias**. O
laço apenas consulta SQL enquanto bloqueado. Pedidos manuais continuam disponíveis
para correção, mas não reconhecem a pendência implicitamente.

Para retomar, liste pendências em cada scope do alias, leia cada resultado por
`GET /v1/jobs/{id}` e inspecione a composição pela API ou CLI. Confira controle,
revisões preservadas e SHAs efetivos das refs; decida qualquer correção necessária.
Então reconheça **cada job** com o SHA atual do controle retornado pela inspeção:

```sh
curl --fail-with-body -X POST http://127.0.0.1:8080/v1/jobs/ID_DO_JOB/acknowledge \
  -H "Authorization: Bearer $GIT_COMPOSE_API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"expected":"SHA_ATUAL_DO_CONTROLE"}'
```

Esse endpoint usa o mesmo token, dispensa Idempotency-Key, relê Git e recusa SHA
antigo com 409. Guarda `inspectionVersion`, mantendo estado e resultado históricos.
Não publica nem repete o job. A próxima rodada relê o remoto e respeita CAS;
reconhecer não comprova automaticamente o resultado de uma publicação anterior.
Uma pendência fora da allowlist exige restaurar seu scope para inspeção/reconhecimento.

Reinício mantém bloqueios e jobs queued; descarta temporizadores/backoff em memória.
Falha SQL encerra o serviço e shutdown cancela laços e worker. Jobs, relatórios e
workspaces crescem a cada rodada mesmo sem mudança Git; monitore disco e banco,
configurando a retenção operacional quando apropriado. Coleta de revisões Git continua manual e fora do contrato automático. Webhooks não são necessários para acompanhar.

## Webhooks GitLab opt-in

Configure `gitlab.url` e `gitlab.project` no catálogo conforme o
[exemplo GitLab](../../examples/installation.gitlab.example.yaml); o remoto deve
corresponder a esse projeto. Não é preciso token de leitura MR para receber eventos.
Acrescente ao YAML do servidor e reinicie, ajustando alias e ID numérico do projeto:

```yaml
gitlabWebhooks:
  - repository: financeiro
    projectID: 42
    tokenEnvironment: GIT_COMPOSE_FINANCEIRO_WEBHOOK_TOKEN
```

Forneça um segredo aleatório próprio de pelo menos 32 caracteres pela variável
indicada. Cada projeto exige segredo distinto, diferente dos tokens de operador/MR.
Ausência de `gitlabWebhooks` mantém as rotas desabilitadas (404). Não há cadastro
automático de webhooks no provedor nem rotação sem restart.

No GitLab, crie um webhook de projeto para **cada scope** desejado, apontando para
`https://compose.example.com/hooks/gitlab/financeiro/hml-01-financeiro`. Configure
o segredo no campo **Secret token**, ative **Push events** de branches e **Merge
request events**, mantendo verificação TLS. O proxy deve encaminhar os headers
`X-Gitlab-Token`, `X-Gitlab-Event` e `X-Gitlab-Event-UUID`. Restrinja exposição e
tráfego no proxy; o bearer de operador não é usado nesta rota. Em Docker, acrescente
a variável de segredo ao ambiente do app; `.env` sozinho não a injeta no container.

O servidor confere ID numérico, caminho e URL web do projeto contra o catálogo e
exige UUID do evento, JSON até 1 MiB e header/tipo compatíveis. Campos de SHAs,
commits e URLs de clone não são usados para executar. Eventos geram apenas
`reconcile` no scope da rota: worker relê Git e usa a política de promoção canônica.
MR recebido não comprova integração nem remove fontes. A resolução permanece na CLI.

| Resposta | Significado e ação |
| --- | --- |
| 202, ID e estado | Job registrado ou reentrega já conhecida; não confirma publicação. Consulte pela API de operador |
| 200 `ignored_managed_ref` | Push de controle ou destino autorizado ignorado para evitar realimentação |
| 401 / 403 | Segredo inválido, projeto divergente ou Origin; corrija configuração |
| 400 / 413 / 415 | UUID/evento/JSON inválido, corpo grande ou tipo incorreto; tags e outros eventos não são suportados |
| 409 `event_uuid_conflict` | UUID já registrado com conteúdo diferente; inspecione o emissor |
| 409 `inspection_required` | Novo evento bloqueado por pendência do alias; inspecione e reconheça pela API de operador |
| 503 `repository_busy`, Retry-After 5 | Alias com job ativo; evento não foi registrado, reenvie depois |
| 503 `database_unavailable` | Recebimento não confirmado; verifique SQL e reenvie o mesmo UUID/corpo |

UUID idêntico com o mesmo corpo retorna o mesmo job, inclusive após restart ou
`needs_inspection`, sem reexecução. Um novo UUID fora de ordem lê o estado atual e
reutiliza revisão/publicação se não houve mudança. Armazenam-se apenas ID derivado,
hash do pedido e `trigger: webhook`, sem payload cru/segredo. O segredo de webhook
não permite consultar relatórios ou reconhecer inspeções.

Não há inbox/fan-out durável para eventos recusados por ocupação. Configure polling
para cobrir eventos perdidos e alterações ocorridas durante jobs ativos; não suponha
que o GitLab reenvia automaticamente respostas 503. Sem polling, o operador/emissor
precisa reenviar ou pedir reconciliação manual. `running` interrompido vira
`needs_inspection` e bloqueia novos eventos de todo o alias até reconhecimento.
Falhas de jobs webhook exigem inspeção, sem retry interno. Testes usam HTTP local,
Git bare e PostgreSQL; configuração/entrega de GitLab real requer validação externa.

## Retenção e capacidade opt-in

Configure no YAML do servidor e reinicie:

```yaml
retention:
  enabled: true
  keepFor: 168h
  interval: 1h
  batchSize: 100
capacity:
  maxStateBytes: 10737418240  # 10 GiB de arquivos regulares no stateDirectory
  maxResultBytes: 1073741824 # 1 GiB de JSON dos resultados no PostgreSQL
```

Os blocos são independentes: retenção ausente/false não coleta; limite zero ou
omitido não bloqueia por capacidade. `keepFor` aceita durações Go (use `168h`, não
`7d`), mínimo 1h; intervalo mínimo 1m, lote 1–1000. Os valores de idade, intervalo e
lote acima são padrões; os limites de bytes são apenas exemplos para ajustar à
instalação. O [ADR-0017](../architecture/adr/0017-operational-retention.md) fixa o contrato.

A cada passagem, inclusive no startup, coleta até um lote de reconciliações
`completed` cujo resultado está `ready` e preservado, mais antigas que `keepFor`
pelo horário da última atualização, apenas nos scopes configurados. Remove o
clone e report.json associados e troca o resultado SQL por um resumo, sinalizado
por `resultCompacted: true` em GET/reentrega do job. O resumo mantém estado, IDs,
commit/tree, horários e as evidências locais de reconciliação/remoção/publicação.
Snapshot e etapas completos permanecem na revisão preservada no Git; use `inspect`
na CLI para localizar a revisão indicada por `revisionId`. Exporte relatórios antes
do prazo se precisar do arquivo original, inclusive seus caminhos locais.

Não apaga linhas de jobs nem expira chaves de idempotência ou UUIDs de webhook.
Uma reentrega antiga recebe o mesmo job resumido, sem nova publicação; payload
incompatível continua recusado. Não coleta queued/running, conflitos, falhas mesmo
reconhecidas, promoções explícitas ou scopes fora da configuração. Workspaces de
CLI, órfãos e execuções legadas sem marcador de servidor são mantidos; os resultados
SQL legados elegíveis podem ser compactados. Candidatas, publicações e checkpoints
no Git continuam preservados. Inspeções HTTP liberam seu próprio scratch ao terminar.

Ao atingir qualquer limite, pedidos novos recebem 503 `capacity_exceeded`; polling
aguarda e o worker mantém queued sem executar. Webhook novo não é confirmado e
exige reentrega ou cobertura por polling. Consultas, inspeção e reconhecimento
continuam disponíveis; reentrega de chave conhecida também. A coleta continua e
pode liberar capacidade; caso os dados retidos sejam protegidos, provisione espaço,
revise limites e faça manutenção manual após inspecionar/arquivar o necessário.
Não apague linhas de jobs para liberar espaço sem aceitar perda de idempotência.

Os limiares medem bytes lógicos, não espaço físico: não cobrem índices/WAL SQL,
blocos alocados, capacidade remota nem crescimento de uma operação já iniciada.
Symlinks de aplicações não são seguidos na medição. A varredura do estado e a soma
SQL têm custo proporcional aos dados e só ocorrem com limites configurados. Linhas
resumidas, evidências, falhas e revisões continuam crescendo. Readiness informa
saúde do serviço, não disponibilidade de espaço para executar novos jobs.

O coletor usa contexto de 30s para a passagem; chamadas de filesystem em andamento
terminam antes de liberar o shutdown, podendo ultrapassar esse prazo. Falha encerra
o serviço para inspeção de
banco/estado gerenciado, sem repetir operações Git. A limpeza pode ser retomada após
restart se foi interrompida entre filesystem e SQL. Um diretório vazio residual é
possível se o processo morrer na última etapa. Retenção não automatiza backup,
restore, VACUUM FULL ou coleta de revisões Git; conserve os backups independentes.

## Backup e restauração offline

O [ADR-0018](../architecture/adr/0018-operational-backup-restore.md) define o
formato e os limites. Requer o binário do servidor e Git; não precisa de `pg_dump`
nem de ferramentas PostgreSQL adicionais. `--verify-backup` dispensa configuração,
banco e acesso ao remoto original. Os demais comandos usam o mesmo YAML e variáveis
do servidor. Interrupção por Ctrl+C cancela o trabalho; erro retorna 1, opções ou
configuração inválidas retornam 2. Não há agendamento embutido.

1. Pare o servidor e qualquer CLI/runner que use seu `stateDirectory`. Suspenda
   produtores de eventos e pedidos durante a captura/restauração. O comando obtém
   o mesmo lock PostgreSQL do serviço e recusa servidor ativo. Esse lock não impede
   outra instalação de alterar Git nem uma CLI de escrever arquivos; não modifique
   os diretórios durante a operação.
2. Use estado gerenciado já inicializado e um diretório de backup **inexistente**,
   fora do estado. Crie o diretório pai antes e execute:

   ```sh
   mkdir -p backups
   ./bin/git-compose-server --config server.local.yaml --backup backups/captura-01
   ./bin/git-compose-server --verify-backup backups/captura-01
   ```

   O backup contém `jobs.jsonl` (todas as identidades, resultados e evidências SQL),
   `state/` (incluindo conflitos e resoluções locais), `server.yaml`,
   `installation.yaml`, `repository-N.bundle` e `manifest.json`. O manifesto é
   escrito por último e limitado a 1 MiB; sua ausência indica captura incompleta.
   O diretório é privado; arquivos são privados, preservando execução do dono quando
   necessária. Não há compressão, criptografia, assinatura ou envio externo. Proteja
   e verifique novamente a cópia após transportá-la; o checksum não autentica origem.
   Código, relatórios e estado podem conter dados sensíveis. Segredos resolvidos de
   ambiente não entram nos YAMLs; preserve-os num canal separado.
3. Para restaurar, prepare um banco/schema dedicado vazio e um caminho de estado
   **inexistente**, cujo pai já exista. Copie os YAMLs arquivados para configurações
   de recuperação e ajuste `installation`, `stateDirectory`, bind e referências de
   segredos. Preserve aliases, scopes, destinos e remotos do manifesto. A URL de
   banco vem da variável configurada e deve apontar para o novo destino. Os YAMLs
   arquivados nunca são carregados automaticamente pelo comando:

   ```sh
   ./bin/git-compose-server --config server.restore.yaml --restore backups/captura-01
   ./bin/git-compose-server --config server.restore.yaml
   ```

   A importação é lógica, com schema fornecido pelo binário. Não restaura roles,
   grants, extensões, tabelas externas ou WAL. O schema de origem pode ser v4/v5;
   o destino será v5. Não há downgrade. Não use esse comando sobre dados existentes.
4. Com a API no ar, inspecione cada composição pelo endpoint canônico e compare
   controle, publicações, revisões e resultados posteriores ao corte. Consulte
   GET `/v1/repositories/{repo}/compositions/{id}/recovery`. Uma resposta com
   `backupId` e sem `inspectionVersion` indica barreira ainda pendente. Novas
   operações retornam 409 `inspection_required`; polling e worker aguardam.
   Reentregas de IDs presentes no backup continuam consultáveis sem execução.
5. Após reconciliar o intervalo perdido com o Git e os emissores, envie POST
   `/v1/repositories/{repo}/compositions/{id}/recovery/acknowledge`, autenticado
   como operador, JSON `{"expected":"SHA_ATUAL_DO_CONTROLE"}`. SHA obsoleto retorna
   409 `stale_inspection`. Todos os scopes históricos do alias precisam de
   reconhecimento; reintroduza na allowlist um scope antigo quando necessário.
   Jobs queued/running do backup viraram `needs_inspection` e não voltam à fila.
   Reconheça suas pendências pelo endpoint de jobs quando apropriado; só depois
   decida novos pedidos com chaves novas. Isso permite retomada do polling sem
   repetir a fila anterior.

A restauração não escreve refs remotas nem exige que o remoto tenha regredido ao
backup. Uma publicação posterior continua preservada. Bundles fornecem controle,
revisões/checkpoints e destinos gerenciados com seus objetos; não cobrem branches
alheias, LFS ou o repositório inteiro. Verifique-os sem acesso ao remoto com
`--verify-backup`; recuperar o próprio Git é procedimento manual independente, com
inspeção e controle de concorrência. Nunca use `push --mirror` como restauração
operacional automática.

Identidades admitidas **depois** da captura não existem na cópia. A barreira exige
resolver esse intervalo e suspender reentregas antigas antes de liberar tráfego;
não há garantia de idempotência para IDs não recuperados. Não restaure um dump SQL
por fora do comando esperando que essas barreiras sejam instaladas automaticamente.

Falha ou queda pode deixar diretórios incompletos. `.restore-incomplete` impede
startup e só é removido depois de confirmar o commit SQL. Conserve os destinos
parciais para inspeção, verifique o banco e repita a recuperação em **novos destinos
vazios**. Não remova o marcador nem apague dados operacionais para forçar startup.
Checksum, snapshots e bundles não tornam SQL/filesystem/Git uma captura atômica;
backups físicos, PITR, fsync coordenado, agendamento e armazenamento externo
continuam fora deste incremento.

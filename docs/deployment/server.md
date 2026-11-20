# Servidor opcional

Disponível: API HTTP autenticada, fila PostgreSQL e worker sequencial para
inspeção, reconciliação e promoção. Compartilhamento/edição de definição e resolução
continuam na CLI. Polling central opt-in está disponível; frontend e webhooks permanecem futuros.
Os [ADRs 0014](../architecture/adr/0014-optional-server.md) e [0015](../architecture/adr/0015-central-polling.md) registram os contratos.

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

Schema v2 preserva os jobs existentes e acrescenta origem do pedido e reconhecimento
de inspeção. Faça backup antes de atualizar; não há downgrade e o binário anterior
recusa esse schema. A versão do YAML permanece 1.

O app obtém um advisory lock de sessão exclusivo por banco, inicializa schema v2
ou migra v1→v2 numa transação e valida acesso às composições/destinos no Git antes de abrir HTTP.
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

O operador deve monitorar espaço de banco, estado local e remoto Git. Não há GC:
jobs, resultados (máximo 8 MiB por reconciliação), workspaces e revisões são mantidos.
O limite de 8 MiB dos metadados canônicos também continua valendo. Falha de espaço
interrompe a operação e pode exigir inspeção do remoto.

Pare o app para backup/restauração operacional. Faça dump PostgreSQL com as ferramentas
da versão 17, preserve catálogo/configuração e segredos em canal protegido, e
mantenha backup independente das refs de controle, tags de revisão e objetos Git.
Retenha relatórios/workspaces de resoluções pendentes. Ao restaurar, inicie uma única
instância, inspecione jobs interrompidos e compare Git antes de novas escritas.
Ainda não há automação de backup/restore ou política de retenção.

## Polling central opt-in

Acrescente ao YAML do servidor e reinicie:

```yaml
polling:
  enabled: true
  interval: 30s
  maxBackoff: 5m
  jitter: 0.2
```

Ausente ou `enabled: false` mantém apenas pedidos explícitos. Todos os scopes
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
pois retenção/GC permanecem manuais. Webhooks não são necessários para acompanhar.

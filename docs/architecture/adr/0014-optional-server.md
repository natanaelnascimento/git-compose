# ADR-0014 — Primeiro incremento do servidor opcional

- Status: aceito e implementado no escopo abaixo
- Data: 2026-11-15

## Contexto

A CLI já compõe, reconcilia e promove revisões com CAS. Uma instalação central
precisa receber pedidos sem duplicar o motor nem converter um banco de dados em
outra autoridade sobre definições e publicações. Antes de polling e eventos,
validamos a fronteira HTTP, execução persistente e recuperação conservadora.

## Decisão

- Executável separado `git-compose-server`, `net/http` da biblioteca padrão e
  adaptador PostgreSQL com `database/sql`/pgx v5. O Core continua sem HTTP/SQL.
- Um processo reúne API e um worker sequencial. PostgreSQL 17 é a versão suportada
  inicialmente. Um advisory lock de sessão exclusivo por banco impede duas
  instâncias; a conexão é monitorada a cada segundo. Sua perda cancela o servidor
  e processos Git. CAS no remoto continua sendo a proteção final entre instalações.
- Schema v1 embutido, inicializado em transação pelo próprio app sob o lock. Schema
  incompatível impede startup; não há downgrade nem migração por outro processo.
- Configuração separada da instalação: allowlist de repositório/composição/destino,
  timeout de 1–3600s, padrão 300s. O startup verifica acesso Git e correspondência
  dos destinos antes de abrir HTTP. Pedidos repetem a verificação antes de agir.
- API de máquina com um token de operador aleatório de pelo menos 32 caracteres,
  recebido por variável de ambiente. O token acessa todos os escopos configurados;
  a identidade Git é a conta de serviço do processo. Não há autenticação por
  cookies/sessão nem CORS; requests com `Origin` são recusados. HTTP padrão em
  loopback; acesso de rede exige proxy TLS e controle de acesso do operador.
- Inspeção consulta o Git e retorna somente a composição autorizada, suas revisões
  e publicação, com versão atual do controle. Não há projeção SQL de definições.
- Reconciliação e promoção entram numa fila SQL. `Idempotency-Key` identifica o
  pedido (16–100 caracteres válidos para ID); reutilização com payload diferente
  retorna 409. Há no máximo um pedido queued/running por alias de repositório.
  Promoção exige revisão e SHA esperado explícitos; a revisão precisa pertencer
  à composição autorizada. `reconcile` pode promover se a política Git for automática.
- Worker executa os mesmos `composition.Reconcile`/`composition.Promote`, com
  workspace exclusivo por operação e consulta remota nova. Não executa subprocesso
  da CLI nem implementa outra semântica de merge/publicação.
- Estados SQL: queued, running, completed e needs_inspection. Completed descreve
  conclusão do pedido, inclusive checkpoint de conflito; não comprova publicação
  ou sucesso funcional. O resultado detalha estado Git. Nenhuma falha recebe retry
  automático. No restart, queued retoma; running vira needs_inspection, mesmo que
  um push possa ter sido concluído. O operador inspeciona Git antes de novo pedido.
- Shutdown cancela operações, espera o worker e encerra HTTP. Se SQL falhar após
  um push, o estado remoto não é desfeito nem inferido a partir de cache. Readiness
  depende de SQL e do ciclo de vida; falha da conexão de lock encerra o processo.
- Resultados SQL limitados a 8 MiB por reconciliação; paths locais ficam apenas no
  relatório em disco. Sem GC/expiração automática de jobs, relatórios ou revisões.
  Logs não registram headers, DSNs, tokens ou stderr bruto de Git. Operador monitora
  crescimento de banco/disco e capacidade remota; esgotamento falha explicitamente.
- Docker Compose executável com app não root (UID 10001) e PostgreSQL em volumes
  distintos, DB sem porta no host e app exposto somente em loopback. Healthcheck
  consulta `/readyz`; SIGTERM inicia shutdown. Imagem PostgreSQL tem versão/digest
  fixados; imagem de app é construída localmente, sem publicar registry fictício.

## Alternativas e consequências

Chi não é necessário para estes endpoints; filas externas, múltiplas réplicas,
locks distribuídos adicionais e projeções editáveis aumentariam o escopo.
Reexecutar running seria mais conveniente, mas uma resposta perdida após push
não autoriza repetição. O estado needs_inspection exige ação humana explícita.

D-01 fica resolvida para HTTP; D-05/D-08/D-09 ficam resolvidas apenas para este
servidor de máquina, de instância única. Backup precisa abranger dumps SQL,
configuração/segredos por canal protegido e refs/objetos Git; restauração SQL não
publica nem reverte Git. Relatórios/workspaces devem ser preservados quando forem
necessários para resolução. Reinício deve inspecionar pedidos interrompidos antes
de decidir novas operações. Não há SLA, alta disponibilidade ou coleta automática.

## Fora deste incremento

Evolução posterior: o [ADR-0015](0015-central-polling.md) implementa polling central,
reconhecimento de inspeção e migração SQL v1→v2. O [ADR-0016](0016-gitlab-webhooks.md)
implementa webhooks GitLab e schema v3. O [ADR-0017](0017-operational-retention.md)
acrescenta retenção operacional opt-in, capacidade e schema v4. Os limites abaixo descrevem o
incremento original.

Polling central, backoff de jobs, webhooks GitLab, criação/edição de definições por
API, resolução pela web, frontend, usuários com permissões distintas, OIDC, auditoria
por pessoa, rotação de token sem restart e retenção automática. A CLI continua
oferecendo share/resume/watch independentemente do servidor. D-07 e partes futuras
de D-05/D-08/D-09 continuam abertas; a etapa 4 permanece parcial.

## Validação

Testes HTTP cobrem token, Origin, escopos, payload estrito e DB indisponível.
Integração PostgreSQL real cobre idempotência concorrente, exclusão de operações,
lock de instância, schema incompatível e recuperação sem replay de running.
Teste API/worker com Git bare real cobre reconciliação, candidata separada da
publicação, promoção, fontes intactas, resultado idempotente e CAS obsoleto.
O [guia do servidor](../../deployment/server.md) descreve execução e recuperação.

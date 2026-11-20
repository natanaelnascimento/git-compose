# ADR-0015 — Polling central pela fila do servidor

- Status: aceito e implementado no escopo abaixo
- Data: 2026-11-20

## Contexto

O servidor inicial recebe pedidos explícitos. Acompanhar composições centralmente
exige agendamento sem duplicar o Core, competir com pedidos manuais ou repetir um
push de resultado incerto. O contrato inicial de falhas do ADR-0014 permanece
conservador; este incremento permite repetir apenas uma leitura inicial comprovada.

## Decisão

- `polling.enabled: true` habilita acompanhamento dos scopes configurados. Ausente
  ou false mantém apenas a API. Padrões: intervalo 30s, teto de backoff 5m, jitter
  0.2; durações inválidas, intervalo <1s, teto menor que intervalo e jitter fora de
  [0,1) são recusados. A política de promoção continua sendo a definição no Git.
- Cada scope tem um laço sequencial que reutiliza `internal/polling`: enfileira
  `reconcile`, aguarda término e só então espera o próximo intervalo. A fila mantém
  um único pedido ativo por alias de repositório, inclusive entre scopes e API.
  Um pedido manual ativo adia a rodada; não é criada uma fila de rodadas atrasadas.
  O único worker existente executa o Core e relê Git em workspace exclusivo.
- Jobs registram `trigger: api|poll`. Sem alteração, o Core reutiliza a revisão:
  não há nova candidata ou publicação. Jobs, relatórios e workspaces ainda crescem
  a cada rodada; não há GC. Consultas Git entre scopes não são agrupadas.
- Só falha `git_failed`/`timeout` retornada pela leitura inicial do controle, antes
  de entrar no Core e sem contexto cancelado, é retryable em job de polling.
  O job termina como completed com `result.retryable: true`; isso não significa
  sucesso. O próximo pedido é novo, com leitura remota nova. Backoff dobra até o
  teto, jitter subtrai até a fração configurada; uma rodada normal reseta o backoff.
- Falhas posteriores, CAS perdido, resultado de push desconhecido, fonte ausente,
  mudança de escopo e falha de relatório conservam needs_inspection. Qualquer job
  nesse estado sem reconhecimento bloqueia novas admissões automáticas do alias
  inteiro. Conflito preservado (awaiting_resolution) continua sendo completed e
  pode ser acompanhado sem duplicar checkpoints. Resolução permanece na CLI.
- A admissão automática e a conclusão de jobs usam o mesmo lock transacional por
  alias; a restrição única continua protegendo pedidos ativos. Esse lock SQL não
  substitui CAS no Git nem coordena instalações independentes.
- Reconhecimento explícito: operador lista jobs pendentes, inspeciona controle,
  revisões e refs observadas no Git e envia POST `/v1/jobs/{id}/acknowledge` com
  `expected` igual ao SHA atual do controle. A API relê Git, valida scope/destino e
  recusa SHA antigo. Registra `inspectionVersion` sem mudar estado/resultado, sem
  escrever Git e sem repetir o job. Cada pendência precisa de reconhecimento;
  pedidos manuais para reparar o estado continuam disponíveis e não o substituem.
- A confirmação é uma decisão operacional, não prova automática de que uma
  publicação anterior ocorreu. Git pode mudar após a inspeção; a rodada seguinte
  relê tudo e continua sujeita a CAS. Se um scope pendente foi removido da allowlist,
  restaure-o para inspecionar/reconhecer; a remoção não limpa o bloqueio.
- Schema SQL v2 acrescenta trigger e inspection_version. O app migra v1 em uma
  transação sob o lock exclusivo de instância. Não há downgrade; binário anterior
  recusa v2. Faça backup antes da atualização. Running no restart continua virando
  needs_inspection, impedindo que um novo ID de polling contorne a recuperação.
- Reinício descarta temporizadores/backoff em memória e inicia nova tentativa
  quando a fila permite. Queued retoma pela fila; não há replay de running nem
  compensação de intervalos perdidos. SQL indisponível encerra o serviço em vez de
  perder silenciosamente um laço. Shutdown/perda do lock cancela laços e worker.

## Alternativas e consequências

Um `watch` como subprocesso contornaria a fila e duplicaria operação. Agendar por
webhook não cobre eventos perdidos; eventos foram acrescentados posteriormente
no [ADR-0016](0016-gitlab-webhooks.md). Persistir
temporizadores, criar múltiplos workers ou prometer justiça estrita entre scopes
não é necessário para esta instância única; sob carga há atrasos sem SLA.

D-08 resolve somente migração aditiva v1→v2; evolução geral e alta disponibilidade
continuam pendentes. D-09 mantém o token de operador, sem sessão web. Retenção e
automação de capacidade de D-05 continuam abertas.

Retenção e capacidade operacionais foram acrescentadas posteriormente pelo
[ADR-0017](0017-operational-retention.md), com schema v4 e sem expirar idempotência.

## Validação

Testes cobrem configuração opt-in, tratamento de falhas/cancelamento, migração com
job interrompido, admissão concorrente API/poll, bloqueio após restart e listagem de
pendências. PostgreSQL e Git bare reais verificam rodadas sem alteração de refs,
avanço de fonte, modos manual/automático, CAS obsoleto e reconhecimento com versão
atual. O agendador compartilhado já testa backoff, teto, reset e jitter com relógio
controlado. Não valida proteções nem webhooks de um provedor real.

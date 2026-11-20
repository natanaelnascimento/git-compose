# ADR-0016 — Webhooks GitLab como avisos de reconciliação

- Status: aceito e implementado no escopo abaixo
- Data: 2026-11-20

## Contexto

O servidor já reconcilia pela API e por polling. Eventos podem antecipar uma rodada,
mas não substituem o Git como autoridade nem autorizam repetir uma escrita incerta.
Precisamos receber eventos sem criar outro motor, contornar a fila ou confiar nos
SHAs e URLs do payload.

## Decisão

- Configuração opt-in `gitlabWebhooks` no YAML do servidor, por alias: `repository`,
  `projectID` numérico positivo e `tokenEnvironment`. Exige adaptador GitLab no
  catálogo (URL HTTPS e projeto já correlacionados ao remoto) e scope autorizado.
  Segredo aleatório próprio de pelo menos 32 caracteres por projeto, distinto do
  token de operador e do token MR configurado. Valores só no ambiente; reiniciar
  para alterar/rotacionar. Ausência mantém o endpoint desabilitado.
- POST `/hooks/gitlab/{repository}/{composition}` recebe `Push Hook` de branches
  e `Merge Request Hook`. Configure um webhook por scope que se deseja acompanhar.
  A rota não permite criar scopes nem receber destinos/remotos de execução.
- Autenticação `X-Gitlab-Token` comparada em tempo constante. Não usa o bearer de
  operador, não dá acesso a `/v1/`, não aceita Origin, cookies ou CORS. Exposição
  remota exige TLS pelo proxy do operador, que deve encaminhar os headers GitLab
  e limitar tráfego. O segredo autentica o emissor; não é assinatura do corpo.
- Exige JSON até 1 MiB, `X-Gitlab-Event-UUID` em formato UUID, correspondência de
  header e `object_kind` e igualdade de `project.id`, `path_with_namespace` e
  `web_url` com a configuração. Payload não fornece credenciais, URLs de acesso,
  definições, política, evidência de integração ou SHAs de execução.
- Pushes de `git-compose/*` e dos destinos autorizados do alias são ignorados com
  200 para evitar realimentação por escritas próprias. Tags e outros eventos não
  são suportados. Outros pushes válidos podem causar rodada sem alteração.
- ID do job é hash de alias/composição/UUID, independente da ordem de chegada.
  Registra apenas hash do conteúdo/header e `trigger: webhook`, nunca payload cru
  ou segredo. Reentrega idêntica retorna o job existente, mesmo após término,
  reinício ou inspeção pendente; UUID reutilizado com conteúdo diferente retorna
  409. Deduplicação dura enquanto o job existir; não há GC.
- Admissão usa a fila/lock por alias do ADR-0015. Apenas `reconcile` é permitido;
  worker relê controle e SHAs Git e aplica a política canônica com o mesmo Core/CAS.
  Evento novo, atrasado ou fora de ordem pode gerar um job, mas snapshot idêntico
  não gera revisão/publicação duplicada. Modo manual continua sem promover.
- Job novo encontra alias ativo: 503 com Retry-After 5s, sem registrar nem confirmar
  recebimento. Não há inbox paralela nem fila de eventos atrasados. O emissor ou
  operador precisa reenviar; não se presume retry automático do GitLab. Polling
  continua recomendado para cobrir avisos perdidos e mudanças durante jobs ativos.
- `needs_inspection` não reconhecido em qualquer scope do alias bloqueia admissão
  de evento novo com 409. Reentrega antiga não remove o bloqueio. Reinício recupera
  webhook running como needs_inspection, sem replay. Reconhecimento segue a API de
  operador existente, com leitura Git e SHA esperado. Falhas de webhook não recebem
  retry interno; até falha inicial exige inspeção, como pedidos explícitos de API.
- Resposta 202 contém apenas ID e estado, nunca relatórios/refs; confirma admissão,
  não sucesso ou publicação. DB indisponível retorna 503 sem detalhes privados.
- Schema v3 migra v1/v2 transacionalmente sob o lock de instância: amplia trigger e
  acrescenta hash do pedido; preserva jobs e reconhecimentos. Não há downgrade;
  binários anteriores recusam v3. Backup SQL é separado das refs/objetos Git.

## Alternativas e consequências

Uma inbox com fan-out durável poderia absorver bursts sem exigir reentrega, mas
acrescentaria outro ciclo de recuperação/retenção. Rota por scope e recusa explícita
de alias ocupado mantêm este incremento pequeno. Eventos não são garantia de
entrega nem substituem polling. Não há ordenação de eventos por timestamp.

D-09 resolve autenticação de webhook apenas neste contrato de máquina. Sessões
web, acesso multiusuário, rotação sem restart, novos eventos/provedores, inbox,
HA e retenção automática continuam pendentes. CLI e Core não dependem de webhook.

Retenção e capacidade operacionais foram acrescentadas posteriormente pelo
[ADR-0017](0017-operational-retention.md), com schema v4 e sem expirar idempotência.

## Validação

HTTP/configuração: autenticação separada, escopo/projeto, eventos, limites, UUID,
JSON inválido, segredos e realimentação. PostgreSQL 17: migração v2→v3, reentregas
concorrentes, disputa API/poll/webhook, inspeção por alias, restart sem replay e
reconhecimento preservado. Git bare/worker: payload atrasado não muda snapshot,
fonte atualizada gera árvore nova, reentrega não muda refs, MR fora de ordem reutiliza
revisão e política manual/automática permanece canônica. GitLab real, seu proxy e
políticas de reentrega/ACL não são validados por esses testes locais.

# ADR-0010 — Acompanhamento local com rodadas independentes

- Status: aceito e implementado no segundo incremento da etapa 3
- Data: 2026-11-15
- Resolve parcialmente: D-07; complementa os ADRs 0005 e 0009

**Evolução:** o [ADR-0011](0011-automatic-publication.md) acrescenta promoção automática opt-in à reconciliação. O contrato original abaixo descreve o escopo entregue antes dessa política.

**Evolução MR:** o [ADR-0012](0012-merge-request-evidence.md) acrescenta evidências opcionais de integração; mantém bloqueio por fonte ausente e remoção explícita. As menções a MR futuro abaixo registram o escopo original deste ADR.

**Evolução de remoção:** o [ADR-0013](0013-integrated-source-removal.md) permite remoção opt-in de fontes integradas e `sources: []`. Menções ao bloqueio obrigatório e remoção futura abaixo registram o contrato anterior.

## Contexto

A rodada finita já deduplica snapshots e preserva candidatas com CAS. Acompanhá-las localmente exige agendamento, limites de espera e cancelamento, sem criar uma segunda autoridade nem repetir uma escrita com estado antigo.

## Decisão

Adicionar `watch` para uma composição compartilhada, em primeiro plano, sem daemon ou servidor. A primeira rodada começa imediatamente. Rodadas são sequenciais, com a próxima espera iniciando após a conclusão da anterior. Cada uma usa o mesmo caso de uso `Reconcile`, relê o controle remoto e cria workspace exclusivo. O timeout padrão de `5m` passa a valer por rodada; `reconcile` mantém seu contrato finito.

Configurar o agendamento por flags, sem alterar YAML v1: `--interval 30s` (mínimo `1s`), `--max-backoff 5m` (maior ou igual ao intervalo) e `--jitter 0.2` (fração finita de zero inclusive a um exclusive). Após sucesso, conflito ou ausência de base/fonte/definição, esperar o intervalo normal. Falhas `git_failed`, `timeout` ou `snapshot_changed` dobram a espera a partir do intervalo, até o teto; a primeira falha espera `min(2 × intervalo, teto)`. Uma rodada sem essas falhas reinicia o backoff.

Aplicar jitter subtraindo uma fração aleatória uniforme entre zero e `jitter` da espera calculada. Assim, o padrão produz esperas entre 80% e 100% do intervalo/backoff; o teto nunca é ultrapassado. `--jitter 0` desativa essa variação. A espera usa timer cancelável; não há ticker acumulando rodadas atrasadas. Durações grandes saturam no teto sem overflow. O pacote de agendamento não conhece Git, CLI, HTTP ou banco e não mantém controle canônico.

Conflitos e ausência continuam sendo observados para detectar uma resolução compartilhada ou edição humana posterior. Nenhuma fonte é removida e nenhuma revisão é promovida. Um resultado de CAS perdido (`concurrent_update`, que também pode indicar proteção/permissão), push desconhecido (`outcome_unknown`), metadados incompatíveis, erro de gravação de relatório ou outra falha não listada encerra o acompanhamento. Inspecionar e iniciar novamente é ação explícita. Backoff inicia uma nova rodada de leitura; nunca repete o push de uma rodada anterior.

Carregar catálogo, remoto e diretório de estado uma vez no início. Mudanças na configuração local exigem reinício; definições compartilhadas são relidas a cada rodada. `SIGINT`/`SIGTERM` cancelam execução/espera e retornam 130 quando o resultado é conhecido. Push interrompido pode retornar 3 por resultado desconhecido, conforme o ADR-0007. Falha de saída encerra com 3, inclusive após uma preservação remota bem-sucedida.

Em texto, mostrar relatório e número/saída da rodada com próxima espera ou encerramento. `--format json` emite JSON Lines: um objeto por rodada com `round`, `exitCode`, `nextDelay` quando agendada, `report` quando disponível e `failure` quando houver erro. Saídas 1 e 4 em eventos não encerram o processo nos casos de conflito e ausência. A próxima espera informada pode ser interrompida por sinal. Relatórios locais seguem v1; eventos não são persistidos no controle remoto. Erros anteriores à leitura do controle têm evento sem relatório de candidata. Uma saída JSON interrompida não é evidência de que o push falhou.

## Consequências e limites

Reiniciar o processo não exige um cursor local: o Git remoto permite reutilizar revisões existentes. Não há cache compartilhado de objetos, agrupamento de composições, coleta automática, MR, webhook ou promoção automática. Cada rodada conserva workspace/relatório; execução prolongada consome disco mesmo sem candidatas novas. O operador deve monitorar capacidade e encerrar o acompanhamento antes de qualquer limpeza manual. Não adicionar GC silenciosamente.

Os padrões são conservadores e configuráveis; não representam medição de capacidade de um provedor. Consultas e recuperação de controle/tags ainda fazem I/O mesmo sem mudanças; não se promete um modo incremental sem transferência. `git_failed` não distingue rede de permissões/espaço: pode continuar com backoff até intervenção. Erros de contrato ou escrita compartilhada exigem inspeção, sem retry automático. Testes bare locais validam invariantes, não ACLs ou proteções de um provedor real.

O runner de CI continua usando `reconcile` finito. Políticas automáticas de publicação/exclusão, evidências MR e servidor continuam pendentes; a etapa 3 não está integralmente concluída.

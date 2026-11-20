# ADR-0017 — Retenção operacional e limites de capacidade

- Status: aceito e implementado no quarto incremento da etapa 4
- Data: 2026-11-20
- Resolve: compactação e capacidade operacionais de D-05; complementa os ADRs 0014–0016

## Contexto

Polling gera jobs, relatórios e clones mesmo quando não muda nenhuma ref. Excluir
jobs eliminaria chaves de idempotência e hashes de eventos, permitindo reexecutar
pedidos antigos. Limpar workspaces sem correlação poderia descartar uma resolução
pendente, trabalho da CLI ou evidência de uma publicação incerta.

## Decisão

- `retention.enabled: true` habilita um coletor no processo do servidor. Ausente ou
  false mantém resultados e execuções. Padrões: `keepFor: 168h`, `interval: 1h`,
  `batchSize: 100`. Mínimos: idade 1h, intervalo 1m, lote 1–1000. Coleta inicial no
  startup e depois periódica, com contexto de 30s por passagem e cancelamento no
  shutdown. Remoção de filesystem em andamento termina antes do shutdown; o contexto
  limita SQL e não é um prazo rígido para chamadas de filesystem. Um lote cobre no máximo esse número de jobs, na ordem dos scopes.
- São elegíveis somente jobs `completed`, ação `reconcile`, com resultado `ready`
  e `preserved: true`, anteriores ao corte por `updated_at`, nos scopes autorizados.
  Não coletar queued/running, conflitos, falhas (mesmo reconhecidas), fontes ausentes,
  promoções explícitas nem scopes removidos. Jobs anteriores também podem ter o
  resultado compactado, mas seus diretórios sem marcador de servidor são mantidos.
- Cada execução nova registra marcador local com o ID do job. Limpeza exige ID de
  execução hexadecimal de 32 caracteres, estado gerenciado e marcador coincidente.
  Abertura confinada por `os.Root` impede escapar do estado; symlinks de diretórios
  gerenciados são recusados. Symlinks do conteúdo de uma aplicação são removidos
  como links, nunca percorridos. Não varrer diretórios órfãos por idade/nome.
- Remover primeiro o diretório associado (clone e report.json), mantendo o marcador
  até o fim da remoção dos demais arquivos; só depois compactar o resultado SQL.
  Remoção já concluída é idempotente. Interrupção antes do commit deixa o job
  elegível para nova passagem, sem nova execução Git. Uma interrupção entre remover
  o marcador e o diretório pode deixar um diretório vazio, conservado por cautela.
- Compactação substitui snapshot e etapas por resumo com estado, IDs da execução e
  revisão, versão do controle, commit/tree e horários. Mantém todo o bloco
  `reconciliation`, inclusive evidências de remoção de fontes e promoção automática
  que não fazem parte dos metadados canônicos. Define `resultCompacted: true` na API.
  O resultado completo da composição continua recuperável pela revisão Git.
- Nunca excluir linhas de jobs, IDs, hashes de webhook, payload de admissão ou
  reconhecimentos. Reentrega continua retornando o mesmo job, agora resumido;
  payload incompatível continua recusado. Não há expiração da idempotência.
- Nenhuma operação do coletor lê ou escreve refs remotas. Publicação, candidata e
  todos os checkpoints/revisões preservados no Git permanecem intactos. A CLI não
  usa este coletor. Inspeção HTTP remove seu próprio workspace temporário ao terminar,
  inclusive quando retenção está desabilitada; nunca serve esse diretório ao cliente.
- `capacity.maxStateBytes` e `capacity.maxResultBytes` são limites opt-in, em bytes;
  zero desabilita cada limite. O primeiro soma arquivos regulares do stateDirectory,
  sem seguir links, incluindo execuções de CLI que compartilhem esse diretório.
  O segundo soma bytes da representação textual JSONB dos resultados SQL.
- Ao atingir um limite, recusar novos pedidos com HTTP 503 `capacity_exceeded` e
  pausar claims do worker. Polling espera outra rodada; webhook não confirma evento
  novo. Jobs queued ficam na fila e retomam quando houver capacidade. Uma chave já
  conhecida é consultável/reentregável mesmo nessa situação. Inspeção, consulta de
  jobs e reconhecimento continuam disponíveis; a retenção continua podendo liberar
  espaço. SQL indisponível continua sendo erro de banco, sem inventar sucesso.
- São limiares de admissão, não quotas: operação já iniciada pode excedê-los e não
  é cancelada só por isso. Não medir blocos físicos, índices, WAL, arquivos externos
  ou capacidade remota. Linhas resumidas e evidências ainda crescem; não prometer
  disco ilimitado nem limite físico absoluto. Operador monitora filesystem e DB.
- Schema v4 acrescenta `result_compacted` e índice de seleção, migrando v1–v3 na
  transação de startup sob lock exclusivo. Não há downgrade; backup antes de migrar.
  Falha de coleta encerra o servidor com diagnóstico sem paths/segredos; não seguir
  limpando após falha de ownership, SQL ou filesystem. Retomada não repete jobs Git.

## Alternativas e limites

Expirar jobs exigiria um contrato de janela de replay e tombstones separados.
Preservar as linhas evita esse segundo ciclo de recuperação. Apagar revisões Git
exige outro ADR para referências em uso, retenção durável e coordenação; não faz
parte desta mudança. Também ficam fora: limpar falhas/conflitos após resolução,
backups automáticos, compactação física SQL, coleta de workspaces legados/órfãos e
quota rígida. Limites não substituem alertas ou backup independente de SQL e Git.

## Validação

PostgreSQL 17 e Git bare reais verificam schema v3→v4, manutenção das migrações
anteriores, compactação com candidata/publicação preservadas, falhas reconhecidas,
conflitos e jobs ativos protegidos, chaves/webhooks após compactação e restart,
limites de capacidade e retomada. Testes locais verificam ownership, symlinks,
repetição de limpeza, idade/lote, cancelamento, configurações e resposta HTTP 503.
Não valida proteções de um provedor GitLab real nem capacidade física de produção.

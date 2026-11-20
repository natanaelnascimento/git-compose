# ADR-0018 — Backup offline e restauração sob inspeção

- Status: aceito e implementado no quinto incremento da etapa 4
- Data: 2026-11-20
- Resolve: backup/restauração operacional de D-05 e parte da recuperação de D-08

## Contexto

Retenção não permite recuperar um banco perdido. Um backup SQL antigo pode conter
jobs queued/running que já escreveram Git depois do corte. Restaurar e iniciar o
worker normalmente poderia repetir essas operações. SQL, arquivos e Git remoto
não participam de uma transação distribuída.

## Decisão

- O binário do servidor oferece `--backup DIRETORIO`, `--verify-backup DIRETORIO`
  e `--restore DIRETORIO`, mutuamente exclusivos. São operações offline; não há
  endpoint de backup, agendamento ou credenciais novas. CLI local segue independente.
- Backup e restore adquirem o mesmo advisory lock de instância do servidor, sem
  executar recuperação ou migração na origem. O operador para também as CLIs que
  compartilham o estado. Outros clientes Git podem continuar trabalhando: cada
  bundle registra uma observação, sem prometer corte global entre sistemas/remotos.
- Formato de backup v1: manifesto limitado a 1 MiB, exportação lógica JSON Lines de
  **todos** os jobs, estado local completo, YAMLs gerados sem segredos resolvidos e
  um bundle por alias autorizado. É um formato do aplicativo, não um `pg_dump`.
  Não inclui roles, grants, extensões, outras tabelas, WAL ou recuperação PITR.
- Exportar jobs numa transação read-only repeatable-read. Preservar resultados,
  compactação, horários, hashes de webhook, origem, chaves e reconhecimentos.
  Aceitar origem schema v4/v5 e recusar versões desconhecidas. Revisões coletadas
  antes da captura não são reconstruídas a partir de um backup anterior.
- Bundles contêm controle canônico, todas as revisões nele registradas e destinos
  gerenciados observados, com objetos alcançáveis. Captura valida as pontas antes e
  depois do fetch; corrida ou revisão ausente/adulterada falha sem manifesto final.
  Não é backup integral do repositório: branches/tags alheias, LFS e objetos não
  alcançáveis exigem backup próprio do provedor. Bundle não concede permissão de push.
- SHA-256 cobre caminhos, tipos, permissões e conteúdo do payload. Verificação
  confere esse digest e importa os bundles em repositórios temporários, sem remoto
  original. Checksum detecta corrupção, não autentica um backup malicioso; aceitar
  apenas cópias confiáveis, protegidas e verificadas após transporte.
- Diretórios novos privados e arquivos privados; sem sobrescrita. Backup e estado
  não podem conter um ao outro. `os.Root` confina cópias; symlinks das aplicações
  são preservados como links, sem ler seus destinos. Arquivos especiais falham.
  O operador não altera origem/destino enquanto os comandos estiverem executando.
- Restauração exige schema SQL vazio e caminho de estado inexistente. Recria
  schema atual com SQL do binário; importa somente dados, sem executar SQL/scripts
  do backup. Catálogo de destino precisa ter os mesmos scopes e remotos do manifesto;
  banco, bind, estado e referências de segredos são fornecidos pela configuração
  atual. YAMLs arquivados são material de recuperação, nunca executados automaticamente.
- Schema v5 acrescenta `git_compose_recovery`. Após restore, cada scope configurado,
  scope histórico dos jobs e barreira anterior recebe um bloqueio durável vazio.
  Novas admissões API/poll/webhook e claims do alias ficam bloqueados até reconhecer
  todas as composições desse alias. Reentregas conhecidas e consultas permanecem
  disponíveis. Jobs queued/running restaurados viram needs_inspection e **nunca**
  retornam automaticamente à fila, mesmo depois do reconhecimento.
- GET `.../compositions/{id}/recovery` consulta a barreira do scope; POST
  `.../compositions/{id}/recovery/acknowledge` exige `expected` igual ao SHA de
  controle consultado no Git atual. Não altera refs, resultados ou jobs anteriores.
  Pendências normais dos jobs continuam com reconhecimento próprio. Um scope antigo
  fora da allowlist precisa ser reintroduzido para reconhecer sua barreira.
- Um marcador `.restore-incomplete` precede a cópia do estado e só sai após confirmar
  o commit SQL. Startup recusa esse marcador. Falha/queda pode deixar arquivos ou SQL
  parciais; não tentar sobrepor nem remover o marcador às cegas. Inspecionar e
  conservar os destinos para diagnóstico; repetir com novos destinos vazios.
- Restore nunca escreve Git nem exige que suas pontas coincidam com o backup.
  Startup e reconhecimento consultam o remoto atual; publicações posteriores ao
  corte permanecem. Recuperar o próprio remoto a partir de bundle é decisão manual
  separada, com proteções e CAS, nunca `push --mirror` automático.

## Limites e alternativas

Não há snapshot atômico de SQL/filesystem/Git, criptografia, assinatura, compressão,
armazenamento externo, expiração, agendamento, fsync coordenado ou PITR. Os backups
contêm código e evidências potencialmente sensíveis; proteger armazenamento e
segredos separadamente. `pg_dump`/backups físicos continuam opções independentes
para recuperação completa do PostgreSQL, sem contornar as regras de inspeção.

Identidades criadas **depois** do corte não existem no backup. Reconhecer a barreira
significa que o operador reconciliou esse intervalo com o Git e os emissores.
Suspenda tráfego/reentregas antigas até essa decisão; o produto não promete
idempotência de pedidos que não conseguiu recuperar. Restaurar diretamente um dump
SQL por fora do comando não instala automaticamente essas barreiras.

## Validação

Testes com PostgreSQL 17 e Git bare verificam restauração em destinos novos,
bundles independentes do remoto, refs/árvores preservadas, identidades API/webhook,
compactação, jobs antigos sem replay, barreira após restart, reconhecimento com
SHA atual e recusa de backup ativo/sobrescrita/corrupção. Testes locais cobrem
links sem travessia, cancelamento e startup recusando restauração incompleta.

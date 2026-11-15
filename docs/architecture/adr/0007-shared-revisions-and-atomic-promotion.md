# ADR-0007 — Coordenação, revisões e promoção no mesmo remoto

- Status: aceito e implementado na etapa 2
- Data: 2026-11-05
- Resolve: D-02, D-03 e D-06; retenção conservadora de D-05

**Evolução:** o [ADR-0011](0011-automatic-publication.md) amplia `mode` com `automatic` e usa este mesmo protocolo de promoção na reconciliação. O contrato original abaixo registra o escopo manual da etapa 2.

**Evolução de remoção:** o [ADR-0013](0013-integrated-source-removal.md) permite remoção opt-in de fontes integradas e `sources: []`. Menções ao bloqueio obrigatório e remoção futura abaixo registram o contrato anterior.

## Contexto

A CLI local já compõe snapshots. Compartilhar exige uma autoridade para definições, revisões e propriedade de destinos, além de impedir que uma candidata de definição antiga vença apenas por conhecer a ponta da branch de publicação. Um lock local não coordena instalações independentes.

## Decisão

Usar o mesmo remoto de código. `refs/heads/git-compose/control` aponta para um commit contendo `state.json`, contrato JSON v1, com identidade compartilhada do repositório, definições, revisões e publicações. Cada alteração cria um commit cujo pai é a versão anterior do controle. Não há banco, cache compartilhado nem remoto de coordenação separado nesta entrega.

A primeira criação gera `repositoryId` global aleatório, persistido no controle. Aliases locais selecionam o transporte e não determinam essa identidade. Definições compartilhadas substituem o alias pelo ID canônico e recebem uma versão aleatória por edição, inclusive se o conteúdo for repetido. Snapshot registra essa versão e o digest da definição. A pré-condição de edição é o **SHA do controle**, fornecido em `--expected`; criação usa `absent`.

A identidade global de uma composição é o par `repositoryId`/`id`; nomes iguais em repositórios diferentes não colidem. IDs de execução/revisão são aleatórios de 128 bits. Uma branch preexistente no namespace de controle só é reconhecida se contiver estado v1 válido; conteúdo de uma branch comum é recusado, sem sobrescrita.

`share` lê a definição YAML v1 e recebe `--target`. O registro compartilhado inclui definição, versão, destino e `mode: manual`. Destino de uma composição existente não pode mudar nesta etapa. Base/fontes não podem ser destinos de qualquer definição; destinos são exclusivos e o namespace de branches `git-compose`/`git-compose/*` é reservado. Esses limites valem também em futuras adaptações do Core.

`prepare` lê a definição canônica e compõe em repositório exclusivo. Sucesso ou conflito pode ser preservado, sempre antes da promoção. `refs/tags/git-compose/revisions/<run-id>` é uma tag leve única, apontando para um commit de metadados com `revision.json`. Seus pais ancoram base, fontes, resultados das etapas e resoluções; os objetos continuam alcançáveis mesmo quando fontes desaparecem. Os metadados incluem a definição completa, seu snapshot e contexto Git. Caminhos de instalação são removidos da cópia compartilhada.

Preservação cria a tag e avança o controle no **mesmo push atômico**, exigindo ausência da tag e SHA esperado do controle. IDs não são reutilizados para conteúdo diferente. Revisões antigas e checkpoints não são reescritos. Um relatório local sozinho continua sem representar revisão compartilhada.

## Promoção e propriedade

`promote` recebe uma revisão preservada pronta e o SHA esperado do controle. O Core exige que sua versão de definição continue atual. O adaptador recupera a tag, confere seu SHA exato e compara os metadados com o registro canônico.

Na primeira publicação, destino deve estar ausente e sem registro de outro proprietário. Um nome começando com `compose/` não autoriza adoção. O push cria o destino e registra o vínculo repositório/composição/destino no controle atomicamente. Atualizações posteriores exigem a ponta da publicação anterior registrada, mesmo quando a nova composição é non-fast-forward. Divergência exige reconciliação humana; adoção e reparo automático não estão disponíveis.

Todas as escritas usam refspecs explícitas e `--force-with-lease=<ref>:<sha-esperado>`; criação usa expectativa vazia. Promoção avança **controle e destino** com `--atomic`. O novo commit do controle registra revisão e ID da operação. Uma edição concorrente da definição ou outra publicação invalida esse CAS, inclusive se acontecer depois da validação local. Até operações de composições diferentes serializam pelo controle; é o custo escolhido pela simplicidade.

Git pode omitir atualizações de refs que já apontam para o SHA desejado. Portanto, promoção de resultado idêntico ao publicado retorna `same_result`, sem avançar metadados ou declarar outra revisão publicada. Isso evita apresentar uma atualização sem efeito como proteção transacional de leitura.

Remoto sem push atômico é recusado. Não há fallback para escritas sequenciais. Proteções ou permissões recusando non-fast-forward interrompem a promoção, preservando a candidata e a publicação anterior. Resposta de push perdida exige consulta de todas as refs envolvidas: correspondência exata confirma sucesso; divergência ou indisponibilidade exige `inspect`, sem repetição cega. Cancelamento durante push pode ter resultado remoto desconhecido.

## Retenção e operação

Não há exclusão de revisões, GC de estado ou expiração automática. Publicação, candidata e checkpoint permanecem alcançáveis por tags. Estado e metadados têm limite de 8 MiB cada; ao excedê-lo, a operação falha antes do push, sem remover histórico. Workspaces locais continuam com retenção explícita; os comandos compartilhados os conservam. Compactação e políticas de capacidade maiores permanecem em D-05.

Tags Git são mutáveis por outros clientes. A aplicação não as move; proteção contra alteração/exclusão depende das ACLs e regras do remoto. Não há garantia de imutabilidade absoluta contra administradores. Deve-se proteger o controle e as tags de revisão e permitir somente aos operadores autorizados a substituição dos destinos gerenciados. O protocolo foi testado com remotos bare; configuração específica de GitHub/GitLab precisa de validação no provedor.

Commits de metadados usam `[skip ci]` como indicação, sem prometer comportamento universal do provedor. Pipelines existentes devem excluir o controle e as tags `git-compose/revisions/*`. A aplicação não dispara builds/deploys e não acompanha essas refs automaticamente nesta etapa. Quem pode escrever diretamente no controle participa da autoridade Git; IDs e JSON não substituem autenticação ou ACLs.

## Alternativas e limites

Controle separado permitiria ACLs distintas, mas exigiria coordenação e preservação entre remotos. Uma branch por composição reduziria contenção, mas precisaria de registro global adicional para propriedade de destinos. Push sem atomicidade exigiria outro protocolo de intenções e recuperação; não foi implementado.

Promoção é sempre manual e seleciona o snapshot preservado, sem atualizar suas fontes. Reconciliação automática de branches alteradas/ausentes, polling e deduplicação são etapa 3. Retomada de resolução revalida as entradas conforme o [ADR-0008](0008-checkpoint-resolution.md). Nenhuma dessas operações exige servidor, PostgreSQL ou API de provedor.

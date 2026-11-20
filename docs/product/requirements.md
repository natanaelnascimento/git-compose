# Requisitos e critérios de aceite

**Status:** etapa 1 implementada para R-01, R-02, R-03, R-06 a R-09 e R-23, e partes locais de R-31/R-32. Etapa 2 implementa R-04, R-10, R-11 e R-15 a R-21 no escopo manual; R-05 tem destino/modo manual explícitos e R-22 mantém todas as revisões sem coletor. O primeiro incremento da etapa 3 implementa reconciliação finita: R-12 a R-14 por evidência Git e bloqueio conservador, deduplicação de R-24 e execução finita de R-26 sem promoção automática. O segundo incremento acrescenta `watch` local com intervalo/backoff/jitter de R-24, rodadas isoladas e releitura do controle remoto. O terceiro incremento implementa R-18 automático por adesão explícita no controle, preservação prévia, reconsulta de SHAs e bloqueio de divergência contra a publicação, conforme o [ADR-0011](../architecture/adr/0011-automatic-publication.md). O quarto incremento enriquece R-13 com evidência MR opcional e correlacionada de GitLab, antecipando a parte de leitura de R-29, conforme o [ADR-0012](../architecture/adr/0012-merge-request-evidence.md). O quinto incremento implementa remoção opt-in de fontes ausentes integradas com nova definição/candidata atômicas e composição apenas da base, conforme o [ADR-0013](../architecture/adr/0013-integrated-source-removal.md). O primeiro incremento da etapa 4 implementa R-27 e a parte API/worker/DB de R-28, com autenticação de operador, allowlist e recuperação sem replay conforme o [ADR-0014](../architecture/adr/0014-optional-server.md). O segundo incremento da etapa 4 acrescenta polling central opt-in de R-24 pela mesma fila e bloqueio durável para inspeção conforme o [ADR-0015](../architecture/adr/0015-central-polling.md). O terceiro incremento da etapa 4 implementa webhooks GitLab opcionais de R-25/R-29, com autenticação própria, deduplicação durável e reconciliação pela fila conforme o [ADR-0016](../architecture/adr/0016-gitlab-webhooks.md). O quarto incremento da etapa 4 acrescenta retenção operacional opt-in e limites de capacidade de R-22/R-31 conforme o [ADR-0017](../architecture/adr/0017-operational-retention.md), sem coleta de revisões Git nem expiração de chaves. O quinto incremento da etapa 4 acrescenta backup/restauração offline verificável de dados operacionais, estado local e bundles Git, com inspeção obrigatória e sem replay de jobs restaurados, conforme o [ADR-0018](../architecture/adr/0018-operational-backup-restore.md). O primeiro incremento da etapa 5 implementa R-30 para inspeção/promoção e completa a distribuição dos assets de R-28, com sessão de operador e origem/CSRF conforme o [ADR-0019](../architecture/adr/0019-operator-web-interface.md). Edição, resolução web e acesso multiusuário permanecem futuros. A coluna de etapa indica quando a capacidade é exigida; não significa que todo o produto esteja pronto. Consulte o [roadmap](roadmap.md), o [primeiro incremento](../development/first-increment.md), o [contrato de colaboração e limites](../deployment/collaboration.md) e a [reconciliação local](../deployment/reconciliation.md). Proteções específicas de provedores ainda exigem testes de contrato externos.

## Catálogo e definições

| ID | Requisito | Critério de aceite | Etapa |
| --- | --- | --- | --- |
| R-01 | Catálogo com vários repositórios por instalação | Duas composições de repositórios distintos coexistem; cada execução usa apenas o remoto referenciado em sua definição | 1 |
| R-02 | Uma composição contém uma base e fontes ordenadas de um único repositório | Base ausente, fonte duplicada, base repetida nas fontes, ref inválida ou referência a outro repositório geram erro antes do merge | 1 |
| R-03 | Definições usam nomes de branches; execução usa SHAs capturados | Relatório registra base e cada fonte com nome, SHA e posição; merge nunca consulta novamente o nome móvel como entrada | 1 |
| R-04 | Intenção compartilhada versionada no Git | Duas instalações leem a mesma versão; edição baseada em versão antiga é rejeitada ou reapresentada para reconciliação explícita | 2 |
| R-05 | Políticas de atualização, exclusão e publicação são explícitas | A definição distingue preparar candidata, promover e tratar fonte ausente; um valor inválido não ativa um comportamento automático | 2–3 |

## Execução, histórico e conflitos

| ID | Requisito | Critério de aceite | Etapa |
| --- | --- | --- | --- |
| R-06 | Reconstruir cada candidata desde a base capturada | Atualizar uma fonte não reaproveita o resultado publicado como base; pais dos merges demonstram a ordem declarada | 1 |
| R-07 | Merge convencional `--no-ff`, sem mudar fontes | No caso fast-forward, é criado merge commit; no caso já integrado, registrar etapa sem mudanças. SHAs das fontes permanecem iguais | 1 |
| R-08 | Isolar execuções e checkout do usuário | Execuções concorrentes usam diretórios e refs temporárias distintos; arquivos, índice e branch corrente do usuário permanecem intactos | 1 |
| R-09 | Parar na primeira falha ou conflito | Relatório aponta fonte, posição, último commit válido e caminhos conflitantes; não aplica fontes posteriores nem publica resultado | 1 |
| R-10 | Retomar resolução em branch temporária | Branch parte do último resultado válido; merge tem como pais esse resultado e o SHA da fonte conflitante, sem histórico extra. Resolução validada retoma a próxima fonte | 2 |
| R-11 | Invalidar resolução incompatível | Mudança de base, fontes, ordem ou versão da definição não permite reutilizar silenciosamente uma resolução do snapshot anterior | 2 |
| R-12 | Detectar alterações e divergência de histórico | SHA diferente gera nova candidata; se o SHA anterior não é ancestral do atual, classificar divergência/reescrita sem afirmar a causa. Objeto indisponível produz estado inconclusivo | 3 |
| R-13 | Diferenciar ausência de integração | Exclusão aciona checagem de ancestralidade contra a base e, quando disponíveis, metadados confiáveis de MR; ausência de prova não vira integração presumida | 3 |
| R-14 | Preservar a última revisão e sinalizar exclusão | Sem política explícita e evidência suficiente, fonte ausente não é removida; candidata fica bloqueada/aguardando decisão, publicação atual permanece | 3 |

## Revisões, promoção e colaboração

| ID | Requisito | Critério de aceite | Etapa |
| --- | --- | --- | --- |
| R-15 | Revisão rastreável e durável | Snapshot registra versão da definição, SHAs da base/fontes, ordem, resultado, tree SHA e resoluções. Objetos continuam recuperáveis após exclusão das fontes e limpeza local | 2 |
| R-16 | Candidata distinta de publicação | Nova candidata, conflito ou falha não modifica a branch estável antes da promoção; metadados distinguem preparada, preservada e publicada | 2 |
| R-17 | Destino configurável e gerenciado | `compose/hml-01/financeiro` é um exemplo válido; branch preexistente sem prova de gestão é recusada, mesmo com prefixo permitido | 2 |
| R-18 | Publicação manual ou automática configurável | Manual aguarda ação; automática só promove candidata válida, elegível, preservada e sem bloqueio. Padrão implementado: manual; adesão explícita via `share --mode automatic` | 2–3 |
| R-19 | Proteção otimista em toda escrita compartilhada | Dois clientes partem da mesma ref esperada: no máximo um vence. O perdedor reconcilia sem sobrescrever; criação exige ref ausente | 2 |
| R-20 | Substituição non-fast-forward controlada | Branch de resultado reconstruído pode divergir da anterior; usar lease com ref e SHA esperado explícitos. Proteção remota recusando a operação gera erro acionável | 2 |
| R-21 | Recuperação após falha parcial | Falha entre preservar e promover deixa revisão recuperável e não publicada; falha de resposta após push consulta o remoto antes de repetir | 2 |
| R-22 | Retenção preserva referências em uso | Revisão publicada, candidata ativa e resolução pendente não são removidas pelo coletor; retenção operacional do servidor compacta apenas resultados completed/ready/preserved e mantém checkpoints, falhas e todas as revisões Git; limites de capacidade pausam admissões/worker | 2–4 |

## Modos de execução e qualidade

| ID | Requisito | Critério de aceite | Etapa |
| --- | --- | --- | --- |
| R-23 | CLI local independente | Compõe usando Git e configuração local sem servidor, PostgreSQL, frontend ou Docker | 1 |
| R-24 | Polling como reconciliação básica | Intervalo configurável, jitter/backoff e consulta de refs exatas; fetch só quando faltarem objetos/atualização necessária. Sem alteração de SHAs e definição, não gerar candidata duplicada | 3 |
| R-25 | Webhooks opcionais e idempotentes | Servidor trata evento como aviso para reconciliar, não como autoridade de SHAs. Evento repetido/fora de ordem não repete publicação; localhost funciona sem webhook/túnel | 4 |
| R-26 | Runner sem servidor próprio | Execução finita lê definição, reconcilia e termina; usa o mesmo Core e CAS, sem contornar propriedade da branch ou controles de acesso | 3 |
| R-27 | Servidor opcional | API/workers Go e PostgreSQL não alteram a semântica local; banco indisponível impede operações dependentes dele sem inventar estado canônico | 4 |
| R-28 | Distribuição por Docker Compose | Dois containers: app com frontend/API/workers e DB. Dados persistem; startup e migrações definidos; sistemas homologados não precisam de Docker | 4–5 |
| R-29 | Integração opcional GitLab Self-Managed | Git funciona sem token de API; com integração, enriquecer MR e eventos sem dependência do provedor no Core. Leitura MR implementada na etapa 3; avisos Push/MR implementados na etapa 4 | 3–4 |
| R-30 | Interface web orientada a decisões | Exibir composição, ordem, revisão publicada, candidata, conflito e promoção; estado vazio, erro, offline e concorrência têm ações claras e acesso por teclado | 5 |
| R-31 | Segurança operacional | Ref inválida, opção injetada, segredo em URL e caminho fora do workspace são recusados/redigidos; hooks e scripts dos repositórios não executam durante composição | 1–4 |
| R-32 | Reprodutibilidade com limites claros | Relatório registra Git/estratégia e metadados relevantes. Testes de árvore usam ambiente controlado; não exigir mesmo commit SHA quando identidade/data mudam | 1–2 |

## Política para fontes excluídas

O padrão conservador implementado é preservar o snapshot e bloquear promoção automática diante de fonte ausente. A política canônica `remove-integrated`, registrada por `share --missing-source`, exige integração comprovada de todos os SHAs preservados da versão/digest vigentes e produz uma **nova versão da definição e nova candidata/checkpoint em um único CAS**. Sem snapshot vigente ou com evidência insuficiente, bloqueia toda a retirada. `sources: []` explícito permite acompanhar só a base após retirar a última fonte. A remoção manual continua disponível por `share`. Nunca editar retroativamente a revisão preservada. Squash/rebase de MR pode impedir a prova por ancestralidade; metadados devem ser correlacionados ao repositório, base e snapshot, e insuficiência mantém o estado inconclusivo.

## Fora de escopo

O motor não executa testes de negócio das aplicações, builds, deploys, scripts de hooks nem provisionamento de ambiente. Os testes citados aqui verificam o próprio Git Compose. Bundles/release multi-repositório e reutilização com `git rerere` dependem de incrementos futuros.

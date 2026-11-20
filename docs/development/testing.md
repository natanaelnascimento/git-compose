# Estratégia de testes

**Estado atual:** testes Go de domínio, configuração, workspace, relatórios, CLI, polling e integração Git implementados para as etapas 1 e 2 e para a reconciliação finita/contínua local da etapa 3. Incluem coordenação, revisões, resolução, CAS e deduplicação. O primeiro incremento do servidor acrescenta testes HTTP e integração opt-in com PostgreSQL real. A matriz abaixo também registra os cenários das etapas futuras. Os testes verificam o Git Compose, não os builds ou testes de negócio dos sistemas compostos.

## Abordagem

Testes de domínio verificam validação, ordem, estados e elegibilidade sem HTTP, banco ou provedor. Testes de integração usam Git real, repositórios bare temporários e clones independentes. Simular processos pode ajudar a produzir falhas de I/O/cancelamento, mas não substitui validar ancestralidade, pais, árvores e comportamento de refs com Git.

Fixtures são criadas pelo teste em diretórios temporários, com identidade, datas e configuração controladas. Evitar depender de branch padrão global, locale, hooks, assinatura de commits, helpers, merge drivers ou filtros externos da máquina. Não gravar tokens em fixtures, não consultar serviços reais e não executar scripts dos projetos de teste.

## Matriz mínima

| Caso | Resultado observável | Etapa / requisitos |
| --- | --- | --- |
| Base e duas fontes independentes | Árvore contém as duas mudanças; pais dos merges seguem a ordem, fontes intocadas | 1 / R-03, R-06, R-07 |
| Fonte fast-forward e fonte ancestral | Primeira cria merge `--no-ff`; segunda registra sem mudança | 1 / R-07 |
| Ordem invertida | Etapas e pais mudam conforme definição; não ordenar fontes por nome/SHA | 1 / R-02, R-06 |
| Atualização de fonte/base e remoção de fonte da definição | Reconstrução parte da nova base; mudança removida não fica por reuso da publicação | 1–2 / R-06, R-16 |
| Conflito na segunda fonte | Parar nela, preservar último resultado válido, listar caminhos corretamente e não aplicar a terceira | 1 / R-09 |
| Catálogo com dois remotos | Cada composição usa apenas seu repositório; entrada multi-repositório é recusada | 1 / R-01, R-02 |
| Refs inválidas/duplicadas, base nas fontes, opção injetada, nome com caracteres especiais | Validação coerente; argumentos não viram shell; caminhos de conflito não são truncados | 1 / R-02, R-31 |
| Snapshot muda durante consulta/fetch ou objeto deixa de estar disponível | Capturar novamente com limite ou falhar; não usar SHA diferente silenciosamente | 1 / R-03 |
| Falha de acesso vs branch ausente; histórico não relacionado | Diagnósticos distintos, nenhuma publicação ou fusão implícita de históricos | 1 / R-09, R-14 |
| Execuções concorrentes e cancelamento | Worktrees/índices isolados, nenhum arquivo do usuário alterado, processos encerrados | 1 / R-08 |
| Hooks e drivers/filtros de merge externos configurados | Nenhum script do projeto/máquina é executado; comportamento suportado ou falha explícita | 1 / R-31 |
| Resolução válida e resolução de snapshot antigo | Merge correto retoma terceira fonte; pais, fonte, ordem ou definição incompatíveis são recusados | 2 / R-10, R-11 |
| Preservação e limpeza local após excluir fontes | Remoto ainda fornece objetos e metadados; revisão restaurável com tree SHA conhecido | 2 / R-15, R-22 |
| Duas instalações editam definição na mesma versão | CAS aceita uma; outra não perde alteração sem reconciliação | 2 / R-04, R-19 |
| Dois clientes criam ou promovem no mesmo destino | No máximo um vence para a versão esperada; perdedor não usa força cega; branch alheia recusada | 2 / R-17, R-19, R-20 |
| Definição muda entre validar e promover | Protocolo D-03 impede promover candidata obsoleta; teste controlado força a corrida | 2 / R-16, R-19 |
| Preservação parcial, push recusado, resposta perdida após sucesso | Publicação anterior preservada ou sucesso reconciliado; retentativa idempotente, refs de revisão nunca movidas | 2 / R-21 |
| Rebase/force push e objetos antigos indisponíveis | Divergência classificada quando provável por ancestralidade; falta de evidência é inconclusiva | 3 / R-12 |
| Fonte excluída integrada por merge, squash/rebase ou sem evidência | Ancestralidade/metadados correlacionados distinguem integração de ausência; preservar e bloquear quando ambíguo | 3–4 / R-13, R-14 |
| Polling sem mudanças, backoff e eventos repetidos/fora de ordem | Não duplicar candidata/publicação; evento só antecipa reconciliação | 3–4 / R-24, R-25 |
| Runner e servidor usam as mesmas entradas | Invariantes do Core preservados; banco não vira autoridade concorrente | 3–4 / R-26, R-27 |
| Restart, migração, DB indisponível e recuperação | Contrato de startup definido em D-08; jobs retomam com fencing/CAS e sem publicação duplicada | 4 / R-21, R-27, R-28 |
| UI vazia, conflito, revisão antiga, offline, CAS perdido e promoção | Texto/ações corretos, foco/teclado e estados acessíveis; e2e do fluxo crítico com API controlada | 5 / R-30 |

## Verificar objetos, não apenas códigos de saída

Inspecionar pais e árvores com ferramentas Git; comparar refs antes/depois, incluindo remoto e checkout do usuário. Uma saída zero não prova que a composição aplicou as fontes na ordem certa. Validar que base, fontes e resultado preservados correspondem ao relatório.

Commit SHA idêntico só deve ser exigido em fixture que controla todos os metadados relevantes. Em testes de conteúdo, comparar árvore/arquivos esperados; em recuperação de revisão, exigir os objetos originais. Não assumir um único algoritmo de hash na modelagem.

## Ferramentas e execução

A suíte padrão usa testes Go e Git real; os testes PostgreSQL do servidor são opt-in e exigem um banco temporário separado. Execute com Go 1.26+ e Git 2.39+:

```sh
go test ./...
go test -race ./...
go vet ./...
go build -o bin/git-compose ./cmd/git-compose
```

Os testes Git cobrem ordem/pais/árvores, fast-forward e ancestral, reconstrução com fontes removidas/atualizadas e base atualizada, conflito com nomes especiais, histórico não relacionado, ausência vs falha de acesso, SHA-1/SHA-256, workspaces concorrentes, scripts bloqueados, corrida entre consulta/fetch e cancelamento de processos filhos. A CLI cobre códigos de saída, dois repositórios no catálogo, relatórios e retenção; a verificação de processo filho usa `/proc` e roda apenas em Linux.

A etapa 1 foi validada em Linux com Go 1.26.10/Git 2.52.0; a etapa 2 foi validada em macOS arm64 com Go 1.27.3/Git 2.50.1. No macOS, quando o temporário padrão atravessar `/var` ou outro symlink, prefixe os comandos de teste com `TMPDIR=/private/tmp`, respeitando a recusa de symlinks dos workspaces. A asserção de encerramento de processo via `/proc` continua exclusiva de Linux; Windows é recusado. Transporte SSH/HTTP(S) e helpers de credenciais não foram testados contra serviços reais. A bancada web usa Playwright/Chromium e axe conforme o [ADR-0019](../architecture/adr/0019-operator-web-interface.md); execução descrita abaixo.

A suíte compartilhada valida CAS de dois clientes, corrida da definição durante push, propriedade de destino, recusa de non-fast-forward protegido, exigência de atomicidade, resposta perdida sem push repetido, retenção após exclusão de fontes/GC e limpeza local, tags adulteradas, resolução com pais exatos e bloqueio por fonte/definição alterada. Confere árvores, pais, refs e a separação entre preservar e publicar. Resultados idênticos não avançam metadados de publicação.

A reconciliação finita cobre SHA-1/SHA-256, reutilização entre instalações sem novos merges/fetch de branches, avanço/divergência de fonte, avanço de base, nova versão da definição, remoção explícita de fonte, checkpoint reutilizado e preferência por resolução pronta. Testa ausência com integração por ancestralidade, falta de prova e base ausente, preservando refs/publicação/snapshots; distingue acesso e cancelamento de exclusão. Dois clientes com o mesmo controle produzem uma única revisão canônica. A CLI verifica relatórios, códigos de saída e ausência de promoção. Relógios de clientes não são usados como ordem de escrita: o relatório identifica a revisão de referência usada na análise.

O agendador é testado com espera e aleatoriedade controladas para verificar crescimento/teto/reset do backoff, jitter, durações próximas ao limite, ausência de sobreposição e cancelamento. Testes CLI de `watch` com Git bare verificam rodadas sem alteração de refs, avanço de fonte, nova versão da definição, ausência e restauração de fonte, conflito sem checkpoints duplicados, queda/retorno do remoto, JSON Lines, relatórios exclusivos e cancelamento. A política de falhas verifica que CAS perdido, push desconhecido, tag incompatível e falha de relatório encerram o acompanhamento; os testes Git existentes continuam verificando o protocolo de CAS e preservação. `watch` também é exercitado com saída indisponível e argumentos inválidos sem exposição de valores.

CAS em remoto bare testa o protocolo Git básico. Proteções de tags, permissão de força e atomicidade devem receber testes de contrato num provedor de teste antes da liberação da integração. Testes locais não comprovam a configuração do GitLab de cada instalação.

O terceiro incremento da etapa 3 testa promoção automática opt-in com Git bare em SHA-1/SHA-256: primeira publicação, avanço de fonte, reutilização sem alteração de refs, preservação separada de publicação, conflito/ausência, destino alheio e CAS entre dois clientes. Divergência de base/fonte continua bloqueada em rodadas repetidas; promoção manual estabelece uma nova referência. Corridas controladas mudam definição após preservação e mudam/excluem fonte antes da consulta final. Injeção de ancestralidade inconclusiva e resultado de push desconhecido verifica que o Core conserva a candidata sem concluir sucesso. CLI cobre padrão manual, rejeição de modo inválido, prepare sem promoção, evidência persistida e watch encerrando por histórico divergente. Os testes de transporte existentes continuam verificando resposta perdida e atomicidade no adaptador real.

O quarto incremento da etapa 3 cobre evidência MR opcional: testes HTTP/TLS locais verificam projeto, branches, forks, estado integrado, head, paginação limitada, respostas inválidas/grandes, 401/403/404/429/5xx, recusa de redirect e credencial ausente. Testes Git bare comprovam squash/rebase com SHA correlacionado, resultado não ancestral/ausente, head diferente, ausência de snapshot/base e cancelamento. Conferem refs, checkout, definição e publicação preservados. O teste da rodada CLI conecta o adaptador HTTP ao relatório persistido e conserva saída 4 em modo automático. Os testes não acessam GitLab real nem comprovam suas ACLs/proteções.

O quinto incremento testa remoção opt-in com Git bare: SHA-1/SHA-256, modos manual/automático, ordem restante, última fonte e snapshot só da base, repetição sem escrita, recuperação dos objetos antigos, conflito com nova definição, prova de todos os snapshots vigentes, ausência de snapshot/base, squash correlacionado e evidência inconclusiva. Corridas reintroduzem fonte, mudam base/fontes restantes/definição, cancelam e provocam falha de composição. Dois clientes conferem CAS com um vencedor; CLI verifica política canônica, padrão de bloqueio, valores inválidos, relatório salvo, acompanhamento e definição vazia explícita.


## Servidor opcional

Testes HTTP/configuração rodam na suíte padrão. Para executar os testes de fila,
restart, migrações e fluxo API/worker com PostgreSQL 17 e Git bare reais, forneça
`GIT_COMPOSE_TEST_DATABASE_URL` pelo ambiente e rode:

```sh
go test -v ./internal/server
go test -race ./...
go vet ./...
go build -o bin/git-compose-server ./cmd/git-compose-server
```

A URL deve apontar para um PostgreSQL temporário de teste, com criação de schemas.
Cada teste usa e remove seu schema; nunca use banco operacional. O lock de instância
é exclusivo por banco, então esses testes não rodam em paralelo entre processos
contra o mesmo banco. Sem a variável, os testes SQL são explicitamente ignorados.
Cobrem idempotência concorrente, payload incompatível, exclusão por repositório, perda da conexão de lock,
shutdown/restart real, filtragem de escopo,
schema incompatível, restart sem replay de running e preservação de queued.
Integração API/worker verifica fontes intactas, árvore composta, ausência de
publicação no modo manual, promoção real e recusa de CAS obsoleto.

Polling central: configuração opt-in, cancelamento e falha SQL, migração v1→v2
preservando jobs, admissão concorrente API/poll, bloqueio por inspeção entre scopes
do mesmo alias e após restart. Git bare e PostgreSQL reais verificam rodadas sem
mudança de refs, avanço de fonte com nova árvore, promoção automática somente por
política Git, CAS obsoleto, listagem de pendências e reconhecimento com versão atual.
Múltiplos scopes compartilham a fila e retomam após falha na leitura inicial/retorno
do remoto; indisponibilidade SQL encerra os laços. Backoff,
teto/reset e jitter reutilizam os testes controlados de `internal/polling`.

Webhooks GitLab: configuração opt-in, segredo separado do operador, projeto/escopo,
UUID/header/tipo, JSON e limite de 1 MiB, recusa de Origin e prevenção de ciclos por
push gerenciado. PostgreSQL 17 cobre migração v2→v3 com reconhecimento preservado,
reentregas concorrentes, UUID com corpo divergente, exclusão API/poll/webhook,
restart sem replay e bloqueio de novos eventos entre scopes do alias. Git bare com
worker cobre eventos atrasados com SHAs não confiáveis, avanço de fonte, árvore
atual, reentrega sem nova escrita, MR fora de ordem sem duplicar revisão/publicação,
modo manual/automático canônico e fontes/checkout intactos. Não valida entrega,
headers, políticas de retry ou ACL de GitLab real; o operador deve verificar esse
contrato antes da exposição. Eventos recusados por ocupação precisam de reentrega
ou cobertura por polling.

Retenção operacional: testes PostgreSQL 17/Git bare verificam migração v3→v4,
compactação de resultados e remoção de execuções prontas sem alterar refs/árvores,
preservação de conflitos/falhas/ativos/scopes não autorizados, reentrega API/webhook
após compactação e restart, limites de JSON/estado e recuperação de admissão. Testes
de filesystem verificam marcador por job, ID inválido, symlinks, repetição de limpeza,
legados preservados, medição sem seguir links, cancelamento e inspeção sem acúmulo
de workspaces. Configuração opt-in e HTTP 503 são cobertos pela suíte padrão.

Backup/restauração: PostgreSQL 17 e Git bare verificam captura offline, schema v4/v5,
restauração em outro schema vazio, bloqueio de destinos existentes, preservação de
identidades API/webhook (incluindo resultados compactados), queued/running sem
replay, barreira durável após restart e reconhecimento somente com SHA atual.
Bundles SHA-1/SHA-256 preservam árvores e checkpoints mesmo sem remoto original.
Testes locais conferem checksum, corrupção, cancelamento, symlinks sem travessia,
recusa de sobreposição/sobrescrita e marcador de restauração incompleta.
Não validam PITR, falha física durante fsync, armazenamento externo nem GitLab real.

## Bancada web

O [ADR-0019](../architecture/adr/0019-operator-web-interface.md) acrescenta testes
Go de sessão, origem/Host/CSRF, payload, cookies, expiração/logout/restart,
isolamento da API bearer, allowlist e encaminhamento do ID/revisão/SHA à fila.
Não há mudança no Core ou schema SQL. Testes PostgreSQL continuam opt-in como acima.

Com Node 24, execute sequencialmente em `web/`:

```sh
npm ci
npm run format:check
npm run build
npx playwright install chromium
npm test
```

Chromium instalado pode ser selecionado por `PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH`.
Playwright inicia preview local e controla a API; cobre login, inspeção/promoção,
conflito, definição antiga, fonte ausente, vazio, offline, concorrência, resposta
perdida sem POST repetido, sessão expirada, troca de escopo, teclado, axe e largura
móvel sem overflow. Screenshots ficam em `web/test-results/`, sem versionamento.
Esses testes não comprovam integração SQL/Git ou contratos de GitLab real; estes
seguem na suíte Go e na [validação externa](../deployment/provider-validation.md).
Validação assistiva com usuários e Docker real são verificações separadas.

Neste incremento, a suíte com race rodou em Linux/Go 1.26.11/Git 2.52.0 com
PostgreSQL 17.7 descartável, incluindo o fluxo máquina/navegador da fila ao Git.
Playwright usou Node 24.22.1 e Chromium 155; os oito testes passaram. Um smoke
adicional no navegador com binário Go, PostgreSQL e Git bare reais verificou
login, CSP, preparação, promoção, árvore publicada e fonte intacta. O build Docker
local passou com a CA do proxy montada como segredo apenas durante a validação;
o Dockerfile do produto não incorpora certificados desse ambiente. GitLab real
e avaliação assistiva com usuários continuam sem validação.

Recompile `web/static/` antes dos testes/build Go e inclua os assets versionados.
Não execute build web e compilação Go em paralelo. O embed tem testes de HTML,
CSP, headers e recusa de diretórios/fontes; binários Go podem ser compilados sem Node.

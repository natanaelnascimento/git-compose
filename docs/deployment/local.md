# CLI local

Disponível: composição manual e relatório local. Requisitos: Git 2.39+ e binário construído com Go 1.26+. Alvos iniciais Linux/macOS; etapa 1 validada em Linux, etapa 2 em macOS arm64. Os comandos de colaboração têm [contrato próprio](collaboration.md). Não exige servidor, PostgreSQL, Docker, token de API GitLab ou túnel. Windows ainda é recusado por falta do contrato de cancelamento de processos.

## Construir e executar

```sh
mkdir -p bin
go build -o bin/git-compose ./cmd/git-compose
./bin/git-compose compose --config installation.local.yaml --definition composition.local.yaml
```

Use os [exemplos](../../examples/README.md) como ponto de partida. `--help` e `compose --help` descrevem as opções. Flags vêm após `compose`; argumentos posicionais extras são recusados.

| Opção | Comportamento |
| --- | --- |
| `--config caminho` | Obrigatória; catálogo YAML da instalação |
| `--definition caminho` | Obrigatória; definição YAML da composição |
| `--format text ou json` | Formato de stdout; padrão `text` |
| `--report caminho` | Cópia JSON adicional; diretório deve existir e arquivo deve ser novo |
| `--keep-workspace always, on-failure ou never` | Retenção do repositório da execução; padrão `always` |
| `--timeout duração` | Limite das operações Git, positivo; padrão `5m` |

O relatório padrão é salvo em `<stateDirectory>/runs/<id>/report.json` após uma execução iniciada, se o filesystem permitir. Entrada inválida é recusada antes de criar a execução. O relatório adicional é opcional e nenhum relatório sobrescreve arquivos existentes. Mensagens de validação vão para stderr; stdout JSON contém somente o relatório quando uma execução é iniciada.

| Código de saída | Significado |
| --- | --- |
| 0 | Candidata pronta, relatório emitido |
| 1 | Conflito; fontes posteriores não aplicadas |
| 2 | Entrada, YAML, flags ou destino adicional de relatório inválido |
| 3 | Falha operacional, branch ausente, timeout, escrita de relatório ou limpeza recusada |
| 130 | Interrupção/cancelamento; processos Git e seus filhos são encerrados |

Falha ao salvar a cópia adicional ou escrever stdout também retorna 3, mesmo que a composição tenha terminado. Um relatório `ready` comprova a composição Git, não testes de negócio ou publicação.

## Contrato YAML v1

Catálogo: `schemaVersion: 1`, `repositories` não vazio com pares `id`/`remote`, e `stateDirectory` opcional (padrão `.git-compose`). IDs são únicos, têm 1–100 caracteres ASCII, começam com letra/número e continuam com letras, números, ponto, hífen ou sublinhado.

Definição: `schemaVersion: 1`, `id`, `repository` presente no catálogo, `base` e lista explícita `sources`. `sources: []` acompanha somente a base; campo ausente/nulo é recusado. Branches são nomes curtos, sem `refs/heads/`, expressões de revisão, duplicatas ou base repetida nas fontes. `HEAD`, `@` e nomes começando com opção são recusados. Campos desconhecidos, chaves duplicadas, tipos incorretos, mais de um documento e arquivos acima de 1 MiB são recusados. Políticas, destino de publicação e polling não pertencem a este schema.

Remotos aceitos: caminhos locais, `file:///caminho/absoluto`, HTTP(S), SSH e `usuário@host:caminho`. Caminhos locais relativos e `stateDirectory` são resolvidos em relação ao arquivo de configuração, nunca ao cwd da execução. Caminhos de flags são relativos ao cwd. Não há expansão de `~`. URLs HTTP(S) com userinfo, senhas SSH, query, fragmento, caracteres de controle e helpers de transporte arbitrários são recusados.

## Execução e relatório

Cada execução recebe ID aleatório de 128 bits e um repositório independente. Resolve refs exatas com `ls-remote`, busca branches em refs locais exclusivas e compara os SHAs obtidos aos observados. Se mudarem entre consulta e fetch, recaptura tudo, com limite de três tentativas; não substitui silenciosamente um SHA. O snapshot é um vetor de observações verificadas, não uma transação global entre branches.

O repositório detecta SHA-1/SHA-256 a partir das refs observadas. A candidata começa no SHA da base e aplica fontes capturadas com estratégia `ort` e `--no-ff`. Fonte já ancestral gera etapa `unchanged`. Histórico não relacionado é recusado. Na primeira falha/conflito, não aplica fontes posteriores.

`report.json` v1 registra ID, estado, snapshot ordenado, digest SHA-256 da definição local, versão do Git, formato dos objetos, estratégia/opções, identidade/data dos commits, etapas, último commit válido e commit/tree finais quando prontos. O remoto e as credenciais não são incluídos. Em conflito, registra posição, SHA e caminhos completos, inclusive espaços, tabs e quebras de linha. A saída legível apresenta caminhos entre aspas.

Estados finais: `ready`, `awaiting_resolution`, `blocked` (branch comprovadamente ausente), `failed` e `cancelled`. Erro de rede/acesso não é classificado como exclusão. Mensagens de erro Git são resumidas sem stderr bruto, que pode conter credenciais. Diferenças de identidade/data, versão do Git e atributos podem mudar o commit/resultado em outras reconstruções; o relatório não promete mesmo SHA universalmente.

## Inspeção e retenção

O estado usa marcador `.git-compose-state-v1/`, e cada execução cria `runs/<id>/repository/`. Um diretório existente não vazio sem marcador é recusado. Estado, relatórios e workspaces não podem atravessar symlinks. Diretórios de estado e execução criados pela CLI são privados (0700); relatórios são 0600.

O padrão `always` conserva o repositório tanto no sucesso quanto no erro. `on-failure` remove somente o repositório de uma execução `ready`; `never` o remove em todos os resultados. Relatórios e o diretório da execução permanecem. Não há GC automático, limite de disco, backup ou comando de limpeza global.

Com o caminho informado pelo relatório, é possível inspecionar usando Git:

```sh
git -C /caminho/do/workspace log --oneline --graph --all
git -C /caminho/do/workspace status
git -C /caminho/do/workspace show HEAD
```

Um workspace conflitante de `compose` mantém índice e arquivos não mesclados, mas não gera checkpoint compartilhado. Para preservar e retomar, use `prepare`/`resume` do [fluxo de colaboração](collaboration.md). Se remover um workspace sem revisão preservada, o relatório isolado não recupera seus objetos. Quando não precisar mais de uma execução, seu diretório individual pode ser removido manualmente.

## Configuração controlada e autenticação

Hooks, fsmonitor, assinaturas, atributos globais, drivers/filtros externos, submódulos recursivos e manutenção automática não são herdados. O checkout do usuário nunca é reutilizado. Atributos versionados continuam dados da composição; drivers/filtros externos não são executados. Projetos que dependem deles podem produzir conflito/comportamento diferente da máquina do desenvolvedor; LFS não baixa conteúdos, submódulos permanecem gitlinks. Inspecione o relatório/árvore antes de utilizar o resultado.

Somente configurações `credential.*` e `http.*` dos arquivos globais XDG/`~/.gitconfig` (incluindo includes aplicáveis fora de um checkout) são importadas para consultas/fetch. Helpers de credenciais são o mecanismo de autenticação autorizado, não scripts do projeto. Configuração de sistema e do checkout, `url.*.insteadOf`, `core.sshCommand` e variáveis `GIT_*` herdadas não são usadas. SSH utiliza o cliente padrão, ssh-agent e sua configuração SSH; proxies e certificados configurados no ambiente são preservados. Prompts interativos Git ficam desativados.

Nenhuma API de provedor é chamada. `compose` não escreve refs remotas. `share`, `prepare`, `resume`, `reconcile`, `watch` e `promote` escrevem somente as refs previstas pelo [contrato compartilhado](collaboration.md); os mecanismos de autenticação acima também valem para push. `watch` acompanha uma composição localmente com intervalo/backoff/jitter, conforme o [contrato de reconciliação](reconciliation.md#acompanhamento-contínuo-local). Promoção automática exige [adesão explícita](reconciliation.md#promoção-automática-opt-in). Modo web local sem servidor continua futuro; a [bancada web atual](web.md) pertence ao servidor opcional.

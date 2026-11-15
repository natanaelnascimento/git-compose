# Exemplos da CLI local

Os YAMLs usam **schemaVersion: 1**, aceito pelo comando `git-compose compose`. Os domínios e nomes de branches são ilustrativos: ajuste antes de executar. Consulte o [contrato local](../docs/deployment/local.md).

- [installation.local.example.yaml](installation.local.example.yaml): catálogo de dois repositórios e diretório de estado relativo ao arquivo de configuração. Credenciais não pertencem ao YAML.
- [composition.example.yaml](composition.example.yaml): uma composição do repositório `financeiro`, com base separada e fontes ordenadas.

O segundo repositório demonstra capacidade do catálogo; cada composição usa somente um remoto. Os SHAs são capturados pelo programa, sem precisar editar a definição. Remotos locais também são aceitos e seus caminhos relativos partem da configuração.

O parser recusa campos desconhecidos, chaves duplicadas, documentos YAML adicionais e versões de schema diferentes. `publication`, `policies`, `polling` e `workspaceDirectory` dos antigos rascunhos `draft-1` não são aceitos; remova-os ao migrar para este primeiro contrato.

O relatório de `compose` é local. O mesmo YAML pode ser registrado com `share --target compose/hml-01/financeiro --expected absent`, preservado com `prepare` e promovido manualmente com CAS. Destino/modo ficam no registro canônico, sem adicionar campos ao YAML v1. Consulte o [guia de colaboração](../docs/deployment/collaboration.md). `share --mode automatic` habilita promoção na reconciliação, conforme o [contrato automático](../docs/deployment/reconciliation.md#promoção-automática-opt-in); omitir a flag registra `manual`. Remoção automática de fontes continua futura; o template de Docker permanece documental.

Para diagnóstico opcional de integração por MR em `reconcile`/`watch`, use [installation.gitlab.example.yaml](installation.gitlab.example.yaml) e o [guia de evidências](../docs/deployment/reconciliation.md#evidência-opcional-de-merge-requests-gitlab). Tokens vêm do ambiente; fontes ausentes continuam bloqueadas e não são removidas automaticamente.


## Servidor opcional

[server.example.yaml](server.example.yaml) configura o primeiro servidor HTTP
com allowlist e referências de segredos por ambiente. Ele aponta para um catálogo
de instalação existente; não muda o schema da CLI. Consulte o
[guia do servidor](../docs/deployment/server.md) e os
[exemplos Docker](../deploy/docker/server.example.yaml).

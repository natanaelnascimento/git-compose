# Servidor opcional por Docker Compose

O [Compose](../../deploy/docker/compose.example.yaml) agora constrói um app real,
com API e worker Go, acompanhado de PostgreSQL 17.7 fixado por digest. A [bancada web opt-in](web.md) é compilada em estágio Node 24 e incorporada ao binário Go. Não há imagem de app publicada; o build é local.
Veja o [contrato do servidor](server.md) e o [ADR-0014](../architecture/adr/0014-optional-server.md).

## Configurar e iniciar

1. Registre a composição com a CLI (`share`) no remoto escolhido.
2. Copie [server.example.yaml](../../deploy/docker/server.example.yaml) e
   [installation.example.yaml](../../deploy/docker/installation.example.yaml) para
   arquivos locais e ajuste repositórios, composições e destinos. Garanta leitura
   dos YAMLs pelo UID 10001. O catálogo no
   container usa `stateDirectory: /var/lib/git-compose`.
3. Copie [.env.example](../../deploy/docker/.env.example) para um `.env` local.
   Preencha os caminhos absolutos dos YAMLs, senha PostgreSQL, URL de conexão e
   token aleatório de operador de no mínimo 32 caracteres. A URL deve usar host
   `db`, banco/usuário/senha correspondentes; codifique caracteres reservados da senha.
4. Forneça credenciais Git ao usuário UID 10001 por mounts de configuração/helper
   ou SSH específicos do ambiente. Não inclua tokens em YAML/URL/imagem. Credenciais
   do host não são herdadas automaticamente pelo container; configure também
   known_hosts para SSH e certificados confiáveis quando necessários.

Execute da raiz do projeto, ajustando o caminho do arquivo de ambiente:

```sh
docker compose --env-file /caminho/seguro/.env \
  -f deploy/docker/compose.example.yaml config --quiet
docker compose --env-file /caminho/seguro/.env \
  -f deploy/docker/compose.example.yaml up --build -d
```

O app é exposto somente em `127.0.0.1:8080` (porta do host configurável). O banco
não tem porta publicada. O app executa sem root e inclui Git/SSH/CA e ambos os
binários. Volumes novos herdam a propriedade preparada pela imagem. Para volume
existente, o operador precisa garantir acesso pelo UID 10001; o app não assume
root para corrigir permissões. Um diretório de estado existente precisa estar
vazio ou já ser gerenciado pelo Git Compose.

O Dockerfile usa Go 1.26.11 e Debian bookworm-slim. Reavalie versões/digests e patches
antes de distribuição; mudanças de versão PostgreSQL precisam de plano de upgrade
separado. O DSN interno pode usar `sslmode=disable` apenas na rede privada Compose;
conexões fora dela devem exigir TLS. Acesso HTTP remoto exige proxy TLS.

## Saúde e persistência

O app só abre HTTP após lock/migração e verificação Git. `/livez` verifica o processo;
`/readyz` depende da disponibilidade SQL e do ciclo de vida. O healthcheck real usa
`git-compose-server --healthcheck`. `depends_on` espera PostgreSQL saudável, mas não
substitui tratamento de indisponibilidade posterior. O servidor encerra ao perder
a conexão de lock. Não há restart/retry automático que repita uma operação Git.

SIGTERM cancela operações e drena HTTP; Compose concede 20s de shutdown. Pedidos
interrompidos exigem inspeção no restart. Volumes distintos guardam PostgreSQL e
relatórios/workspaces; a autoridade compartilhada permanece no remoto Git. Não use
`down -v` para operação normal: ele remove dados locais. Procedimentos e limites
de backup/capacidade estão no [guia do servidor](server.md#backup-e-capacidade).

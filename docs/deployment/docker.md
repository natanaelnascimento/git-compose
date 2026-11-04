# Servidor opcional por Docker Compose

**Estado atual:** apenas topologia e modelo de configuração. Não existe imagem publicada, Dockerfile ou servidor executável. O [template](../../deploy/docker/compose.example.yaml) pode ter sua sintaxe validada com valores locais de teste, mas não instala o produto.

## Topologia aceita

Dois serviços: `app`, reunindo API e workers Go e servindo os ativos React, e `db`, com PostgreSQL. A separação de workers em terceiro container, Redis ou broker não faz parte do MVP. Docker é uma opção de instalação do Git Compose, não requisito dos sistemas homologados.

O app precisará incluir Git CLI. Builds futuros devem gerar os ativos web e o executável sem exigir Node.js no runtime final. Nenhuma URL de registry ou tag de aplicação é presumida. A imagem PostgreSQL também deverá ser escolhida e fixada após definir a versão suportada; não usar `latest` como contrato de distribuição.

## Template documental

Arquivos: [compose.example.yaml](../../deploy/docker/compose.example.yaml) e [.env.example](../../deploy/docker/.env.example). Nomes de variáveis do app e porta interna são propostas. Os campos obrigatórios vazios fazem a configuração falhar de forma explícita enquanto não houver valores fornecidos pelo operador. Não preencher com senhas de exemplo que pareçam seguras ou imagens inexistentes anunciadas como publicadas.

O template expõe a porta proposta do app apenas em loopback e mantém o DB sem porta no host. Volumes distintos separam dados PostgreSQL de cache/workspaces/objetos Git do app. `PGDATA` é explícito para não depender do caminho padrão de uma versão ainda não selecionada. Segredos via ambiente são uma simplificação do modelo: armazenamento de segredos e credenciais Git/provedor precisam ser definidos para distribuição real.

Referências do modelo: [imagem oficial PostgreSQL e variáveis de inicialização](https://hub.docker.com/_/postgres) e [ordem de startup/readiness no Docker Compose](https://docs.docker.com/compose/how-tos/startup-order/).

## Startup a implementar (D-08)

PostgreSQL saudável é pré-condição inicial, não garantia de disponibilidade permanente. Definir um único responsável por migrações, compatibilidade do schema e comportamento em upgrades antes de iniciar os workers. O app deve validar configuração/acesso Git, reconstruir projeções necessárias, reconciliar execuções interrompidas e só então declarar readiness.

Liveness/readiness reais, timeouts, shutdown gracioso e retomada idempotente de jobs ainda não têm endpoints ou comandos definidos. Não adicionar healthcheck fictício de aplicação ao template. Se o DB cair depois do startup, o app deve degradar de forma clara e não confirmar publicação a partir de cache inconsistente.

## Persistência e operação

Backup envolve PostgreSQL **e** estado Git necessário à recuperação; diretório de workspace temporário não substitui refs remotas duráveis. Retenção não remove revisão publicada, candidata ativa ou checkpoint pendente. D-05 deve decidir logs, limites de disco, recuperação e coleta antes de habilitar GC automático.

Autenticação, autorização por repositório/destino, TLS para acesso de rede e validação de webhooks pertencem a D-09. Webhook acelera o reconciliador; polling continua recuperando eventos perdidos. Não ampliar o bind para a rede como instrução de instalação antes de haver controles de acesso.

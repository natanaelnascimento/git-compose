# Contribuindo

O projeto está na etapa de documentação e definição do primeiro incremento. Propostas são bem-vindas como issues ou pull requests no repositório existente; não é necessário criar outra infraestrutura para participar.

## Preparar uma mudança

1. Leia a [visão](docs/product/vision.md), os [requisitos](docs/product/requirements.md) e o [roadmap](docs/product/roadmap.md).
2. Escolha uma alteração pequena e descreva o problema que ela resolve. Novos contratos devem distinguir decisão aceita, proposta e questão pendente.
3. Atualize um ADR quando mudar uma decisão arquitetural. Mantenha requisitos, exemplos, critérios de aceite e documentação de uso consistentes.
4. Na descrição do PR, explique o comportamento resultante, a validação executada e limitações relevantes. Não declare testes que ainda não existem.

Nesta fundação não há etapa de build ou instalação de dependências. A estrutura futura está em [repository-structure.md](docs/development/repository-structure.md); o próximo trabalho é a [primeira CLI](docs/development/first-increment.md), não o servidor ou a interface.

## Verificação

Alterações documentais devem ter links locais válidos, exemplos sem segredos, YAML sintaticamente válido e uma separação clara entre recursos planejados e disponíveis. Em mudanças de código futuras, use os testes descritos em [testing.md](docs/development/testing.md), com repositórios temporários para comportamento Git real.

Não use branches de projetos reais como fixtures. Não publique imagens, execute deploys ou altere proteções do remoto como parte de um teste local. Configurações locais, clones, bancos, credenciais e workspaces não devem ser versionados.

## Licença e conteúdo externo

Contribuições seguem a [Apache License 2.0](LICENSE) existente. Não copie skills, ativos visuais ou trechos de terceiros sem registrar origem e obrigações da licença aplicável. O [plano de skills](docs/development/codex-skills.md) registra candidatas; ele não significa que estejam instaladas ou que seu conteúdo esteja incluído neste projeto.

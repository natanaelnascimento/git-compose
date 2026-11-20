# Contribuindo

O projeto tem CLI local, revisões compartilhadas, retomada de resolução, promoção manual/automática opt-in e reconciliação finita/contínua local implementadas. Propostas são bem-vindas como issues ou pull requests no repositório existente; não é necessário criar outra infraestrutura para participar.

## Preparar uma mudança

1. Antes de recomendar a próxima etapa ou iniciar uma implementação, confira a branch principal no remoto e compare-a com o checkout local. Atualize as refs, examine commits recentes e releia os documentos e o código relevantes; siga a [conferência obrigatória do remoto](AGENTS.md#conferência-obrigatória-do-repositório-remoto), inclusive quando o fetch estiver indisponível.
2. Leia a [visão](docs/product/vision.md), os [requisitos](docs/product/requirements.md) e o [roadmap](docs/product/roadmap.md).
3. Escolha uma alteração pequena e descreva o problema que ela resolve. Novos contratos devem distinguir decisão aceita, proposta e questão pendente.
4. Atualize um ADR quando mudar uma decisão arquitetural. Mantenha requisitos, exemplos, critérios de aceite e documentação de uso consistentes.
5. Na descrição do PR, explique o comportamento resultante, a validação executada e limitações relevantes. Não declare testes que ainda não existem.

Use Go 1.26+ e Git 2.39+. Execute `go test ./...`, `go test -race ./...`, `go vet ./...` e `go build -o bin/git-compose ./cmd/git-compose`. No macOS, use `TMPDIR=/private/tmp` quando o diretório temporário padrão atravessar symlinks. A estrutura está em [repository-structure.md](docs/development/repository-structure.md); os contratos entregues estão no [primeiro incremento](docs/development/first-increment.md) e no [guia de colaboração](docs/deployment/collaboration.md). Reconciliação inclui promoção e remoção de fontes integradas opt-in e diagnóstico MR opcional; o servidor tem [contrato próprio](docs/deployment/server.md), incluindo polling central, webhooks GitLab opt-in e recuperação com inspeção; a [bancada web opt-in](docs/deployment/web.md) oferece inspeção e promoção. Para mudanças web, use Node 24, execute os checks de web/ e inclua os assets compilados atualizados.

## Fluxo de branches e pull requests

Toda alteração neste repositório, incluindo documentação, testes e configuração, deve seguir este fluxo. Não faça commits nem push diretamente na `main` ou em outra branch principal configurada no remoto.

1. Confira o estado do checkout e preserve alterações existentes antes de trocar de branch.
2. Atualize a referência da branch principal remota e crie uma nova branch a partir dela para cada tarefa ou alteração independente. Não reutilize branches de tarefas concluídas. Use nomes descritivos, como `feat/descricao`, `fix/descricao`, `docs/descricao` ou `chore/descricao`.
3. Implemente a mudança, faça a validação proporcional ao escopo e registre os commits na branch da tarefa.
4. Publique essa branch e abra um pull request com destino à branch principal. Use um PR em rascunho enquanto o trabalho estiver em andamento.
5. Descreva o problema, o que mudou, como foi validado e limitações relevantes. Informe o link do PR ao entregar a tarefa; acompanhe ajustes da revisão na mesma branch e no mesmo PR.

Se a publicação da branch ou a abertura do PR estiver impedida por acesso, autenticação ou indisponibilidade do serviço, registre o impedimento e o trabalho preparado. Não faça commits nem push na branch principal como alternativa.

### Proteção da branch principal

Para fazer o GitHub exigir esse fluxo, os mantenedores devem configurar um ruleset ou uma regra de proteção para a `main` que exija pull request e impeça push direto. A configuração deve também bloquear force push e exclusão da branch, sem bypass rotineiro por administradores ou automações. Aprovações e verificações de CI obrigatórias devem corresponder ao processo da equipe e aos checks existentes.

Essa proteção depende de configuração administrativa no GitHub; a documentação, por si só, não a ativa. As regras para agentes ficam em [AGENTS.md](AGENTS.md#branches-commits-e-pull-requests) e valem independentemente das skills utilizadas.

## Verificação

Alterações documentais devem ter links locais válidos, exemplos sem segredos, YAML sintaticamente válido e uma separação clara entre recursos planejados e disponíveis. Em mudanças de código, use os testes descritos em [testing.md](docs/development/testing.md), com repositórios temporários para comportamento Git real.

Não use branches de projetos reais como fixtures. Não publique imagens, execute deploys ou altere proteções do remoto como parte de um teste local. Configurações locais, clones, bancos, credenciais e workspaces não devem ser versionados.

## Licença e conteúdo externo

Contribuições seguem a [Apache License 2.0](LICENSE) existente. Não copie skills, ativos visuais ou trechos de terceiros sem registrar origem e obrigações da licença aplicável. O [plano de skills](docs/development/codex-skills.md) registra candidatas; ele não significa que estejam instaladas ou que seu conteúdo esteja incluído neste projeto.

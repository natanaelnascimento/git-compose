# Orientações para agentes

## Contexto e escopo

Git Compose é um gerenciador de composições de branches para homologação. Leia o [README](README.md), os [requisitos](docs/product/requirements.md) e os documentos relevantes à tarefa. A CLI local, a colaboração com revisões, resolução e promoção manual, a reconciliação finita, o acompanhamento contínuo local e a promoção automática opt-in, o diagnóstico opcional de evidências MR e a remoção opt-in de fontes integradas estão implementados. O servidor opcional oferece API autenticada, fila PostgreSQL e worker conforme ADR-0014; o ADR-0015 acrescenta polling central opt-in e reconhecimento explícito de inspeção. O ADR-0016 recebe webhooks GitLab opcionais pela mesma fila, como avisos autenticados. O ADR-0017 acrescenta retenção operacional opt-in e limites de capacidade, sem coleta de revisões Git nem exclusão de chaves de idempotência. O ADR-0018 acrescenta backup/restauração offline com bundles e bloqueio durável após restauração; nunca rebobina o remoto nem repete jobs restaurados. O ADR-0019 implementa a bancada web React/TypeScript/Vite opt-in, servida pelo Go, com sessão própria de operador e a mesma API/fila. Edição, resolução web e papéis multiusuário permanecem futuros.

Os ADRs aceitos registram decisões estabelecidas. Propostas e [pendências](docs/architecture/pending-decisions.md) não são contratos implementados. Quando uma tarefa exigir resolver uma pendência, explicite a escolha e atualize os documentos afetados; não transforme sugestões em decisões silenciosamente.

## Conferência obrigatória do repositório remoto

Antes de recomendar a próxima etapa, planejar ou iniciar qualquer implementação, confira o estado atual da branch principal no repositório remoto. O checkout local, as refs de rastreamento e o histórico da conversa podem estar desatualizados.

1. Confira o estado do checkout e preserve alterações existentes.
2. Identifique o remoto e a branch principal. Atualize as refs com `git fetch origin` (ajustando o remoto quando necessário) e compare `HEAD` com a referência atualizada, como `origin/main`, verificando commits recentes e diferenças relevantes.
3. Releia README, roadmap, ADRs e código/testes pertinentes nessa versão remota antes de definir o que falta implementar. Prepare a branch da tarefa a partir da principal atualizada, conforme o fluxo de branches e pull requests, sem descartar trabalho local.

Se o fetch estiver indisponível, consulte a branch principal por uma integração ou API do provedor e registre o SHA consultado; essa leitura não sincroniza o checkout. Se não for possível verificar o remoto, informe a limitação e não inicie uma implementação dependente dessa verificação nem apresente o estado local como atual.

## Invariantes que orientam implementação e revisão

- Uma composição usa um repositório, uma base explícita e fontes ordenadas. A instalação pode ter vários repositórios.
- Capture SHAs e fixe o snapshot da execução; recomece da base para cada candidata. Merge convencional `--no-ff`; não faça rebase, squash ou push nas fontes.
- Mantenha o Composition Core em Go independente de HTTP, GitLab, PostgreSQL e frameworks. CLI, servidor e runner reutilizam os mesmos casos de uso por adaptadores.
- CLI local não depende do servidor, Docker ou PostgreSQL. Persistência local mínima vem antes de adicionar SQLite.
- Git remoto é autoridade compartilhada para definições e revisões. Cache e banco não podem publicar estado divergente.
- Candidata e revisão publicada são distintas. Falha, conflito ou atualização de fonte não muda a branch publicada até a promoção.
- Não sobrescreva branches não gerenciadas. Um prefixo de nome não comprova propriedade. Atualizações gerenciadas usam CAS com SHA esperado explícito; uma divergência exige reconciliação, nunca repetição cega com `--force`.
- Preserve objetos e metadados das revisões em refs duráveis; tags são mutáveis em Git e precisam de proteção no remoto. Não prometa imutabilidade absoluta ou commit SHA idêntico em reconstruções.
- Branch ausente não significa branch integrada. Preserve o snapshot e sinalize a situação; não remova fontes silenciosamente.
- Workspaces isolados por execução. Não use o checkout de trabalho do usuário para merges, resets ou limpeza.
- O produto não executa builds, deploys, hooks ou scripts das aplicações homologadas.

## Branches, commits e pull requests

Estas regras valem para qualquer alteração neste repositório, incluindo código, documentação, testes e configuração.

- Não faça commits nem push diretamente na `main` ou em outra branch principal configurada no remoto.
- Antes de editar arquivos, confira o estado do checkout e preserve alterações existentes. Para cada nova tarefa ou alteração independente, crie uma nova branch a partir da branch principal remota atualizada; não reutilize branches de tarefas concluídas.
- Use nomes descritivos, como `feat/descricao`, `fix/descricao`, `docs/descricao` ou `chore/descricao`.
- Faça os commits e o push na branch da tarefa. Toda alteração deve ser entregue por pull request para a branch principal; use um PR em rascunho enquanto o trabalho estiver em andamento.
- Na descrição do PR, explique o problema, o que mudou, a validação executada e limitações relevantes. Não declare verificações que não foram executadas.
- Ao concluir, informe o link do pull request. Se não for possível publicar a branch ou abrir o PR, informe o impedimento e o trabalho preparado; não use commits ou push na branch principal como alternativa.

O [guia de contribuição](CONTRIBUTING.md#fluxo-de-branches-e-pull-requests) detalha o fluxo e a configuração recomendada de proteção da `main`.

## Convenções de trabalho

Use português na documentação e identificadores de código em inglês. Prefira mudanças pequenas, monólito modular e interfaces Go criadas onde são consumidas; evite camadas e abstrações sem uso demonstrado. A CLI usa a biblioteca padrão e YAML v3; não adicione `package.json`, imagens de aplicação ou pipelines fictícios para antecipar fases futuras.

Ao escrever exemplos, marque contratos propostos e use domínios reservados e referências sem credenciais. Respeite argumentos Git como dados: não concatene nomes de branches em shell. Valide refs, limite destinos graváveis e mantenha credenciais fora de definições e logs. Não instale skills externas sem verificar origem, revisão, licença, scripts e compatibilidade com a stack.

## Validação proporcional

Para documentação, confira links locais, consistência entre requisitos e ADRs, sintaxe YAML e distinção entre recursos atuais e planejados. Não escreva testes de texto que apenas reproduzam a redação dos documentos. Para código, siga a [estratégia de testes](docs/development/testing.md) e rode verificações adequadas ao incremento; informe o que passou e o que não pôde ser executado. Build, testes Go e vet estão disponíveis; mudanças web exigem build dos assets, Playwright e conferência de acessibilidade conforme o guia.

As skills próprias em [.agents/skills](.agents/skills) tratam de [testes Git](.agents/skills/git-composition-testing/SKILL.md), [revisão de arquitetura](.agents/skills/architecture-review/SKILL.md) e [design](.agents/skills/git-compose-design-system/SKILL.md). Use-as quando a tarefa se aplicar. Elas não autorizam publicação externa nem ampliam o escopo da tarefa.

# Plano de skills para o Codex

Usar skills para acrescentar conhecimento específico e melhorar revisão, testes e experiência visual. Elas não substituem os [requisitos](../product/requirements.md), os ADRs ou a autorização da tarefa.

O fluxo obrigatório de nova branch por tarefa e entrega por pull request está em [AGENTS.md](../../AGENTS.md#branches-commits-e-pull-requests) e [CONTRIBUTING.md](../../CONTRIBUTING.md#fluxo-de-branches-e-pull-requests). Ele vale para todas as alterações, independentemente da skill utilizada; não é necessário instalar uma skill para aplicar essas regras.

## Skills próprias incluídas

| Skill | Quando usar | Resultado esperado |
| --- | --- | --- |
| [git-composition-testing](../../.agents/skills/git-composition-testing/SKILL.md) | Implementar ou revisar comportamento Git e seus testes | Cenários com Git real e invariantes de snapshots, ordem, isolamento e refs |
| [architecture-review](../../.agents/skills/architecture-review/SKILL.md) | Alterar fronteiras do Core, estado compartilhado, publicação ou modos de execução | Achados concretos sobre dependências, fonte da verdade e consistência, com trade-offs explícitos |
| [git-compose-design-system](../../.agents/skills/git-compose-design-system/SKILL.md) | Projetar/implementar a interface do Git Compose | Experiência centrada na composição, revisões e conflitos, com identidade e acessibilidade |

Esses arquivos foram escritos para este projeto, sem copiar as skills externas abaixo. São instruções, não implementação de testes ou interface. Estão em `.agents/skills/`, com `name` e `description` no frontmatter; a descoberta local e a invocação explícita/implícita são descritas na [documentação oficial de skills](https://developers.openai.com/codex/skills/). As regras comuns ficam em [AGENTS.md](../../AGENTS.md), conforme a [documentação oficial de instruções](https://developers.openai.com/codex/guides/agents-md/).

## Candidatas externas

Verificação inicial de origem e declaração de licença em **2026-11-04**, usando as páginas do mantenedor. Nenhuma foi instalada ou copiada. As URLs acompanham `main`, portanto não são revisões imutáveis; é necessário fixar um commit e rever seu conteúdo antes de incorporar.

| Candidata / origem | Licença observada | Uso e compatibilidade a avaliar |
| --- | --- | --- |
| [frontend-design — Anthropic](https://github.com/anthropics/skills/tree/main/skills/frontend-design) | [LICENSE.txt da skill](https://github.com/anthropics/skills/blob/main/skills/frontend-design/LICENSE.txt): Apache 2.0 | Direção estética e composição visual. Reaproveitar princípios compatíveis com o produto; conferir recursos e convenções específicas do host antes de usar no Codex |
| [ui-ux-pro-max — Next Level Builder](https://github.com/nextlevelbuilder/ui-ux-pro-max-skill) | [LICENSE](https://github.com/nextlevelbuilder/ui-ux-pro-max-skill/blob/main/LICENSE): MIT | Exploração de paletas, tipografia e padrões de interação. Revisar scripts, base de dados e recursos auxiliares; recomendações não substituem o design system do projeto |
| [vercel-react-best-practices — Vercel](https://github.com/vercel-labs/agent-skills/tree/main/skills/react-best-practices) | MIT declarada no [frontmatter](https://github.com/vercel-labs/agent-skills/blob/main/skills/react-best-practices/SKILL.md) e no README do repositório | Aplicar regras pertinentes a React/Vite. Não introduzir Next.js, Server Components, Vercel hosting ou regras de servidor só para seguir a skill |
| [web-design-guidelines — Vercel](https://github.com/vercel-labs/agent-skills/tree/main/skills/web-design-guidelines) | MIT declarada no [README do repositório](https://github.com/vercel-labs/agent-skills#license); conferir termos da revisão e das diretrizes buscadas externamente | Revisão de acessibilidade e UX. A skill consulta diretrizes remotas: registrar a versão usada para revisão repetível e avaliar o conteúdo recuperado |
| Skills de testes Go/Git | Fonte ainda não selecionada | Preferir padrão Go e Git real; avaliar se acrescentam algo além da skill própria antes de instalar |
| Skills de testes web | Fonte ainda não selecionada | Selecionar junto dos testes do frontend; avaliar React, browser e ferramentas escolhidas, com scripts/versões reproduzíveis |

Declaração de licença não é uma revisão jurídica completa ou garantia de compatibilidade de todos os ativos e dependências. A avaliação final depende do conteúdo efetivamente incorporado e de suas obrigações; não marcar candidatas como aprovadas nesta etapa.

## Critério para adoção

1. Confirmar mantenedor, caminho e commit imutável da skill escolhida; ler instruções, referências, scripts e dependências relevantes.
2. Registrar licença de cada conteúdo redistribuído e avisos exigidos. Preservar atribuições; não presumir a licença da raiz para todos os arquivos.
3. Validar formato de skill e compatibilidade com Codex e com Go/React/Vite, retirando exigências de outro produto quando a licença permitir adaptação.
4. Testar numa tarefa pequena e permitida; comparar o resultado com os critérios do projeto, sem instalar dependências globais ou executar scripts opacos por conveniência.
5. Só então incorporar o necessário e registrar origem, revisão, licença, adaptações e como atualizar. Caso seja apenas uso local, documentar essa distinção sem copiar conteúdo para o repositório.

## Ordem de uso

Na CLI, manter os testes Git com a skill própria e validar as fronteiras do Core. Na fase web, usar a direção visual do projeto e avaliar uma skill de design por vez; em seguida revisar acessibilidade, estados e performance aplicável a React. Acumular skills de estilo concorrentes tende a diluir as decisões do produto.

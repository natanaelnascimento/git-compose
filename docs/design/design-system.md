# Princípios do design system

**Status:** direção concretizada no primeiro incremento da bancada web, conforme [ADR-0019](../architecture/adr/0019-operator-web-interface.md). Tokens e componentes estão em [web/src/style.css](../../web/src/style.css) e [main.tsx](../../web/src/main.tsx). A evolução visual e a validação assistiva com usuários continuam em D-10.

## Ideia central: uma bancada de composição

A experiência deve mostrar como um conjunto de branches vira uma revisão inspecionável. Base, fontes em ordem e resultado são os elementos visuais dominantes. A identidade pode explorar trilhas e junções inspiradas em histórico Git, com numeração das etapas e uma linha clara entre preparar e publicar.

A primeira tela útil responde: qual repositório, qual base, quais fontes, qual revisão está em homologação e o que mudou na candidata. Métricas só entram quando ajudam uma decisão concreta; cartões genéricos de produtividade não são a estrutura do produto.

## Estrutura dos fluxos

| Área | Conteúdo e ação principal |
| --- | --- |
| Contexto | Repositório e composição, com seleção clara entre os vários repositórios da instalação |
| Definição | Base separada, fontes numeradas, política e destino configurável; ordenar é mudar intenção |
| Execução | Etapas bem-sucedidas, primeira fonte conflitante e passos ainda não aplicados |
| Comparação | Revisão publicada ao lado da candidata, nomes e SHAs, alteração de base/fontes e motivo da atualização |
| Conflito | Checkpoint, fonte e snapshot exatos, branch de resolução e instruções adequadas ao fluxo suportado |
| Promoção | Revisão elegível, destino, ponta esperada e consequência da ação; perda de CAS orienta a atualizar/reconciliar |

Uma branch com nome `hml-01` não deve aparecer como ambiente provisionado pelo produto. Status de pipeline pode ser uma informação externa futura; não inferir que houve deploy ou que o ambiente está saudável.

## Direção visual proposta

Usar hierarquia editorial clara e densidade compatível com nomes de branches, listas e histórico. Proposta inicial: superfícies de papel claro e grafite, destaque verde-petróleo para seleção/ação, âmbar para atenção e vermelho escuro para bloqueio. São papéis semânticos a testar, não cores aprovadas. Uma versão escura pode manter a hierarquia sem inverter cores mecanicamente.

Usar fonte de interface legível e monoespaçada para SHAs e trechos técnicos. Começar com fontes do sistema evita dependência ou licença externa prematura. Nomes longos podem quebrar de forma controlada; se houver truncamento, oferecer o valor completo acessível e copiável. SHA curto é conveniência visual, com acesso ao SHA completo; não usar apenas SHA como nome humano da revisão.

Priorizar listas sequenciais, linhas de comparação e detalhes progressivos. Ícones acompanham texto em estados importantes. Ilustrações, gradientes ou animações só entram com função clara; a identidade vem principalmente da composição dos dados e da interação.

## Estados e linguagem

Separar “Candidata pronta”, “Revisão preservada” e “Publicada”. Uma execução antiga pode continuar inspecionável sem estar elegível para promoção. Fonte ausente, integrada ou inconclusiva tem rótulo e evidência próprios. “Sem acesso ao remoto” não vira “Branch excluída”.

Estado vazio explica como criar a primeira composição; carregamento mostra o que está sendo consultado; modo offline exibe quando o snapshot foi obtido e quais ações exigem rede. Erros devem permitir inspeção e recuperação sem prometer que repetir resolverá qualquer falha.

## Acessibilidade e validação

Garantir navegação por teclado, foco visível, semântica de formulários/listas, rótulos, contraste validado, anúncio de mudanças relevantes e respeito a movimento reduzido. Cor não pode ser o único indicador de conflito, sucesso ou seleção. Reordenar fontes por arraste precisa de alternativa por teclado e indicação da nova ordem.

Antes de fixar componentes/tokens, validar pelo menos: composição vazia; várias fontes com nomes longos; conflito intermediário; candidata nova com revisão anterior publicada; fonte excluída; modo offline; publicação recusada por concorrência. Testar em larguras pequenas sem esconder ordem, estado ou ação principal.

Na etapa web, documentar tokens, componentes e exemplos reais e aplicar a [skill própria](../../.agents/skills/git-compose-design-system/SKILL.md). Skills externas podem ajudar a explorar ou revisar; nenhuma deve impor uma estética incompatível ou introduzir outra stack.

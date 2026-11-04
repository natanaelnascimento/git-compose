# Visão do produto

## Problema e resultado esperado

Squads precisam validar conjuntos de mudanças que ainda estão em branches independentes. Compor essas branches manualmente torna difícil atualizar o conjunto, entender um conflito, manter uma revisão estável em homologação e responder exatamente qual código foi testado.

O Git Compose transforma esse conjunto em uma definição ordenada e revisões rastreáveis. O usuário escolhe uma base, adiciona fontes por nome, acompanha a candidata e decide quando promovê-la, ou configura uma política automática. A branch estável publicada integra o resultado ao CI/CD existente.

## Usuários e fluxo principal

Desenvolvedores criam e atualizam composições; responsáveis pela homologação identificam a revisão em teste; mantenedores podem oferecer uma instalação central sem obrigar o time a utilizá-la.

1. Registrar um repositório Git já existente.
2. Definir a composição: base, fontes em ordem, destino e políticas.
3. Resolver os nomes para SHAs e preparar uma candidata em workspace isolado.
4. Inspecionar o resultado ou resolver um conflito em branch temporária.
5. Preservar a revisão e promovê-la para a branch de publicação.
6. Quando base ou fonte mudar, preparar outra candidata preservando a revisão em uso.

## Limites do MVP

Uma instalação possui vários repositórios, mas uma composição reúne branches de apenas um. A ordem das fontes faz parte da intenção do usuário. Base e fontes não são intercambiáveis, e SHAs são capturados automaticamente, sem exigir que o usuário os mantenha.

O modo local funciona sem máquina central, banco de servidor ou Docker. Um servidor opcional pode atender o time com API, workers, PostgreSQL e interface web. A mesma lógica de composição deve ser reutilizável por CLI, servidor e runner de CI/CD.

Git CLI é a base de interoperabilidade. GitLab Self-Managed será a primeira integração opcional para enriquecer metadados de merge requests e eventos. Um provedor indisponível não impede compor via Git quando há acesso ao remoto.

## Responsabilidades externas

O Git Compose não provisiona ambientes, não controla capacidade de homologação, não executa builds e não faz deploy. A existência de `hml-01` no nome de uma branch identifica uma convenção escolhida pela equipe; não representa um ambiente gerenciado pelo motor.

Não entram no MVP bundles multi-repositório, dependências entre repositórios, Kubernetes, barramento de eventos, microsserviços, resolução automática de conflitos ou substituição do pipeline de CI/CD. Autenticação do servidor, retenção e formato definitivo de coordenação serão decididos antes das fases correspondentes.

## Sinais de sucesso

- Uma pessoa consegue compor e inspecionar branches de um remoto a partir da própria máquina.
- Outra instalação reconhece as mesmas definições e revisões compartilhadas sem depender do banco da primeira.
- É possível identificar base, fontes, ordem, resultado e árvore de uma revisão publicada.
- Atualizações, conflitos e execuções concorrentes não substituem silenciosamente a revisão em homologação.
- O primeiro valor útil chega com uma CLI pequena, antes de servidor e interface.

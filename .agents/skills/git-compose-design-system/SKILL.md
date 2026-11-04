---
name: git-compose-design-system
description: Projetar, implementar ou revisar a interface visual do Git Compose com foco em fontes ordenadas, revisões, conflitos e promoção. Use ao criar telas e componentes do produto; não gera frontend durante tarefas apenas de arquitetura ou documentação.
license: Apache-2.0
---

# Interface do Git Compose

Leia [os princípios de design](../../../docs/design/design-system.md), a [visão](../../../docs/product/vision.md) e os estados pertinentes no [modelo de domínio](../../../docs/architecture/domain-model.md). Escolha o fluxo da tarefa antes de escolher componentes ou métricas.

Construa uma bancada de composição: repositório e base identificáveis, fontes numa sequência visível, candidata e revisão publicada com status distintos e uma ação de promoção compreensível. Uma mudança na ordem modifica o produto; arrastar exige alternativa por teclado e indicação de que gera nova candidata.

Use conteúdo de domínio realista: nomes longos de branches, SHAs copiáveis, fonte excluída, execução offline, conflito na etapa intermediária e promoção recusada por concorrência. Não apresente build ou deploy como estado controlado pelo motor.

Faça escolhas visuais intencionais de tipografia, espaçamento, densidade e contraste. Tokens finais ainda são proposta; valide-os em telas reais. Priorize hierarquia da composição e árvore de decisões, sem preencher a tela com cartões de KPI que não ajudem a tarefa.

Indique estados por texto/ícone além de cor, mantenha foco visível, rótulos claros, leitura por tecnologia assistiva e movimento reduzido. Revise vazio, carregamento, erro, conflito, revisão antiga e falta de acesso. Uma branch temporária não é uma revisão publicada.

No frontend futuro, respeite React + TypeScript/Vite; avalie otimizações no fluxo usado, sem adicionar Next.js ou serviços de hospedagem por convenção de uma skill externa. Entregue o fluxo/telas pedidos, decisões visuais relevantes e evidência da revisão de acessibilidade e estados, sem ampliar o incremento para uma aplicação inteira.

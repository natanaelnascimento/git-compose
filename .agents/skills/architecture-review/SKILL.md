---
name: architecture-review
description: Revisar mudanças arquiteturais do Git Compose que afetem Composition Core, persistência, coordenação, publicação ou modos local, servidor e runner. Use para avaliar decisões e dependências concretas, sem acionar uma auditoria ampla em edições triviais.
license: Apache-2.0
---

# Revisão de arquitetura do Git Compose

Leia a mudança, [overview](../../../docs/architecture/overview.md), [ADRs](../../../docs/architecture/adr/README.md) e apenas as [pendências](../../../docs/architecture/pending-decisions.md) pertinentes. Distinga decisão aceita, detalhe proposto e comportamento realmente implementado.

Rastreie as dependências e a autoridade do estado. O Core pode receber portas pequenas, mas não importar HTTP, SQL, GitLab ou frameworks. CLI deve compor sem PostgreSQL, servidor ou Docker. Não peça camadas extras por simetria; exija uma necessidade concreta para abstrações.

Para estado compartilhado, identifique qual ref/versão Git é canônica, o que é projeção/cache e como ocorre recuperação. Procure edições concorrentes em banco e Git, promoção baseada em cache antigo e alegações de atomicidade que não correspondam às capacidades do remoto.

Para promoção, examine propriedade do destino, CAS com SHA esperado explícito, vínculo à versão da definição, preservação prévia de objetos, retentativas e falhas de resposta. Um lock local/SQL não coordena outras instalações; um lease de destino não torna definição e publicação uma transação multi-ref.

Para execução, verifique snapshot fixo, base explícita, fontes ordenadas de um repositório, reconstrução do zero, isolamento e tratamento de ausência/conflito. Confirme que a mudança não introduz builds/deploys ou escrita nas fontes.

Entregue achados acionáveis ligados à evidência da mudança, seu efeito e uma correção proporcional. Quando não houver defeito, registre a conclusão e os riscos ainda não verificados. Proponha atualização de ADR/pendência somente quando a alteração realmente modificar uma decisão; não reabra decisões aceitas sem motivo.

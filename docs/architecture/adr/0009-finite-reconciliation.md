# ADR-0009 — Reconciliação finita antes do acompanhamento contínuo

- Status: aceito e implementado no primeiro incremento da etapa 3
- Data: 2026-11-05
- Resolve parcialmente: D-07; mantém promoção manual e retenção sem GC

**Evolução:** o [ADR-0011](0011-automatic-publication.md) acrescenta promoção automática opt-in à reconciliação. O contrato original abaixo descreve o escopo entregue antes dessa política.

**Evolução MR:** o [ADR-0012](0012-merge-request-evidence.md) acrescenta evidências opcionais de integração; mantém bloqueio por fonte ausente e remoção explícita. As menções a MR futuro abaixo registram o escopo original deste ADR.

**Evolução de remoção:** o [ADR-0013](0013-integrated-source-removal.md) permite remoção opt-in de fontes integradas e `sources: []`. Menções ao bloqueio obrigatório e remoção futura abaixo registram o contrato anterior.

## Contexto

Preparação manual e promoção já usam o controle Git canônico. Um job agendado precisa distinguir entradas novas de uma candidata que já existe, sem duplicar revisões a cada execução nem publicar mudanças automaticamente. A ausência de uma fonte exige evidência, não remoção implícita.

## Decisão

Adicionar `reconcile`, uma única rodada por composição compartilhada, no mesmo Composition Core usado pela CLI. O comando recebe configuração, alias do repositório e ID da composição, com os formatos e timeout dos comandos compartilhados: texto ou JSON e `5m` por padrão, configurável e positivo. Não há loop, intervalo, backoff nem retry automático de escrita; o agendamento pertence ao CI ou ao usuário.

Consultar refs exatas da base e das fontes. Comparar versão e digest da definição e vetor ordenado de nomes/SHAs com as revisões canônicas. Um snapshot já preservado é reutilizado após validar sua tag e metadados; uma revisão pronta tem preferência sobre checkpoints do mesmo snapshot. Entre revisões do mesmo estado, escolher por `finishedAt` e depois ID. Não criar tag, commit de merge ou atualização de controle nesse caso.

Entradas novas passam pela captura verificada já existente, com até três tentativas de leitura/fetch. Reavaliar a deduplicação após essa captura, pois as refs podem ter mudado desde a consulta inicial. Reconstruir da base capturada e preservar sucesso ou primeiro conflito com o CAS atômico da etapa 2. Duas execuções concorrentes podem compor, mas somente uma grava na versão esperada. A perdedora retorna 4; a próxima execução explícita consulta o remoto novamente. Não promover nem adotar destinos.

Para diagnóstico, selecionar uma revisão de referência da mesma composição por `finishedAt`, com desempate por ID, e informar esse ID e os SHAs comparados. Relógios de instalações distintas podem divergir: essa seleção é uma referência determinística, não uma ordem canônica de escritas nem prova do último estado das fontes. Ela nunca decide elegibilidade de promoção ou remoção de fontes. Na reutilização, conservar o contexto Git e os metadados de merge da revisão original; o relatório local registra a nova observação dos mesmos inputs.

Com objetos disponíveis, ancestralidade entre SHA anterior e atual distingue avanço de divergência; não identifica sua causa. Objeto ausente resulta em `unknown`. Falha ao recuperar uma tag/metadados de referência interrompe a rodada; não vira evidência de ausência nem é ignorada para forçar outra revisão.

Base ou fonte ausente após consulta bem-sucedida bloqueia a rodada, sem escrita remota. Para uma fonte ausente, comparar seu SHA da revisão de referência com a base disponível: `integrated` quando ancestral, `unproven` quando não é ancestral, `unknown` sem evidência suficiente. Ausência de ancestralidade não descarta integração por squash/rebase. Mesmo `integrated` exige edição humana da definição; não remover fontes nem alterar revisões preservadas. Falha de transporte é erro operacional, não exclusão.

O relatório local v1 ganha `reconciliation`, com indicador de reutilização, revisão de referência, instante/entradas observadas e evidências por entrada. Esse campo é removido antes da preservação; JSON compartilhado v1 e revisões anteriores permanecem compatíveis. SHAs vazios identificam entradas ausentes em `reconciliation.observedInputs`; uma observação parcial não preenche `snapshot` nem é preservada como revisão. O diretório de cada rodada é exclusivo e permanece disponível, sem coleta automática.

## Consequências e limites

O runner pode agendar preparações idempotentes sem servidor, banco ou credencial de API. Reutilização ainda lê o controle e recupera objetos/metadados da revisão; não é um modo offline. O workspace de uma revisão reutilizada é de transporte, sem checkout nem merge de conflito aberto; a resolução segue a restauração explícita do checkpoint.

Uma observação Git não é leitura global atômica das branches, e fontes podem mudar depois dela. A promoção manual continua selecionando explicitamente um snapshot preservado, conforme o ADR-0007; o diagnóstico da rodada não modifica a elegibilidade de revisões antigas. Tags adulteradas e controle concorrente exigem reconciliação, sem força cega.

Na entrega deste incremento, polling contínuo e jitter/backoff ficaram pendentes; foram acrescentados separadamente no [ADR-0010](0010-local-continuous-reconciliation.md), mantendo `reconcile` finito. Agrupamento de várias composições, integração com MR, promoção/remoção automáticas e GC continuam pendentes. Não declarar a etapa 3 inteira concluída. Testes bare não comprovam permissões, transporte ou configuração de um provedor real.

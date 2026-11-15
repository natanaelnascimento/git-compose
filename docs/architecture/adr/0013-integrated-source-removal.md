# ADR-0013 — Remoção opt-in de fontes ausentes integradas

- Status: aceito e implementado no quinto incremento da etapa 3
- Data: 2026-11-15
- Resolve: política de remoção de D-07; complementa os ADRs 0006, 0007, 0009 e 0012

## Contexto

Uma fonte integrada e excluída continua bloqueando a composição, mesmo quando a integração foi comprovada. Automatizar sua retirada exige consentimento canônico, evidência ligada ao snapshot e uma nova versão da definição. A referência diagnóstica escolhida por relógio não estabelece a ordem de escrita e não pode autorizar essa mudança.

## Decisão

`share --missing-source block|remove-integrated` registra `missingSourcePolicy` no registro compartilhado da definição, independente de `mode`. O padrão é `block`; omitir a flag numa edição restaura esse padrão. O valor vazio histórico equivale a bloqueio e é omitido no JSON. Valores desconhecidos falham na CLI e na leitura do controle/revisões. O YAML de definição não recebe política.

Em `reconcile` e `watch`, `remove-integrated` permite retirar **somente fontes ausentes** após consulta Git bem-sucedida. A base deve estar disponível. Exigir pelo menos uma revisão preservada da **versão e digest vigentes** e conferir todas elas, inclusive checkpoints: todo SHA conhecido de cada fonte ausente precisa estar integrado à mesma base capturada. Restaurar e validar tags/metadados antes de usar seus snapshots. Não selecionar apenas uma revisão por horário. Falta de snapshot da versão atual, objeto, prova ou API necessária mantém bloqueio e saída 4, sem retirar parcialmente as fontes comprovadas.

A prova é ancestralidade Git do SHA da fonte contra a base, ou evidência MR correlacionada segundo o ADR-0012: mesmo projeto e branches, head preservado exato e resultado merge/squash ancestral da base. A política explícita autoriza usar essa prova para a transição; `block` continua usando MR apenas como diagnóstico. Falha de API não substitui prova ausente; nenhuma credencial ou corpo de erro passa ao controle. Todos os snapshots devem passar, inclusive quando MRs distintos comprovam SHAs distintos.

Reconsultar o vetor original, exigindo as mesmas ausências e SHAs. Capturar os objetos das branches remanescentes e comparar novamente com esse vetor reduzido, inclusive a base da prova. Mudança provoca `snapshot_changed` sem escrita da definição. Manter a ordem relativa das fontes restantes e renumerar posições.

Construir em memória uma nova definição com versão igual ao ID da execução, conservar destino, modo e política, e reconstruir candidata desde a base. Preservar **definição nova, candidata/checkpoint e tag em um único push atômico com CAS do controle original**. Falha de composição operacional não publica a definição reduzida; conflito preservável grava a nova definição com seu checkpoint e não promove. Perdedor de CAS não repete o push. Resultado desconhecido exige `inspect`, como nas demais escritas.

Permitir `sources: []` explícito em definições locais e compartilhadas; campo ausente/nulo continua inválido. Uma composição sem fontes tem snapshot apenas da base, nenhuma etapa e resultado commit/tree da base. Isso permite retirar a última fonte sem inventar uma fonte artificial. Reconciliação reutiliza essa revisão e acompanha avanços da base. Revisões/checkpoints antigos permanecem intactos e restauráveis. Não reusar resoluções da versão anterior.

Promoção permanece uma segunda operação segundo `mode`. No modo manual, conservar publicação anterior; no automático, usar as verificações e CAS do ADR-0011 sobre a candidata reduzida. Falha de promoção mantém a nova definição e a candidata preservadas. Resultado já publicado continua sem avanço artificial dos metadados.

O relatório local contém `reconciliation.sourceRemoval`: estado `blocked`, `failed` ou `preserved`, versões anterior/proposta, nomes retirados e prova por revisão/SHA, incluindo MR quando necessário. `preserved` confirma a transição de definição/candidata, não promoção. `failed` pode ter resultado remoto inconclusivo; consulte `inspect`. O bloco é retirado antes da preservação. O controle Git mantém a transição de definição em seu histórico; revisões conservam suas definições e objetos originais. Conserve relatórios se precisar da auditoria detalhada das consultas externas.

## Consequências e limites

O controle continua schema v1, com campo novo opcional; clientes antigos o recusam. Atualize todas as instalações antes de ativar. Desativar não remove revisões históricas com esse campo nem restaura compatibilidade. Clientes antigos também recusam definições sem fontes. Definições/revisões antigas sem política continuam legíveis pelos novos clientes; o digest delas não muda.

Ativar ou editar uma política cria nova versão: execute `prepare` ou reconcilie enquanto as fontes ainda existem para preservar seu snapshot. Se já foram excluídas sem snapshot da versão vigente, use edição manual por `share` após inspecionar as evidências. Não há fallback para snapshots de outra versão.

A prova cobre os SHAs preservados conhecidos, não commits nunca capturados. Não é possível reconstruir a última ponta de uma branch apagada a partir de sua ausência. Ao optar pela política, o operador aceita esse limite. Consulta/fetch/CAS não bloqueiam as fontes: uma branch pode reaparecer após a última observação. Remoção é da definição, nunca exclusão de uma branch remota. Uma decisão gravada não é desfeita automaticamente por mudanças posteriores; reintroduza a fonte por `share` quando necessário.

Todos os snapshots da versão são conferidos, respeitando o timeout total; grande histórico ou API lenta pode impedir a rodada, sem prova parcial. Não há GC, cache de API ou expansão da prova para heads incompatíveis. Servidor, eventos/webhooks e frontend permanecem futuros. Testes Git bare e HTTP locais não validam ACLs ou proteção de um GitLab real.

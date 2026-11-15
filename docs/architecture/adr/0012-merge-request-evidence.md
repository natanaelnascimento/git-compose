# ADR-0012 — Evidência opcional de integração por merge request

- Status: aceito e implementado no quarto incremento da etapa 3
- Data: 2026-11-15
- Resolve parcialmente: D-07 e credenciais de leitura MR de D-09; complementa os ADRs 0005 e 0009

**Evolução de remoção:** o [ADR-0013](0013-integrated-source-removal.md) permite remoção opt-in de fontes integradas e `sources: []`. Menções ao bloqueio obrigatório e remoção futura abaixo registram o contrato anterior.

## Contexto

Ancestralidade do SHA preservado da fonte contra a base não comprova uma integração por squash ou rebase. Um MR com nome de branch igual também não basta: a branch pode ter sido reutilizada, o MR pode vir de um fork ou apontar para outra base. A evidência deve explicar uma ausência sem autorizar remoção ou publicação.

## Decisão

Adicionar uma porta opcional `MergeRequestProvider` consumida por `Reconcile`. O primeiro adaptador é GitLab Self-Managed, somente leitura de API v4. O Core não importa HTTP nem GitLab. A configuração local v1 aceita `repositories[].gitlab` com `url`, `project` e `tokenEnvironment` opcional. O YAML de definição e o controle/revisões compartilhados não mudam. Clientes antigos recusam o novo campo local; não compartilhar essa configuração com eles.

A URL exige HTTPS, sem credenciais, query ou fragmento, e pode conter prefixo de instalação. `project` é o caminho com namespace, inclusive subgrupos. Host/projeto devem corresponder ao remoto Git do catálogo. Remotos HTTPS também precisam corresponder à origem e ao prefixo da URL; SSH pode usar outra porta, mas exige o mesmo hostname e caminho do projeto. Aliases de SSH, hostname SSH separado e IDs numéricos de projeto ficam fora deste incremento. Remotos locais continuam funcionando sem integração. Não inferir um provedor pela hospedagem do próprio Git Compose.

O token é consultado na variável de ambiente nomeada em `tokenEnvironment`, apenas ao buscar metadados, e enviado em `PRIVATE-TOKEN`. Sem essa referência, usar acesso anônimo para projetos públicos. Variável configurada mas ausente não provoca fallback anônimo. Usar credencial de leitura da API limitada ao projeto; não modificar o mecanismo de autenticação Git. Nunca gravar o token, URLs de resposta, títulos ou corpos de erro em relatórios/logs. A confiança TLS segue o sistema; não há opção para desativar verificação. Redirecionamentos são recusados, inclusive para o mesmo host.

Consultar MR somente para fonte ausente, com SHA anterior preservado, base disponível e integração ainda não comprovada por Git. Primeiro resolver `/projects/:path`, conferindo ID e `path_with_namespace`. Listar MRs com `state=merged`, `scope=all`, `source_branch` e `target_branch` exatos. Conferir estado, `merged_at`, nomes e IDs do projeto, da origem e do destino na resposta; rejeitar forks. A API define `sha` como o SHA do head do diff. O Core exige igualdade com o SHA preservado da fonte e verifica se `merge_commit_sha` ou `squash_commit_sha` é ancestral da base capturada. Não buscar SHAs arbitrários informados pela API. Objeto indisponível ou metadados insuficientes são inconclusivos. Rebase que mudou o head para outro SHA não comprova o snapshot antigo neste contrato.

Resultados ficam em `reconciliation.changes[].mergeRequests`, com instante da consulta, estado e MRs correlacionados (projeto, número e SHAs). Estados: `integrated` com prova de ancestralidade do resultado; `unproven` quando resultados conhecidos não pertencem à base; `unknown` quando faltam resultados/objetos; `not_found` quando a consulta completa não retorna MR com o head preservado; `unavailable` para falha, resposta inválida ou busca incompleta. `integration` pode passar a `integrated` por essa prova, mas a fonte continua `missing`, a rodada continua bloqueada com saída 4 e não escreve refs. Não reclassificar ausência de prova como fonte não integrada.

Limites: 5s por requisição, 10s por busca de uma fonte, respeitando também o timeout/cancelamento da rodada; até cinco páginas de 100 MRs e 2 MiB por resposta. Não seguir `Link`: avançar páginas locais, verificando `X-Next-Page`, quando presente. Página cheia sem esse header exige conferir a próxima; busca que exceda o teto é incompleta e não retorna prova parcial. Sem retry de HTTP; 401/403/404/429/5xx, timeout próprio ou JSON inválido tornam a evidência indisponível, conservando o diagnóstico Git e o bloqueio. Cancelamento ou timeout da rodada encerra o caso de uso com seu código habitual. `watch` consulta novamente na próxima rodada de ausência, sem cursor nem cache de API.

## Consequências e limites

Instalações com e sem API compartilham a mesma definição e as mesmas regras de promoção. MR é diagnóstico local, não autoridade canônica, aprovação de CI ou sinal para remover fontes. A API não é consultada em composições completas, inclusive no modo automático. Remoção continua exigindo edição explícita por `share`, nova versão e nova candidata. Remoção automática e webhooks continuam pendentes.

Testes HTTP locais verificam contrato, paginação, correlação, limites, redirecionamento, cancelamento e redação de erros; testes Git bare verificam squash/rebase, ancestralidade, snapshot e preservação de refs/publicação. Isso não valida uma instalação GitLab real, seu proxy, suas permissões ou proteções de tags/push.

Referências: [MRs do projeto e campos de resposta](https://docs.gitlab.com/api/merge_requests/#list-project-merge-requests), [projeto por caminho](https://docs.gitlab.com/api/projects/#get-a-single-project) e [autenticação REST](https://docs.gitlab.com/api/rest/authentication/).

# Modelo de domínio e fluxo de composição

Modelo do produto completo. Composição local, revisões compartilhadas, retomada local e promoção manual estão implementadas nos [contratos local](../deployment/local.md) e [compartilhado](../deployment/collaboration.md). Reconciliação finita/contínua e promoção automática opt-in estão implementadas no [contrato de reconciliação](../deployment/reconciliation.md). Evidência MR opcional e local está implementada no [ADR-0012](adr/0012-merge-request-evidence.md); remoção opt-in de fontes integradas está implementada no [ADR-0013](adr/0013-integrated-source-removal.md).

## Entidades

| Conceito | Significado |
| --- | --- |
| Installation | Configuração local ou servidor com catálogo de vários repositórios |
| Repository | Identidade estável, remoto de código e referência à coordenação; alias local não basta para identidade compartilhada |
| CompositionDefinition | ID estável, repositório único, base, lista ordenada de fontes, destino e políticas; versão compartilhada por commit/ref |
| InputSnapshot | Versão/digest da definição, nomes e SHAs completos da base e fontes na ordem, algoritmo de hash do repositório, instante de observação |
| CompositionRun | ID globalmente único, snapshot fixo, workspace exclusivo, estado e etapas com entradas/saídas |
| ConflictCheckpoint | Posição conflitante, último commit válido, SHA conflitante, caminhos não mesclados e identidade do snapshot |
| Resolution | Ref temporária e commit de merge validado para um checkpoint específico |
| Revision | Registro preservado com snapshot, resultado, tree SHA, etapas/resoluções e refs duráveis dos objetos |
| Publication | Destino gerenciado, revisão promovida, ponta anterior esperada e evidência da escrita remota |

Registrar também versão do Git, estratégia/opções de merge, identidade e datas dos commits gerados para explicar diferenças entre reconstruções. Um digest de entradas ajuda deduplicação, mas não é automaticamente o ID global da revisão: conteúdo pode mudar por resolução e metadados de commit. Não assumir que todo SHA tem 40 caracteres.

## Compor um snapshot

1. Validar identidade do repositório, definição e refs de branches exatas. Rejeitar duplicatas, base nas fontes e destino sobreposto às entradas ou à coordenação.
2. Resolver base e fontes no remoto, buscar os objetos necessários e verificar que os SHAs capturados estão presentes. Se o remoto avançar ou deixar de servir o objeto, reiniciar captura com limite; nunca mesclar silenciosamente outro SHA.
3. Criar workspace limpo e isolado no SHA da base. Não partir da candidata anterior ou da branch publicada.
4. Para cada fonte na ordem declarada, executar merge convencional `--no-ff` do SHA capturado e registrar entrada/saída. Quando a fonte já é ancestral, registrar etapa sem mudanças; Git não cria merge adicional nesse caso.
5. Na primeira falha, parar e produzir diagnóstico. Em conflito, guardar o checkpoint e os caminhos conflitantes, inclusive nomes com espaços ou caracteres especiais.
6. Em sucesso, registrar commit de resultado e tree SHA. `compose` produz relatório local; `prepare` preserva a revisão/checkpoint, enquanto `promote` é uma ação manual separada.

Mudar a base, o nome/ordem de uma fonte, políticas relevantes ou qualquer SHA produz outra candidata. Inputs iguais não garantem commit SHA igual: datas, identidade, Git, atributos e estratégias influenciam o resultado. Reexecução deve ser explicável; uma revisão preservada é recuperada pelos objetos originais.

## Estados

```mermaid
stateDiagram-v2
  [*] --> Capturing
  Capturing --> Composing: snapshot disponível
  Capturing --> Blocked: entrada ausente ou indefinida
  Capturing --> Failed: erro operacional
  Composing --> AwaitingResolution: conflito
  Composing --> Ready: todas as fontes aplicadas
  Composing --> Failed: erro operacional
  AwaitingResolution --> Composing: resolução validada para o snapshot
  AwaitingResolution --> Stale: entradas/definição alteradas
  Ready --> Preserved: objetos e metadados ancorados
  Preserved --> Published: promoção com CAS
  Preserved --> Stale: elegibilidade mudou
```

`Published` é um evento/registro da promoção, não uma afirmação de que a branch nunca mais mudará. Uma composição pode ter uma revisão publicada e outra candidata em qualquer estado. Falha na promoção mantém a revisão preservada e a publicação anterior. `Stale` preserva o trabalho para inspeção; não o promove automaticamente.

## Resolução manual de conflitos

Suponha `B + F1 + F2 + F3`, com conflito em `F2`. A branch temporária de resolução nasce em `M1`, último resultado válido após `F1`. O desenvolvedor faz merge do **SHA capturado de F2** nessa branch, resolve os arquivos e conclui um commit de merge. Não resolve na branch de F2 nem na branch publicada.

Contrato implementado para retomada: commit tem exatamente dois pais, primeiro `M1`, segundo o SHA capturado de `F2`; não há commits extras; objetos pertencem ao repositório esperado; checkpoint e versão da definição coincidem; o merge foi concluído. A ferramenta importa o resultado e continua com `F3`. Essa validação comprova estrutura e compatibilidade do snapshot, não a correção funcional da resolução humana.

O [ADR-0008](adr/0008-checkpoint-resolution.md) escolhe importação de um repositório local e revalida o snapshot/versão antes de continuar. Sem expiração automática, branch temporária remota ou aceitação de histórico extra. Um snapshot alterado exige nova candidata; reutilização de resolução e `git rerere` ficam para depois.

## Branch alterada ou excluída

Comparar SHAs detecta mudança. Com objetos disponíveis, ancestralidade entre antigo e novo separa avanço de divergência/reescrita; não identifica com certeza se houve rebase ou force push. Sem o objeto antigo, registrar análise inconclusiva.

Quando uma fonte não aparece em consulta remota bem-sucedida, testar se o último SHA conhecido é ancestral da base relevante. Metadados de MR podem acrescentar evidência em casos squash/rebase, se associados ao snapshot e se o resultado estiver integrado à base. MR marcado como merged para outra base não basta. Ausência de evidência não autoriza descartar a fonte.

Preservar a última revisão, informar `integrated`, `missing` ou `unknown` com a evidência e aplicar a política da definição. Remoção aceita altera a definição de forma versionada e gera outra candidata. Exclusão da própria base bloqueia a candidata. Erro de autenticação/rede não se classifica como exclusão.

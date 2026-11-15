# ADR-0006 — Contrato do primeiro comando local

- Status: aceito e implementado no escopo da etapa 1
- Data: 2026-11-04

**Evolução em 2026-11-05:** o escopo original abaixo é detalhado pelos [ADR-0007](0007-shared-revisions-and-atomic-promotion.md) e [ADR-0008](0008-checkpoint-resolution.md), que fecham D-02/D-03/D-04/D-06 para colaboração e promoção manual. Políticas automáticas permanecem futuras.

**Evolução de remoção:** o [ADR-0013](0013-integrated-source-removal.md) permite remoção opt-in de fontes integradas e `sources: []`. Menções ao bloqueio obrigatório e remoção futura abaixo registram o contrato anterior.

## Contexto

O primeiro incremento precisa compor e diagnosticar com Git real antes de introduzir escrita remota. D-01 deixou versões e formato da CLI abertos; os exemplos `draft-1` não eram contratos de parser. D-05 precisa de uma política mínima de relatório e workspace sem antecipar SQLite ou coleta automática.

## Decisão

Go mínimo 1.26, Git mínimo 2.39, comando `git-compose compose` e flags da biblioteca padrão. O comando atual não demanda Cobra; HTTP/Chi e Node permanecem decisões de seus adaptadores. Go 1.26 é uma linha suportada na implementação; Git 2.39 fornece estratégia `ort`, formato SHA-256 e as opções de fetch usadas. Linux/macOS são os alvos iniciais por exigirem cancelamento de grupo de processos; Windows é recusado. Validação executada em Linux com Go 1.26.10 e Git 2.52.0.

YAML usa `go.yaml.in/yaml/v3` v3.0.4, com campos conhecidos, rejeição de duplicatas/documentos extras e limite de 1 MiB. Evitar um parser YAML próprio. Catálogo e definição usam `schemaVersion: 1`; campos de políticas/publicação do rascunho não são aceitos nem ignorados. O [contrato local](../../deployment/local.md) é a referência de campos, flags e códigos de saída.

Cada execução usa repositório próprio em `<stateDirectory>/runs/<id>/repository`, nunca cache compartilhado ou worktree do usuário. Identidade dos commits gerados é `Git Compose <git-compose@localhost>` e a data é fixada no início da execução. Snapshot guarda digest da definição local, algoritmo de objetos e SHAs exatos; até três capturas verificam a corrida consulta/fetch. Isso não estabelece uma leitura transacional global das branches.

Relatórios JSON v1 são arquivos locais privados. O padrão conserva o repositório para inspeção; flags permitem removê-lo no sucesso ou sempre, sem remover relatórios. Estado exige marcador próprio e recusa symlinks; a limpeza automática alcança somente o repositório da execução criada. Não há GC nem preservação remota de revisão neste incremento.

Configuração Git é controlada, sem hooks, fsmonitor, assinaturas ou drivers/filtros externos. Para manter autenticação existente, apenas `credential.*` e `http.*` globais são importados no transporte. Configuração do checkout e variáveis `GIT_*` herdadas não participam; mecanismos SSH/proxy do ambiente continuam disponíveis. Erros não expõem stderr bruto do Git.

## Alternativas e consequências

- Cobra adicionaria dependência sem necessidade no único comando atual; pode ser reavaliado quando a interface crescer.
- SQLite não acrescenta valor ao relatório de uma execução; arquivos e repositórios independentes simplificam concorrência local e inspeção, ao custo de disco.
- Remover todo workspace por padrão economizaria disco, mas perderia a inspeção do resultado; a retenção é explícita e não promete backup.
- Permitir configuração Git arbitrária aproximaria o comportamento da máquina do usuário, mas permitiria executar scripts. Projetos dependentes de filtros/drivers externos podem ter comportamento diferente; LFS/submódulos não são materializados.

Esta decisão fecha apenas a parte local de D-01 e a política mínima de arquivos de D-05. D-02, D-03, D-04 e D-06 continuam obrigatórias antes de compartilhamento, retomada ou publicação. Nenhuma escrita remota foi implementada.

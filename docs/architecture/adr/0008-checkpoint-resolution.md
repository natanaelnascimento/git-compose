# ADR-0008 — Resolução local ligada ao checkpoint preservado

- Status: aceito e implementado na etapa 2
- Data: 2026-11-05
- Resolve: D-04

## Decisão

Preservar o primeiro conflito como revisão de estado `awaiting_resolution`, com definição, vetor de SHAs, posição, caminhos e último commit válido. A tag dessa revisão ancora todos os objetos necessários. O checkpoint continua disponível após limpeza do workspace, sem exigir uma branch temporária remota.

O desenvolvedor cria uma branch temporária no último commit válido em um clone local sob seu controle e faz merge do SHA da fonte conflitante. Pode também concluir o merge já aberto no workspace da execução. A ferramenta não faz merges, resets ou limpeza no checkout do usuário. A resolução humana é uma ação externa explícita; não habilita scripts de aplicações na composição automatizada.

`resume` recebe ID do checkpoint, caminho do repositório local de resolução e SHA completo do commit. Em repositório exclusivo, recupera a revisão e revalida a definição atual e os SHAs remotos de base/fontes. Mudança de versão, base, fonte, ordem ou SHA invalida a resolução; uma falha de acesso não vira autorização para reutilizar objetos antigos. Ausência de branch continua identificada e não remove fonte.

O commit importado precisa ter **exatamente dois pais**, nesta ordem: último commit válido e SHA capturado da fonte conflitante. Commit comum, squash, octopus, pais invertidos ou commits extras entre checkpoint e resolução são recusados. A validação confere estrutura, não correção funcional: alterações humanas adicionais dentro do merge são aceitas e ficam registradas na árvore preservada. A ferramenta não executa testes do projeto composto.

Após checkout privado da resolução, a execução continua na fonte seguinte do mesmo snapshot. Outra falha/conflito para novamente. O novo resultado recebe novo ID/tag; `parentRevision` vincula a execução ao checkpoint anterior. O checkpoint original permanece inalterado. Datas de merges automáticos seguem a data fixada na execução original; identidade e conteúdo da resolução humana estão no objeto importado. O relatório da retomada registra a versão atual do Git; o checkpoint mantém a versão do trecho anterior.

Não há expiração automática, coleta de resoluções ou reutilização com `rerere`. Upload por branch remota temporária, ACLs específicas e outros formatos de histórico ficam para incrementos futuros. A retenção sem GC e as proteções remotas seguem o [ADR-0007](0007-shared-revisions-and-atomic-promotion.md).

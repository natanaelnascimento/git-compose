# ADR-0003 — Preservação, promoção e coordenação otimista

- Status: aceito quanto aos invariantes; protocolo multi-ref pendente
- Data: 2026-11-04

**Evolução em 2026-11-05:** o escopo original abaixo é detalhado pelos [ADR-0007](0007-shared-revisions-and-atomic-promotion.md) e [ADR-0008](0008-checkpoint-resolution.md), que fecham D-02/D-03/D-04/D-06 para colaboração e promoção manual. Políticas automáticas permanecem futuras.

## Contexto

Homologação precisa permanecer numa revisão estável enquanto outra é preparada. Reconstruir do zero pode gerar um histórico sem descendência da publicação anterior. Duas instalações podem tentar atualizar o mesmo destino; um lock local ou SQL não protege contra a outra.

## Decisão

Separar candidata, revisão preservada e promoção. Uma revisão contém metadados e refs duráveis para os SHAs da base, fontes, resoluções e resultado, incluindo tree SHA. A branch de publicação é configurável, por exemplo `compose/hml-01/financeiro`. Publicação manual e automática usam o mesmo protocolo; o modo manual é o padrão conservador proposto.

Gerenciar apenas destinos registrados para uma identidade de repositório/composição, com validação de propriedade remota e ponta esperada. Prefixo de branch não prova propriedade. Colisão com branch de usuário ou com base/fontes/metadados deve falhar. Adoção de destino existente demanda fluxo explícito a definir; não inferir adoção pelo nome.

Atualizar refs com comparação e troca (CAS). Para substituir a branch gerenciada, usar a forma explícita `--force-with-lease=<ref>:<sha-esperado>`. Para criação, exigir ausência da ref. Não usar `--force`, refspec com `+` como substituto de CAS ou lease implícito baseado em remote-tracking refs que um fetch pode alterar. Ref divergente exige reconciliação.

Revisões recebem tags/refs únicas, criadas uma vez. Retentativa não move ref existente para outro objeto. Aplicação deve recusar alteração/exclusão dessas refs; proteção de tags/refs e permissões do provedor reforçam essa regra. Git permite mutação por usuários privilegiados: a garantia é operacional, não imutabilidade criptográfica absoluta.

## Ordem e falhas

Preservar objetos e metadados antes de promover. Se a preservação falhar, não publicar. Se a promoção falhar, manter a revisão preservada e a publicação anterior. Se o push tiver resultado desconhecido, consultar o remoto antes de repetir e distinguir sucesso próprio de mudança alheia. IDs globais e operações idempotentes evitam depender de sequência numérica local.

CAS de uma branch **não** garante atomicidade entre definição, registro de propriedade, revisão e destino. É obrigatório definir em D-03 como uma promoção valida a versão da definição e impede um cliente atrasado de publicar. Avaliar push multi-ref atômico com CAS se as refs estiverem no mesmo remoto, ou protocolo versionado de intenção/recuperação. Não anunciar transação distribuída entre remotos separados. Até fechar esse contrato, publicação concorrente/automática não está pronta para implementação.

## Alternativas e consequências

- Fast-forward obrigatório na saída impediria substituir algumas composições reconstruídas; append artificial mudaria a semântica escolhida.
- Força incondicional perderia trabalho concorrente; CAS exige tratar divergências como um estado normal.
- Locks de servidor podem economizar trabalho, mas não substituem CAS remoto.

Branch protegida pode recusar substituição mesmo com lease correto. Informar a incompatibilidade e a configuração necessária, sem desabilitar proteção automaticamente. A política de destino e credenciais deve restringir a escrita às refs gerenciadas.

Referências técnicas: [Git push e lease explícito](https://git-scm.com/docs/git-push), [proteção de branches no GitLab](https://docs.gitlab.com/user/project/repository/branches/protected/). A documentação do Git também descreve `--atomic`; a disponibilidade precisa ser verificada no remoto escolhido.

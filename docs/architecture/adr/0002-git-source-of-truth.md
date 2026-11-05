# ADR-0002 — Git remoto como fonte da verdade compartilhada

- Status: aceito quanto à autoridade; layout e protocolo pendentes
- Data: 2026-11-04

**Evolução em 2026-11-05:** o escopo original abaixo é detalhado pelos [ADR-0007](0007-shared-revisions-and-atomic-promotion.md) e [ADR-0008](0008-checkpoint-resolution.md), que fecham D-02/D-03/D-04/D-06 para colaboração e promoção manual. Políticas automáticas permanecem futuras.

## Contexto

Máquinas locais, runner e servidor devem reconhecer a mesma definição e as mesmas revisões. Permitir editar uma cópia no banco e outra no Git sem uma autoridade clara cria split-brain e impede interoperabilidade.

## Decisão

Versionar definições e metadados das revisões no Git remoto de coordenação. Preservar no Git os objetos necessários para recuperar base, fontes e resultado. A branch publicada é a evidência do commit atualmente promovido; um campo em cache ou banco não substitui essa ref.

PostgreSQL mantém estado operacional do servidor: fila, tentativas, índices, projeções e futuras informações de acesso. Cache/SQLite local, se usado, também é derivado. Edição compartilhada grava primeiro no protocolo Git com versão esperada; o estado projetado acompanha o remoto. Um objeto local ainda não sincronizado é rascunho, não nova verdade compartilhada.

Não prescrever ainda pasta de metadados, branch de controle ou repositório de controle separado. D-02 decidirá o layout e a identidade das definições. A coordenação não deve disparar composição recursiva de suas próprias refs.

## Alternativas

- **Banco canônico:** simplifica consultas e transações do servidor, mas torna o servidor obrigatório para colaboração.
- **YAML só na máquina:** funciona para o primeiro ensaio local, mas não compartilha definições/revisões.
- **Git e banco editáveis independentemente:** rejeitado por ausência de uma regra confiável de reconciliação.

## Consequências

Git fica no caminho da colaboração; perda de conectividade permite inspeção local identificada como offline, mas não confirmação de publicação. Layout em um remoto separado melhora isolamento, mas complica preservação de objetos e atomicidade entre repositórios. Branch de controle no remoto de código facilita proximidade e possíveis pushes atômicos, mas exige permissões e proteção contra pipelines recursivos.

Eventos operacionais transitórios não precisam ser todos commits Git. A seleção do estado durável, retenção, backup e reconstrução de projeções deve ficar explícita antes do servidor. Ver D-02, D-03 e D-05 em [pendências](../pending-decisions.md).

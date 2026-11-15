# Primeiro incremento técnico — composição local inspecionável

**Status:** implementado no escopo da etapa 1. Build, testes e execução estão no [README](../../README.md); schema, flags, códigos de saída e retenção estão no [contrato local](../deployment/local.md). Decisões técnicas registradas no [ADR-0006](../architecture/adr/0006-local-cli-contract.md).

## Resultado útil

Uma CLI em Go lê uma configuração local e uma definição, resolve os SHAs remotos, reconstrói a composição em workspace isolado e entrega um relatório de sucesso ou conflito. Sem escrita remota, PostgreSQL, servidor, polling contínuo ou frontend. A execução manual valida o motor antes de introduzir colaboração e publicação.

## Entrada e saída

Entradas: catálogo local com vários repositórios, definição que referencia exatamente um deles, base e fontes ordenadas, diretório de estado e cópia opcional de relatório. Os [exemplos v1](../../examples/README.md) são aceitos pelo parser. `compose --config ... --definition ...` é o comando disponível; flags padrão e Go 1.26+/Git 2.39+ resolvem D-01 no escopo local.

Saída: relatório legível e JSON v1 contendo ID de execução, repositório, snapshot de nomes/SHAs, etapas, estado final, commit/tree do resultado quando houver e diagnóstico do primeiro conflito ou erro. Não inclui remoto, credenciais ou configuração completa. Códigos: 0 sucesso, 1 conflito, 2 entrada inválida, 3 falha operacional/bloqueio/timeout e 130 cancelamento.

Em conflito, a saída inclui último commit válido, posição/SHA da fonte e caminhos não mesclados. Não prometer retomada já nesta etapa. Um relatório local não é uma revisão compartilhada preservada; deixar claro seu tempo de vida e como inspecionar o workspace antes da limpeza.

## Sequência implementada

1. CLI com flags padrão, Go 1.26 e Git 2.39 mínimos; pacotes apenas para o caso de uso local.
2. Validação estrita do catálogo/definição e seleção de um único remoto por composição.
3. Adaptador Git com argumentos separados, refs exatas, erros tipados, cancelamento de processos filhos e configuração controlada, sem hooks, merge drivers ou filtros externos.
4. Captura, fetch e verificação dos objetos; até três tentativas quando refs mudam, distinguindo entrada ausente de remoto indisponível.
5. Repositório exclusivo a partir da base e merges `--no-ff` na ordem, interrompidos na primeira falha/conflito, preservando o checkout do usuário.
6. Relatório JSON/legível e retenção explícita do workspace, com limpeza limitada à execução.
7. Testes de domínio, CLI e integração com remotos bare temporários; comando real e limites documentados.

## Critérios de saída

- R-01, R-02, R-03, R-06 a R-09 e R-23 atendidos no escopo da CLI.
- Partes aplicáveis de R-31 e R-32 atendidas: isolamento, argumentos seguros, ausência de scripts e relatório explicável.
- Duas fontes sem conflito produzem árvore esperada e ordem de pais verificável; fast-forward vira merge commit e ancestral já integrado é registrado sem merge artificial.
- Duas execuções, inclusive para o mesmo repositório, não compartilham worktree/índice; base/fontes/remoto não recebem alteração.
- Conflito e falha de Git são distinguidos. Fonte posterior ao conflito não é aplicada.
- Ref ausente, rede indisponível, mudança durante fetch e entrada inválida produzem diagnóstico útil sem fallback para outro SHA.
- Checkout, índice e arquivos locais do usuário permanecem intactos; teste de cancelamento verifica processos/workspaces.
- Relatório e inspeção funcionam em instalação sem PostgreSQL, Docker ou credencial de API do GitLab.

## Trabalho deliberadamente posterior

O comando `compose` mantém o contrato exclusivamente local descrito nesta etapa. Preservação, retomada e promoção manual foram acrescentadas como comandos separados na etapa 2, conforme o [guia de colaboração](../deployment/collaboration.md). Na etapa 3, `reconcile` e `watch` acrescentam reconciliação finita e polling local, conforme o [contrato de reconciliação](../deployment/reconciliation.md). O [ADR-0011](../architecture/adr/0011-automatic-publication.md) acrescenta promoção automática opt-in à reconciliação; o [ADR-0013](../architecture/adr/0013-integrated-source-removal.md) permite remoção opt-in de fontes integradas e definição sem fontes.

# Primeiro incremento técnico — composição local inspecionável

**Status:** plano para a próxima tarefa; nenhuma funcionalidade foi implementada aqui.

## Resultado útil

Uma CLI em Go lê uma configuração local e uma definição, resolve os SHAs remotos, reconstrói a composição em workspace isolado e entrega um relatório de sucesso ou conflito. Sem escrita remota, PostgreSQL, servidor, polling contínuo ou frontend. A execução manual valida o motor antes de introduzir colaboração e publicação.

## Entrada e saída propostas

Entradas: catálogo local com vários repositórios, definição que referencia exatamente um deles, base e fontes ordenadas, diretório de estado/workspaces e destino de relatório. Os [exemplos](../../examples/README.md) ajudam a discutir a intenção; schema, comando e flags precisam ser definidos e documentados junto do primeiro parser.

Saída: relatório legível e versão estruturada contendo ID de execução, repositório, snapshot de nomes/SHAs, etapas, estado final, commit/tree do resultado quando houver e diagnóstico do primeiro conflito ou erro. Não incluir credenciais ou a configuração sensível completa. Documentar códigos de saída para sucesso, conflito, entrada inválida e falha operacional antes de estabilizar a interface de automação.

Em conflito, a saída inclui último commit válido, posição/SHA da fonte e caminhos não mesclados. Não prometer retomada já nesta etapa. Um relatório local não é uma revisão compartilhada preservada; deixar claro seu tempo de vida e como inspecionar o workspace antes da limpeza.

## Sequência de implementação

1. Escolher versão mínima de Go/Git e formato inicial da CLI (D-01). Criar apenas os módulos e pacotes necessários.
2. Validar catálogo/definição e selecionar um único remoto por composição; duas definições podem usar repos diferentes.
3. Implementar adaptador Git com argumentos separados, refs exatas, erros tipados, cancelamento e ambiente de execução controlado. Impedir hooks, merge drivers e filtros externos de executarem scripts de aplicações durante o fluxo.
4. Resolver nomes, buscar e verificar objetos, fixar snapshot. Limitar tentativas quando a ref mudar entre consulta e fetch; distinguir entrada ausente de remoto indisponível.
5. Criar workspace exclusivo a partir da base, aplicar fontes via `--no-ff` em ordem e interromper na primeira falha/conflito. Não tocar no checkout do usuário.
6. Produzir relatório e política explícita de preservação/limpeza do workspace. Conflitos e cancelamentos não podem remover arquivos fora do diretório gerenciado.
7. Adicionar testes de domínio e integração com remotos bare temporários; documentar o comando real e seus limites.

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

Preservação compartilhada, retomada de resolução, tags remotas, branch gerenciada, CAS remoto, políticas automáticas e polling entram nas etapas seguintes. Sua ausência nesta CLI deve ser explícita no README da entrega; não usar placeholders que simulem publicação.

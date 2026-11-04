# Operação local planejada

**Ainda não disponível:** não existe binário ou comando instalável nesta fundação. O objetivo imediato de implementação está em [first-increment.md](../development/first-increment.md).

## Dependências e configuração

O uso local terá um executável Go e Git CLI instalado, com acesso ao remoto por credenciais existentes do Git. Não exige PostgreSQL, servidor, Docker, token de API GitLab ou túnel para localhost. As versões mínimas serão definidas no primeiro código; Go será necessário para construir a partir da fonte, não para executar um binário já distribuído.

Configuração YAML local identifica vários repositórios, diretórios gerenciados e opções da instalação. A composição referencia um único repositório. Definições e revisões compartilhadas serão lidas do Git remoto de coordenação; exemplos locais nesta fundação não substituem esse contrato futuro.

Ver [exemplos](../../examples/README.md). Credenciais não são copiadas para arquivos compartilhados nem incluídas em relatórios. SQLite pode ser avaliado para cache/estado, sem torná-lo requisito antes de haver necessidade.

## Startup e execução propostos

1. Ler/validar configuração e definição; conferir Git disponível, caminhos gerenciados e permissões locais.
2. Confirmar identidade do remoto e resolver refs/objetos sem alterar checkout do usuário.
3. Criar workspace exclusivo e compor o snapshot fixo.
4. Entregar relatório e conservar ou limpar workspace conforme política explícita.

Falhas de rede, acesso ou disco interrompem a execução com diagnóstico; não fazem fallback para outra branch ou publicação. Um relatório obtido offline deve identificar a origem/idade do snapshot. Cancelamento encerra processos filhos e respeita os limites do workspace.

## Operação posterior

Polling configurável reconcilia base/fontes e definições, com backoff em erros; não precisa receber webhooks. Se existir modo de acompanhamento contínuo, o usuário pode pará-lo sem perder revisões já preservadas. Execuções manuais/automáticas utilizam o mesmo protocolo de publicação com CAS.

Uma interface web local poderá ser servida pelo executável Go com os ativos do frontend. Bind em loopback, sessão, origem/CSRF, abertura do navegador e ciclo de vida são decisões de D-09; não expor uma API local de escrita sem esse contrato. Isso não é pré-requisito da CLI.

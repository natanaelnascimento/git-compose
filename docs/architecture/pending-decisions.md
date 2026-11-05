# Decisões pendentes

As direções dos ADRs estão aceitas; as escolhas abaixo continuam abertas. As recomendações permitem planejar, mas não são contratos implementados. Uma pendência só bloqueia o incremento que dela depende.

| ID | Questão e alternativas | Direção de menor escopo e trade-off | Fechar antes de |
| --- | --- | --- | --- |
| D-01 (parcial) | HTTP padrão ou Chi; versões de Node e ferramentas web | CLI resolvida pelo [ADR-0006](adr/0006-local-cli-contract.md): Go 1.26+, Git 2.39+ e flags padrão. Avaliar HTTP e Node somente nos adaptadores futuros | Primeiro código de API/frontend |
| D-02 | Onde ficam definições/revisões: branch de controle no remoto de código, refs específicas ou repositório de controle separado | Preferir avaliar branch de controle no mesmo remoto pela proximidade/atomicidade potencial. Separação melhora ACLs, mas exige protocolo entre remotos e preservação dos objetos. Definir IDs globais, paths, schema, versionamento e prevenção de recursão de CI | Compartilhamento e publicação, etapa 2 |
| D-03 | Como coordenar definição, propriedade, revisão e promoção: push atômico multi-ref com CAS ou intenção versionada/recuperação | Testar capacidade do remoto e consistência da versão da definição. Definir aquisição do destino, candidatos concorrentes, fencing/geração, idempotência e falhas parciais. Não usar apenas lock SQL ou releitura antes do push | Qualquer publicação compartilhada, etapa 2 |
| D-04 | Resolução local vs branch temporária remota; nomes, ACLs e formato do merge aceito | Começar com merge de dois pais ligado ao checkpoint; transporte local reduz permissões, remoto facilita colaboração. Definir expiração, alterações extras e invalidação quando snapshot mudar | Retomada de conflito, etapa 2 |
| D-05 (parcial) | Persistência local futura, estado operacional SQL, retenção durável, backups e GC | Relatórios em arquivos e retenção por execução já definidos no ADR-0006, sem GC. Preservar revisão publicada e referências ativas. Quantificar limites de disco, logs e expiração antes de coleta automática; banco e objetos Git têm backups distintos | Preservação compartilhada, coleta automática e servidor |
| D-06 | Layout de refs/tags, prova de propriedade, autorização de adoção e proteções | Namespace e tags únicas são propostas, não prova de gestão. Criar vínculos verificáveis entre repositório, composição e destino. Preferir falhar em colisão. Identificar como preservar e servir cada objeto, inclusive resolução e metadados | Preservação/promoção, etapa 2 |
| D-07 | Valores de polling, timeouts, backoff e políticas de histórico/exclusão | Manual para promoção e preservar/bloquear em ausência como padrões propostos. Definir quais evidências MR são suficientes, quando exigir intervenção e como versionar remoção automática configurada | Reconciliação automática, etapa 3 |
| D-08 | Startup, migrações, recuperação e empacotamento do servidor | App inicia API/workers juntos após readiness do DB; um único responsável por migração, mecanismo a escolher. Definir shutdown, retomada de jobs, imagem de app, versão/digest PostgreSQL, volumes e health endpoints reais | Docker executável/servidor, etapa 4 |
| D-09 | Autenticação, autorização e credenciais em local web/servidor/runner | Credenciais existentes do Git para CLI; tokens opcionais de provedor fora do Git. Definir dono de execução, permissões por repo/destino, sessão/CSRF no loopback, TLS e validação de webhooks antes de exposição | Interface local, servidor e integrações |
| D-10 | Identidade visual, fontes, tokens e componentes finais | Usar a direção de bancada de composição em vez de catálogo de métricas. Validar telas com conteúdo real e acessibilidade antes de fixar cores/fontes; licença de ativos obrigatória | Frontend, etapa 5 |
| D-11 | Skills externas e ferramentas de testes web/Go | Skills próprias já descrevem o domínio. Avaliar externas por revisão imutável, licença e scripts; não instalar um pacote amplo só pelo nome. Selecionar testes web quando houver UI | Uso da skill/ferramenta correspondente |

## Itens já resolvidos nesta fundação

- Primeiro incremento implementado: contratos locais de D-01 e parte mínima de D-05 registrados no [ADR-0006](adr/0006-local-cli-contract.md). Os exemplos v1 agora são consumidos pela CLI; não há publicação ou definição compartilhada implementada.

- Repositório existente identificado: [natanaelnascimento/git-compose](https://github.com/natanaelnascimento/git-compose). Sua hospedagem no GitHub não altera a prioridade do adaptador opcional GitLab Self-Managed.
- Licença: Apache 2.0 já presente no commit inicial do repositório; preservada sem alteração. Não é necessário escolher uma nova licença para gerar esta documentação.
- Não é necessário provisionar servidor, escolher ambiente de homologação, obter token GitLab ou decidir todos os itens acima para começar a primeira CLI local.

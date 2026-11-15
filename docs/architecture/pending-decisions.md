# Decisões pendentes

As direções dos ADRs estão aceitas; as escolhas abaixo continuam abertas. As recomendações permitem planejar, mas não são contratos implementados. Uma pendência só bloqueia o incremento que dela depende.

| ID | Questão e alternativas | Direção de menor escopo e trade-off | Fechar antes de |
| --- | --- | --- | --- |
| D-01 (parcial) | HTTP padrão ou Chi; versões de Node e ferramentas web | CLI resolvida pelo [ADR-0006](adr/0006-local-cli-contract.md): Go 1.26+, Git 2.39+ e flags padrão. Avaliar HTTP e Node somente nos adaptadores futuros | Primeiro código de API/frontend |
| D-05 (parcial) | Persistência local futura, estado operacional SQL, retenção durável, backups e GC | Relatórios locais no ADR-0006; revisões compartilhadas sem GC e limite JSON de 8 MiB no ADR-0007. Definir capacidade, compactação, disco, logs, expiração e backups antes de coleta automática ou servidor; banco e objetos Git têm backups distintos | Coleta automática, maior capacidade e servidor |
| D-07 (parcial) | Expansão de evidências MR | [ADR-0009](adr/0009-finite-reconciliation.md) fixa a rodada finita; [ADR-0010](adr/0010-local-continuous-reconciliation.md) define `watch` local, intervalo de 30s, teto de backoff de 5m e jitter de 0.2, configuráveis por flags. [ADR-0011](adr/0011-automatic-publication.md) define promoção automática opt-in e bloqueio de histórico divergente/inconclusivo contra a revisão publicada. O [ADR-0012](adr/0012-merge-request-evidence.md) implementa diagnóstico MR correlacionado e conservador. O [ADR-0013](adr/0013-integrated-source-removal.md) define remoção opt-in com prova de todos os snapshots vigentes, CAS de definição/candidata e bloqueio conservador. Evidências que não correspondam ao head preservado continuam pendentes | Expansão da integração MR, etapa 4 |
| D-08 | Startup, migrações, recuperação e empacotamento do servidor | App inicia API/workers juntos após readiness do DB; um único responsável por migração, mecanismo a escolher. Definir shutdown, retomada de jobs, imagem de app, versão/digest PostgreSQL, volumes e health endpoints reais | Docker executável/servidor, etapa 4 |
| D-09 | Autenticação, autorização e credenciais em local web/servidor/runner | Credenciais existentes do Git para CLI; leitura MR via referência a variável de ambiente e HTTPS no [ADR-0012](adr/0012-merge-request-evidence.md), sem token no Git. Definir dono de execução, permissões por repo/destino, sessão/CSRF no loopback, TLS e validação de webhooks antes de exposição | Interface local, servidor e integrações |
| D-10 | Identidade visual, fontes, tokens e componentes finais | Usar a direção de bancada de composição em vez de catálogo de métricas. Validar telas com conteúdo real e acessibilidade antes de fixar cores/fontes; licença de ativos obrigatória | Frontend, etapa 5 |
| D-11 | Skills externas e ferramentas de testes web/Go | Skills próprias já descrevem o domínio. Avaliar externas por revisão imutável, licença e scripts; não instalar um pacote amplo só pelo nome. Selecionar testes web quando houver UI | Uso da skill/ferramenta correspondente |

## Itens resolvidos

- Primeiro incremento implementado: contratos locais de D-01 e parte mínima de D-05 registrados no [ADR-0006](adr/0006-local-cli-contract.md). Os exemplos v1 são consumidos pela CLI local e pelo registro compartilhado.

- Etapa 2: D-02, D-03 e D-06 fechadas no [ADR-0007](adr/0007-shared-revisions-and-atomic-promotion.md): mesmo remoto, controle canônico, tags duráveis e promoção manual atômica com CAS. D-04 fechada no [ADR-0008](adr/0008-checkpoint-resolution.md): resolução local de dois pais, snapshot revalidado e novo checkpoint sem reescrita. D-05 mantém todas as revisões sem GC; JSON limitado a 8 MiB, falhando antes de escrever quando excedido. Proteções e contratos de provedores ainda precisam de validação externa.

- Repositório existente identificado: [natanaelnascimento/git-compose](https://github.com/natanaelnascimento/git-compose). Sua hospedagem no GitHub não altera a prioridade do adaptador opcional GitLab Self-Managed.
- Licença: Apache 2.0 já presente no commit inicial do repositório; preservada sem alteração. Não é necessário escolher uma nova licença para gerar esta documentação.
- Não é necessário provisionar servidor, escolher ambiente de homologação, obter token GitLab ou decidir todos os itens acima para começar a primeira CLI local.

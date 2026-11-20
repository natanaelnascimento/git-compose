# ADR-0019 — Bancada web e sessão de operador

- Status: aceito e implementado no primeiro incremento da etapa 5
- Data: 2026-11-20
- Resolve: ferramentas web de D-01/D-11, acesso de operador web de D-09 e direção inicial de D-10

## Contexto

A API existente autentica máquinas por bearer e recusa Origin. A primeira interface
precisa inspecionar e promover sem expor a credencial de máquina ao JavaScript ou
criar outra autoridade sobre composições.

## Decisão

- React 19, TypeScript 5.9, Vite 7 e Node 24 LTS; npm e versões exatas no lockfile.
  Playwright/Chromium verifica fluxos e axe verifica acessibilidade automática.
  Fontes são do sistema, sem ativos externos. Código e testes ficam em `web/`.
- `web/static/` versiona a compilação de produção, incorporada pelo Go. Compilar o
  servidor a partir do checkout não exige Node. Docker recompila o frontend num
  estágio Node antes do Go. A CLI permanece independente do servidor/frontend.
- Interface opt-in por `web.enabled`, `publicOrigin` e `tokenEnvironment`. HTTP é
  permitido somente para origem de loopback; rede exige HTTPS por proxy que
  preserve Host. Forwarded/X-Forwarded-* não estabelecem confiança de origem.
- Um segredo web de operador com pelo menos 32 caracteres, distinto dos tokens de
  máquina/webhook, entra por ambiente. Login JSON limitado a 1 KiB, comparação por
  digest em tempo constante, até dez tentativas por minuto por processo. Não há
  cadastro, perfis por pessoa, OIDC ou promessa de auditoria individual.
- Sessões aleatórias em memória: até 128, expiração absoluta de oito horas, troca
  no login e revogação no logout/restart. Cookie HttpOnly, SameSite Strict,
  Path `/web/` e Secure com origem HTTPS. Nenhum segredo vai para Git, YAML de
  backup, URLs, localStorage ou sessionStorage.
- `/web/session` cria/consulta/exclui sessão. Rotas web exigem Host da origem
  configurada e recusam Origin divergente e Sec-Fetch-Site cross-site. Escritas
  exigem Origin exata; após login exigem também `X-CSRF-Token` da sessão.
- `/web/api/v1/…` usa o mesmo handler de casos da API de máquina: mesmos escopos,
  fila SQL, idempotência, inspeções e protocolo CAS. `/v1/…` continua aceitando
  somente bearer sem Origin; cookie web não autoriza acesso a essas rotas.
- App estático em `/`, assets em `/assets/`; sem listagem de diretórios ou fontes
  TypeScript. CSP restringe scripts/estilos/conexões à própria origem, sem inline,
  frames ou objetos. Dados/sessão/HTML usam no-store; assets com hash usam cache
  imutável. Não há CORS ou scripts/fontes externos em runtime.
- Bancada mostra composição autorizada, base, fontes ordenadas, snapshot da revisão
  selecionada, publicada/candidata, diferenças de entradas, conflitos e pedidos.
  Ordem visual de revisões por data/ID facilita seleção; não prova atualidade ou
  elegibilidade. Promoção envia revisão e controle observado; Core e CAS continuam
  responsáveis pela decisão final.
- Promoção e reconciliação exigem confirmação explícita. A reconciliação avisa
  quando a política canônica permite promoção automática. Aceitação na fila não
  significa publicação. A interface acompanha o job por GET e atualiza inspeção
  após estado terminal; não repete POST automaticamente. Resposta de admissão
  perdida mantém o ID em memória e oferece consulta do mesmo pedido.
- Falha de consulta conserva o último snapshot em memória, com horário e ações
  bloqueadas. Troca de composição ignora consultas anteriores. Reload descarta
  o estado de tela; histórico SQL e Git permanecem consultáveis. Edição/reordenação,
  resolução de conflito e reconhecimento de inspeção permanecem na CLI/API.

## Consequências e limites

O segredo web dá os mesmos escopos de operador da instalação, com identidade Git
de serviço. Não é acesso multiusuário com papéis distintos. A origem precisa ser
exata, inclusive porta. Segredos e origem exigem restart para rotação. Sessões não
entram em backups. Modo web sem servidor/SQL, edição, OIDC, inbox durável e
validação contratual de GitLab real permanecem incrementos separados.

A paleta papel/grafite/verde e tokens CSS concretizam a direção de bancada, com
base e fontes dominantes, rótulos além de cor e contraste verificado por axe.
Revisão visual desktop/mobile e fluxo de teclado não substituem avaliação
assistiva com usuários.

## Validação

Testes Go cobrem origem/Host, payload, segredo separado, cookies, expiração,
logout/restart, CSRF, limites, API de máquina isolada, escopos e encaminhamento de
revisão/SHA/ID à mesma fila. O fluxo SQL/Git roda pelos acessos máquina e navegador
e verifica idempotência real, preservação e CAS. Playwright com API controlada cobre login, inspeção, promoção,
conflito, definição antiga, fonte ausente, offline, concorrência, resposta perdida,
sessão expirada, troca de escopo, teclado, axe e largura móvel. Não acessa GitLab
nem comprova ACLs externas.

# Interface web do operador

A bancada web inspeciona composições já registradas e permite reconciliar e
promover pela fila do [servidor](server.md). A CLI continua independente.
O [ADR-0019](../architecture/adr/0019-operator-web-interface.md) define sessão e limites.

## Habilitar

Acrescente ao YAML do servidor e reinicie:

```yaml
web:
  enabled: true
  publicOrigin: http://127.0.0.1:8080
  tokenEnvironment: GIT_COMPOSE_WEB_TOKEN
```

Forneça nessa variável uma chave aleatória própria de pelo menos 32 caracteres,
sem espaços, diferente dos tokens da API e dos webhooks. Abra a origem configurada
e entre com a chave web fornecida pelo operador. Em Docker, injete explicitamente
a variável no ambiente de `app`; `.env` sozinho não a injeta no container.
Segredos não pertencem ao repositório; o YAML guarda o nome da variável.

Em rede use `publicOrigin: https://compose.example.com`, com proxy TLS preservando
Host. Origem não aceita caminho ou barra final. HTTP somente em loopback;
`localhost` e `127.0.0.1` são origens diferentes. Forwarded não contorna essa
conferência. UI e API web devem ser servidas pela mesma origem. Ausência de `web`
ou `enabled: false` mantém a interface e suas rotas desabilitadas.

O acesso é de operador, para os mesmos scopes do servidor; sem contas pessoais ou
papéis distintos. A sessão expira em oito horas e termina no logout/restart.
Até 128 sessões e dez tentativas de login por minuto por processo. Cookie
HttpOnly/SameSite Strict, Secure em HTTPS. A chave não fica no armazenamento do
navegador. Trocar chave/origem exige restart.

## Inspecionar e promover

1. Selecione a composição autorizada. A consulta lê Git e mostra controle,
   publicação, revisões e horário. SHAs das fontes pertencem ao snapshot
   preservado selecionado; não são uma consulta nova das branches.
2. Selecione a revisão. Confira definição, ordem, mudanças contra a publicada,
   conflitos e snapshot completo. “Pronta e preservada” não garante elegibilidade
   futura: o servidor revalida a versão ao promover.
3. “Preparar / reconciliar” usa a política canônica. No automático, a confirmação
   avisa que uma candidata elegível pode ser publicada. No manual, prepara/reutiliza
   candidata sem publicar.
4. “Promover candidata” pede confirmação de revisão e destino. Envia o SHA de
   controle observado e um ID único. Acompanhe job e nova inspeção; fila não
   confirma publicação. Definição antiga, conflito, operação ativa, divergência
   do destino e falha de consulta impedem a ação na tela.
5. Em concorrência, atualize a inspeção e avalie o estado atual. Se a resposta se
   perder, “Consultar este pedido” usa o mesmo ID sem reenviar escrita. Guarde o
   ID para consulta por API se fechar a página. Erro de conexão não comprova que
   admissão ou push deixaram de ocorrer.

Offline conserva apenas o snapshot em memória, datado, com ações pausadas; não há
cache durável ou publicação offline. Histórico mostra até 50 pedidos; anteriores
continuam consultáveis por ID na API. Bloqueios podem vir de outro scope do mesmo
alias; consulte os demais scopes e o guia do servidor.

Edição/reordenação e resolução continuam na CLI. Reconhecimento de jobs/barreiras
de restore continua na API, conforme [recuperação](server.md#backup-e-restauração-offline).
A UI não libera bloqueios implicitamente nem exibe estado de build/deploy.

## Desenvolvimento e verificação

Requer Node 24 e npm para alterar o frontend:

```sh
cd web
npm ci
npm run build
npm run format:check
npx playwright install chromium
npm test
```

Se houver Chromium instalado, use `PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH=/caminho/chromium npm test`.
Playwright inicia preview em loopback e usa API controlada, sem credenciais/serviços
reais. Screenshots desktop/mobile ficam em `web/test-results/`.

`web/static/` é versionado para builds Go sem Node. Depois de mudar fontes, execute
build e inclua novos assets, removendo hashes antigos. Não rode build web e
compilação Go simultaneamente: os assets são substituídos. Docker recompila o
frontend antes de incorporá-lo no binário. O servidor não expõe fontes/node_modules.

Para desenvolver com Vite, configure temporariamente `publicOrigin` para
`http://127.0.0.1:5173`, servidor Go em `127.0.0.1:8080` e execute `npm run dev`.
O proxy preserva Host do navegador. Volte a origem de produção antes de usar o
binário compilado. Não exponha o servidor de desenvolvimento em rede.

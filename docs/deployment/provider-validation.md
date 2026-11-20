# Validação contratual em GitLab real

Testes Git bare, HTTP local e PostgreSQL não demonstram ACLs, proteção de refs ou
entrega de eventos de um GitLab Self-Managed. A validação externa está pendente;
exige instância/projeto descartável e credenciais dedicadas fornecidos pelo operador.
Não use branches ou composições de aplicações reais como fixtures.

Registre versão do GitLab/Git, transporte HTTPS/SSH, permissões da conta de serviço,
proteções configuradas, SHA do Git Compose e evidências de refs antes/depois.
Não inclua tokens, URLs com credenciais ou headers de autenticação nos registros.

| Cenário | Evidência exigida |
| --- | --- |
| Registrar, preparar e promover manualmente | Controle/revisão recuperáveis; destino muda só na promoção; fontes intactas |
| Atualização reconstruída non-fast-forward | Destino gerenciado aceita SHA esperado explícito; branch alheia recusada |
| Dois clientes com o mesmo controle | Um vencedor; perdedor recebe concorrência sem sobrescrever |
| Push atômico recusado por proteção | Nenhuma ref do conjunto muda; não degrada para pushes separados |
| Proteção de tags de revisão | Criação autorizada; movimentação/exclusão indevida recusada pela política remota |
| Fonte excluída após merge/squash/rebase | MR correlacionado a projeto/base/SHA; evidência insuficiente bloqueia remoção |
| Push/MR webhook autenticado e repetido | Headers/UUID reais aceitos, segredo inválido recusado, repetição sem publicação duplicada |
| Evento durante job ativo | Recusa documentada; polling cobre mudança mesmo sem reenvio pelo provedor |
| Restart ou resposta perdida após push | Inspeção do Git atual antes de novo pedido; nenhuma repetição cega |

Use [colaboração](collaboration.md), [reconciliação](reconciliation.md) e
[webhooks](server.md#webhooks-gitlab-opt-in) no projeto de teste. Anexe resultados
por cenário ao PR/registro da instalação. Não declare provedor validado apenas
por sucesso local ou existência de ADRs.

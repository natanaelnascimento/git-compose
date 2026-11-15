# Execução em CI/CD e pipelines existentes

**Disponível:** `reconcile` executa uma rodada finita de reconciliação e preserva candidatas com CAS; promove apenas quando a definição canônica tem `mode: automatic`, conforme o [contrato automático](reconciliation.md#promoção-automática-opt-in). Pode ser usado num job agendado sem servidor próprio. Pipeline de produto continua planejado. O runner precisa das mesmas permissões de promoção quando o modo automático estiver habilitado. Não há `.gitlab-ci.yml` pronto na raiz; configuração e frequência do agendamento pertencem ao ambiente de CI.

## Rodar Git Compose num runner

Depois de registrar a composição com `share`, execute:

```sh
./bin/git-compose reconcile --config installation.local.yaml --repository financeiro \
  --composition hml-01-financeiro --format json --timeout 5m
```

A rodada obtém a definição do remoto, verifica base/fontes e reutiliza uma revisão existente ou preserva uma nova candidata/checkpoint. O runner fornece executável/Git, configuração e credenciais de menor escopo necessárias. O Core e o protocolo de CAS são os mesmos do modo local. A publicação ocorre por `promote` manual ou pela política canônica `automatic`, com as mesmas verificações de propriedade; runner não é um atalho para sobrescrever destino.

Trate as saídas 0 (pronta/reutilizada), 1 (conflito), 4 (bloqueio/concorrência) e 3 (falha operacional) conforme o job, conservando o relatório local como artefato. Cancelamento antes de push retorna 130. Flags ou configuração inválidas retornam 2. Consulte o [contrato de reconciliação](reconciliation.md) para reutilização, evidências de exclusão, inspeção e recuperação após resultado de push desconhecido.

Sem servidor próprio, o agendamento do CI pode iniciar a reconciliação. Para acompanhar uma composição em primeiro plano fora desse agendamento, existe `watch`, descrito no [contrato contínuo](reconciliation.md#acompanhamento-contínuo-local). Uma máquina que deixou de executar não altera revisões preservadas. Não exigir loop infinito de polling no job. Entradas de log/relatório devem permitir distinguir sucesso, conflito, bloqueio e falha operacional sem vazar segredos.

Um job com credencial de escrita não deve executar scripts arbitrários de branches não confiáveis sob essa mesma credencial. O motor limita-se a operações Git; permissões de pipeline e confiança de código continuam sob responsabilidade da equipe.

## Acionar o CI/CD já usado pelo time

A branch estável publicada pode ser observada pelo pipeline do sistema homologado. No GitLab, regras de `workflow` e jobs podem admitir pushes para o destino escolhido. Tags de revisão e refs de coordenação precisam ser consideradas para evitar jobs duplicados ou recursivos.

Exemplo de **trecho** a adaptar no `.gitlab-ci.yml` do sistema homologado, não no projeto Git Compose:

```yaml
# Integrar às regras existentes; não substituir o pipeline inteiro por este trecho.
workflow:
  rules:
    - if: '$CI_PIPELINE_SOURCE == "push" && $CI_COMMIT_BRANCH == "compose/hml-01/financeiro"'
    - when: never
```

Esse trecho só autoriza a criação de pipeline para o evento/branch mostrados. Os jobs de build/deploy já existentes e suas regras precisam ser compatíveis. Combiná-lo sem cuidado com um workflow existente pode desativar outros pipelines. Tokens usados no push, configurações do projeto e proteções de branches também podem afetar disparos; validar no GitLab Self-Managed e versão utilizados antes de prometer execução automática.

O Git Compose informa que publicou a ref; isso não significa que o pipeline iniciou, terminou ou que ocorreu deploy. O motor não gerencia esse ciclo.

Referência: [GitLab workflow e eventos de push](https://docs.gitlab.com/ci/yaml/workflow/).

# Execução em CI/CD e pipelines existentes

**Planejado:** ainda não existe comando de runner de reconciliação/publicação ou pipeline de produto. A CLI local já pode executar composição finita com relatório dentro de um job, usando o [comando atual](local.md), sem publicar refs. Não há `.gitlab-ci.yml` pronto na raiz; os contratos de runner e integração abaixo pertencem às próximas etapas.

## Rodar Git Compose num runner

Uma execução finita poderá obter definição/snapshot do remoto, compor e, quando solicitado e elegível, preservar/promover. O runner fornece executável/Git, configuração e credenciais de menor escopo necessárias. O Core e o protocolo de propriedade/CAS são os mesmos do modo local; runner não é um atalho para sobrescrever destino.

Sem servidor próprio, o agendamento do CI pode iniciar a reconciliação. Uma máquina que deixou de executar não altera revisões preservadas. Não exigir loop infinito de polling no job. Entradas de log/relatório devem permitir distinguir sucesso, conflito, bloqueio e falha operacional sem vazar segredos.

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

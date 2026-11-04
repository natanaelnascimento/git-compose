# Exemplos conceituais

Estes arquivos ilustram a configuração planejada. **Não existe parser ou executável disponível que os consuma.** `schemaVersion: draft-1` marca o rascunho; campos, enums e validação não são API estável.

- [installation.local.example.yaml](installation.local.example.yaml): catálogo local com dois repositórios e opções de estado/polling. Não contém definições canônicas nem segredos.
- [composition.example.yaml](composition.example.yaml): uma composição que referencia somente o repositório `financeiro`, com base separada, fontes ordenadas, publicação manual e políticas conservadoras propostas.

URLs em `example.com` são ilustrativas. IDs, nomes de branches, intervalos e caminhos não correspondem a infraestrutura real. O segundo repositório demonstra capacidade do catálogo, não uma composição multi-repositório. Campos de publicação descrevem o produto completo; a primeira CLI apenas comporá e relatará localmente.

Os SHAs não aparecem na intenção editável: serão resolvidos automaticamente no snapshot de execução. Metadados de revisão incluirão SHAs de base/fontes, ordem, resultado, tree SHA e contexto da execução, como descrito no [domínio](../docs/architecture/domain-model.md). Layout remoto da definição/revisão ainda é D-02/D-06.

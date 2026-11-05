# Testes

Esta pasta aponta para a [estratégia e matriz de cenários](../docs/development/testing.md). Os testes executáveis ficam próximos aos pacotes, em `internal/*/*_test.go` e `cmd/git-compose/main_test.go`.

Execute `go test ./...`, `go test -race ./...` e `go vet ./...`. Os testes de integração criam repositórios bare e checkouts temporários com Git real; não acessam provedores. Dados de runtime, fixtures geradas e workspaces não são versionados aqui.

Os [critérios de saída da CLI](../docs/development/first-increment.md) determinam a suíte mínima. Não criar testes que apenas procuram frases nos documentos ou confirmam o formato de scaffolding.

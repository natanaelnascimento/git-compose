# Testes

Esta pasta aponta para a [estratégia e matriz de cenários](../docs/development/testing.md). Os testes executáveis ficam próximos aos pacotes, em `internal/*/*_test.go` e `cmd/git-compose/*_test.go`, cobrindo composição, revisões, resolução e promoção.

Execute `go test ./...`, `go test -race ./...` e `go vet ./...`. Os testes de integração criam repositórios bare e checkouts temporários com Git real; não acessam provedores. Dados de runtime, fixtures geradas e workspaces não são versionados aqui.

Os [critérios da primeira CLI](../docs/development/first-increment.md) e os [contratos de colaboração](../docs/deployment/collaboration.md) determinam a suíte mínima. No macOS, use `TMPDIR=/private/tmp` quando o temporário padrão atravessar symlinks. Não criar testes que apenas procuram frases nos documentos ou confirmam o formato de scaffolding.

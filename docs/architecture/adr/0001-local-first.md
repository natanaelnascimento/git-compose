# ADR-0001 — Local-first com centralização opcional

- Status: aceito
- Data: 2026-11-04

## Contexto

A adoção não deve depender do provisionamento de uma máquina central por outra equipe. Desenvolvedores precisam trabalhar com o próprio acesso Git, mas alguns times preferirão uma instância compartilhada. Também é útil executar a composição em um runner existente.

## Decisão

Manter Composition Core em Go independente de HTTP, provedor e banco. CLI local opera sem servidor, Docker ou PostgreSQL. Configuração local pode usar YAML e cache/estado em arquivos; SQLite é uma opção futura, não dependência inicial.

Servidor opcional reutiliza o Core e reúne API/workers Go, PostgreSQL e frontend React + TypeScript/Vite. Docker Compose terá dois containers, app e DB; o app servirá os ativos web. Uma futura interface local poderá ser servida pelo executável Go. Runner usa execução finita dos mesmos casos de uso, sem servidor próprio.

## Alternativas

- **Apenas servidor:** simplifica coordenação de uma instância, mas cria dependência de infraestrutura e prejudica adoção individual.
- **Apenas CLI:** reduz escopo, mas não atende operação central futura.
- **Motores distintos para CLI e servidor:** facilita soluções específicas no curto prazo, mas cria semânticas divergentes.

## Consequências

Coordenação entre máquinas deve viver no protocolo remoto, não apenas em locks SQL. Git CLI é requisito de execução em todos os modos. A configuração de uma instalação não pode virar estado compartilhado por acidente. O primeiro incremento será CLI; não antecipar API, frontend, schema PostgreSQL ou distribuição Docker executável.

Autenticação, exposição de modo web local, inicialização do servidor e manutenção do estado estão em D-05, D-08 e D-09 no [registro de pendências](../pending-decisions.md).

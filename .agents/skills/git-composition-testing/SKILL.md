---
name: git-composition-testing
description: Planejar, implementar ou revisar testes do motor Git do Git Compose, incluindo snapshots, merges ordenados, conflitos, isolamento, revisões e CAS. Use em mudanças de comportamento Git; não para testes de negócio das aplicações compostas.
license: Apache-2.0
---

# Testes do motor de composição

Leia [a matriz de testes](../../../docs/development/testing.md) e os requisitos afetados. Escolha os cenários do incremento solicitado; não implemente capacidades futuras apenas para completar a matriz.

Use Git real com remoto bare e clones temporários para verificar merges, ancestralidade, preservação e CAS. Controle configuração, identidade e datas quando o teste depender delas. Desative hooks, drivers/filtros externos e assinatura herdada; testes não podem executar scripts das aplicações ou acessar serviços reais.

Verifique fatos observáveis: pais na ordem declarada, árvore resultante, SHAs capturados, primeira etapa conflitante, refs anteriores/posteriores e ausência de alteração no checkout do usuário. Um mock que retorna sucesso não demonstra composição correta. Fonte já ancestral pode ser uma etapa sem mudança mesmo com `--no-ff`.

Para publicação e coordenação, use clones independentes e force a corrida na ref/versão esperada. Comprove que um perdedor de CAS reconcilia sem sobrescrever e que falhas parciais não promovem candidata incompleta. Teste a corrida entre mudança da definição e promoção quando o protocolo correspondente existir; lease de uma branch sozinho não prova consistência multi-ref.

Para conflito, mantenha o checkpoint vinculado à versão da definição, ordem e SHAs. Na retomada, valide os pais e rejeite resolução de outro snapshot. Diferencie ausência de branch, erro de acesso, integração comprovada e análise inconclusiva.

Compare tree/conteúdo para resultado funcional; exija commit SHA idêntico só com metadados controlados ou na recuperação de objeto preservado. Não suponha SHA de 40 caracteres em contratos do domínio.

Relate quais invariantes foram cobertos, quais testes rodaram e limitações relevantes. Não declare teste de GitLab, proteção de tags ou push atômico em provedor como validado apenas por testes bare locais.

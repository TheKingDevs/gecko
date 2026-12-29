# Qualidade e Testes

## 1. Princípio: sempre validar

- Toda mudança deve ser acompanhada de validação proporcional ao impacto.
- Não concluir uma tarefa sem verificar funcionalidade, saída e qualidade do que
  foi alterado, salvo bloqueio explícito de ambiente (que deve ser reportado).

## 2. Testes e verificações recomendadas

- **Build básico**: `make build` para garantir que `bin/gecko`, `bin/gpm` e
  `bin/gecko-lsp` são gerados corretamente após alterações relevantes.
- **Validação padrão**: `make test` (executa build + smoke) quando a mudança
  puder afetar comportamento de CLI, build, gpm, scripts ou fluxos cobertos pelo
  smoke.
- **Smoke direcionado**: quando apropriado, reproduzir manualmente cenários
  específicos em diretório temporário usando `bin/gecko`/`bin/gpm` para validar o
  caso alterado.
- **Cross-compilação**: considerar `make build-cross` apenas quando a mudança
  afetar build multi-plataforma (`GKOS`/`GKARCH`, scripts de build, flags de
  compilação, etc.).
- **Mudanças em `src/`/toolchain Go-derivado**: avaliar necessidade de validação
  adicional (`make dist`, `check-direct`, `migrate-check`, `std-test`)
  conforme escopo; esses gates não fazem parte de `make test`.

## 3. O que validar

- **Funcionalidade**: o comportamento solicitado funciona no cenário esperado.
- **Saída**: mensagens, códigos de saída, arquivos gerados e artefatos estão
  corretos e consistentes.
- **Regressões**: fluxos próximos não foram quebrados (incluindo casos de erro
  tratados pelo projeto).
- **Qualidade**: código legível, coerente com o estilo local e sem complexidade
  desnecessária.

## 4. Sem duplicação, com reutilização

- Antes de criar código novo, procurar implementações, helpers, padrões ou
  scripts existentes que possam ser reutilizados.
- **Não duplicar funções, lógica, validações, constantes ou recursos** quando uma
  abstração/reuso claro for possível.
- Preferir soluções **dinâmicas e reutilizáveis**:
  - parametrizar comportamentos em vez de copiar blocos com pequenas variações;
  - centralizar regras/utilidades compartilhadas em pontos apropriados;
  - evitar hardcode repetido de caminhos, comandos ou estruturas quando houver
  fonte única de verdade.
- Ao identificar duplicação existente no escopo da tarefa, reduzir quando for
  seguro e alinhado ao pedido; caso contrário, evitar introduzir nova duplicação.

## 5. Evidência de validação

- Registrar (na resposta/entrega) quais comandos e verificações foram executados
  e seus resultados relevantes.
- Se algum teste não puder ser executado, explicar o motivo, o risco residual e
  o que seria necessário para validar completamente.
- Nunca afirmar que algo foi testado sem tê-lo executado.

## Gates nomeados

A tabela completa vive em `doc/gecko-toolchain.md`. No mínimo, conforme a
área tocada: `make dist`, `make check-direct`,
`make check-migrated-frontend`, `make migrate-check`, `make std-test`,
`make test-check`, `make env-check`, `make security-check`,
`make lsp-check` e
`examples/check.sh`. `make test` sozinho é só build + smoke. O tier
`-fast` serve para o loop de desenvolvimento (`run`/`test`), nunca como
prova do binário de produção.

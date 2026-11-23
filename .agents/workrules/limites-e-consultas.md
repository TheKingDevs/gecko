# Limites de Atuação e Consulta ao Usuário

## 1. O que os agentes podem fazer

- Ler, buscar e analisar código, documentação e configuração do repositório.
- Implementar alterações solicitadas de forma focada e consistente com o projeto.
- Criar ou atualizar arquivos necessários ao pedido (incluindo documentação e
  regras de trabalho), respeitando convenções existentes.
- Executar comandos não destrutivos para build, teste e validação
  (`make build`, `make test`, verificações direcionadas com `bin/gecko`/`bin/gpm`,
  inspeções locais, etc.).
- Propor e aplicar refatorações seguras no escopo da tarefa para melhorar
  reutilização e eliminar duplicação, desde que o comportamento esperado seja
  preservado ou a mudança tenha sido solicitada.

## 2. O que os agentes não devem fazer

- Não "corrigir" renomes mecânicos do Gecko (`.gk`, `gk*`, mapeamentos de build)
  nem tratar `.gk` como linguagem diferente.
- Não editar arquivos gerados diretamente; alterar entradas/geradores e regenerar
  conforme o fluxo do projeto.
- Não inventar comandos, flags, APIs ou estruturas inexistentes (ex.: assumir
  subcomandos ausentes ou `go test ./...` na raiz).
- Não introduzir duplicação desnecessária de funções, lógica ou recursos.
- Não executar ações destrutivas ou irreversíveis sem necessidade e sem alinhamento
  (ex.: `git reset --hard`, remover trabalho do usuário, sobrescrever mudanças
  alheias).
- Não expor, exfiltrar ou manipular segredos/credenciais.
- Não adicionar dependências, serviços externos ou knobs de configuração internos
  (endpoints/cache/lockfile) sem solicitação/validação adequada.

## 3. Ações importantes: consultar o usuário antes

Consultar o usuário antes de executar ou prosseguir quando houver:

- **Alto impacto**: mudanças amplas/refatorações grandes, alteração de contratos
  públicos, comportamento de CLI/manifestos/lockfiles, fluxos de build/release ou
  convenções do repositório.
- **Risco de perda**: remoção/substituição significativa de código, arquivos ou
  configurações existentes; qualquer ação potencialmente destrutiva.
- **Ambiguidade**: requisitos incompletos, múltiplas abordagens válidas com
  trade-offs relevantes, ou conflito entre pedido e convenções do projeto.
- **Validação incerta**: impossibilidade de rodar testes importantes, necessidade
  de testes pesados/fora do escopo padrão (`src/all.bash`, `src/run.bash`,
  cross-build completo, cenários dependentes de rede/ambiente específico).
- **Mudanças sensíveis**: inclusão de dependências, integração externa, ajustes
  de segurança/permissões, ou decisões que afetem usuários/consumidores do
  toolchain.

## 4. Como consultar de forma útil

- Explicar brevemente o contexto, o motivo da dúvida e o impacto da decisão.
- Apresentar opções objetivas (quando houver), com recomendação justificada.
- Solicitar confirmação explícita para ações de maior risco antes de executá-las.
- Se precisar assumir algo para avançar, declarar a suposição claramente e manter
  a mudança mínima e reversível.

# Workrules do Projeto Gecko

Este diretório define as regras de trabalho para agentes e contribuidores neste
repositório. O objetivo é manter mudanças corretas, consistentes, testáveis e
fáceis de manter.

## Documentos

- [`regras-gerais.md`](./regras-gerais.md): contexto do projeto, padrões,
  convenções e boas práticas de implementação.
- [`qualidade-e-testes.md`](./qualidade-e-testes.md): requisitos de testes,
  validação de funcionalidade/saída e qualidade de código.
- [`limites-e-consultas.md`](./limites-e-consultas.md): o que agentes podem ou
  não podem fazer e quando devem consultar o usuário.

## Princípios centrais

- **Seguir o contexto real do repositório**: ler `AGENTS.md` (raiz) e qualquer
  `AGENTS.md` aplicável ao diretório alterado antes de modificar código.
- **Não duplicar**: evitar duplicação de funções, lógica, scripts, configurações
  ou recursos; preferir reutilização.
- **Ser dinâmico e reutilizável**: preferir soluções parametrizadas e alinhadas
  aos padrões existentes em vez de cópias hardcoded.
- **Validar sempre**: executar testes/builds relevantes e validar funcionalidade,
  saída e qualidade antes de concluir.
- **Consultar o usuário em ações importantes**: quando houver impacto alto,
  ambiguidade, risco ou múltiplas interpretações válidas.

## Escopo

Estas regras complementam (não substituem) as instruções do sistema/ferramentas,
`AGENTS.md` da raiz e instruções específicas de subdiretórios (ex.:
`src/simd/AGENTS.md`). Em caso de conflito, seguir a instrução mais específica
aplicável ao contexto.

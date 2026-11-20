# Exemplos Gecko

Cada arquivo `.gk` da raiz deste diretório é um exemplo executável e
auto-contido. Eles cobrem a linguagem, o frontend nativo e a ponte para a
toolchain de apoio — não apenas a sintaxe de controle.

## Executar

Depois de `make build`, rode um exemplo isolado com:

```sh
gecko run examples/00_hello.gk
gecko run examples/conditions.gk
```

Para validar a suíte inteira (saída esperada, formatação, build, compilação
cruzada, dependências locais e diagnósticos de erro):

```sh
examples/check.sh
```

O comando também faz parte de `make test`.

## Exemplos

| Arquivo | Recursos |
| --- | --- |
| `00_hello.gk` | `package`, `main`, `println`, comentário |
| `variables.gk` | `var`, `const`, tipos com `:`, atribuição, ponteiros, incremento, múltipla atribuição |
| `conditions.gk` | `if`/`else if`/`else`, `switch` com e sem tag, `case`/`default` com bloco, `while` |
| `loops.gk` | `for` clássico, `for` condicional, `for ()`, `range`, `break`, `continue`, laços aninhados |
| `functions.gk` | parâmetros com `:`, retornos simples/múltiplos/nomeados, variádicos, tipos de função, recursão, closures, `defer` |
| `callbacks.gk` | funções anônimas (`func () {}()`), arrows com e sem tipo, IIFE, callbacks tipados |
| `collections.gk` | slices, arrays, mapas, `make`, `append`, `copy`, `delete`, `len`, `cap`, `range`, `sort` |
| `strings.gk` | strings, raw strings, runas, concatenação, `strings`, `strconv` |
| `template_strings.gk` | template strings com `${...}`: variáveis, expressões, strings, ternários e templates aninhados |
| `interfaces.gk` | `interface` com campos `:`, receivers com `:`, métodos com resultado, ponteiros, `Stringer`, `export` de método e campos |
| `native_interface.gk` | `interface` nativa, tipos `String`/`Number`, `export` de tipo e campos |
| `classes.gk` | `class`, campos com `:`, `constructor`, parâmetros-propriedade (`public`), `new`, `this`, resultado de método, inferência de campos, construtor opcional |
| `inheritance.gk` | `extends`, `super`, herança de campos e métodos |
| `generics.gk` | funções e tipos genéricos com `T: Constraint`, constraints, campos tipados |
| `errors.gk` | retorno `error`, receiver tipado, `errors.New` com template string, `panic`, `recover`, `defer` |
| `try_catch.gk` | `try`/`catch`/`finally`, `throw`, template strings em mensagens de erro |
| `semicolons.gk` | `;` opcional como terminador, instruções vazias, `for (...;...;...)`, declarações e blocos com `;` |
| `concurrency.gk` | goroutines, canais, `sync.WaitGroup`, `sync.Mutex`, `select` com blocos |
| `es_imports.gk` | imports ES-like: `import x from "y"`, `import { a, b } from "c"`, `import a, { b, c } from "d"` |
| `stdlib.gk` | import com alias, `math`, `sort`, `strconv`, `strings`, `time` |
| `input.gk` | builtin nativo `input`, com e sem prompt |
| `visibility.gk` | privado por padrão, `export name` e `export { ... }` |
| `keywords.gk` | nomes Gecko que colidem com palavras-chave Go (`map`, `type`) |
| `local_package.gk` | dependência local via `gpm`, import ES-like misto, lockfile e tradução de `.gk` instalado |
| `lib/greet.gk` | pacote usado por `local_package.gk` |

Os exemplos `invalid_*.gk` são negativos: `examples/check.sh` confirma que
`gecko build` os rejeita com arquivo, linha, coluna e diagnóstico corretos.

| Arquivo | Erro esperado |
| --- | --- |
| `invalid_missing_parens.gk` | condição sem parênteses |
| `invalid_case_block.gk` | `case` sem bloco `{ ... }` |
| `invalid_short_decl.gk` | uso de `:=` |
| `invalid_super.gk` | `super` sem `extends` |
| `invalid_interface_field.gk` | campo de interface sem `:` |
| `invalid_export.gk` | lista de `export` vazia |
| `invalid_func_literal.gk` | condição sem parênteses dentro de literal de função |
| `invalid_method.gk` | condição sem parênteses dentro de método de classe |
| `invalid_range_short_decl.gk` | `:=` no cabeçalho de `range` |
| `invalid_default_block.gk` | `default` sem bloco `{ ... }` |
| `invalid_var_type.gk` | tipo de `var` sem `:` |
| `invalid_param_type.gk` | parâmetro sem `:` |
| `invalid_result_type.gk` | resultado de função sem `:` |
| `invalid_struct.gk` | `struct` não é sintaxe Gecko |
| `invalid_template_expr.gk` | expressão vazia em template string |
| `invalid_catch.gk` | `catch` sem `try` |
| `invalid_try.gk` | `try` sem `catch` ou `finally` |
| `invalid_arrow.gk` | arrow sem bloco `{ ... }` |
| `invalid_import.gk` | lista de nomes de import vazia |
| `invalid_import_no_from.gk` | sintaxe de import inválida (sem `from "module"`) |

As saídas esperadas ficam em `expected/`.

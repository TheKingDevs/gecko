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
| `variables.gk` | `var`, `const`, atribuição, ponteiros, incremento, múltipla atribuição |
| `conditions.gk` | `if`/`else if`/`else`, `switch` com e sem tag, `case`/`default` com bloco, `while` |
| `loops.gk` | `for` clássico, `for` condicional, `for ()`, `range`, `break`, `continue`, laços aninhados |
| `functions.gk` | parâmetros, múltiplos retornos, retornos nomeados, variádicos, recursão, closures, `defer` |
| `collections.gk` | slices, arrays, mapas, `make`, `append`, `copy`, `delete`, `len`, `cap`, `range`, `sort` |
| `strings.gk` | strings, raw strings, runas, concatenação, `strings`, `strconv` |
| `structs.gk` | structs Go, métodos, ponteiros, embedding, `Stringer`, `export` de método |
| `native_interface.gk` | `interface` nativa, tipos `String`/`Number`, `export` de tipo e campos |
| `classes.gk` | `class`, `constructor`, `this`, inferência de campos, construtor opcional |
| `inheritance.gk` | `extends`, `super`, herança de campos e métodos |
| `generics.gk` | funções e tipos genéricos, constraints, type aliases |
| `errors.gk` | `error`, `errors.New`, `fmt.Errorf`, `panic`, `recover`, `defer` |
| `concurrency.gk` | goroutines, canais, `sync.WaitGroup`, `sync.Mutex`, `select` com blocos |
| `stdlib.gk` | import com alias, `math`, `sort`, `strconv`, `strings`, `time` |
| `input.gk` | builtin nativo `input`, com e sem prompt |
| `visibility.gk` | privado por padrão, `export name` e `export { ... }` |
| `keywords.gk` | nomes Gecko que colidem com palavras-chave Go (`map`, `type`) |
| `local_package.gk` | dependência local via `gpm`, lockfile e tradução de `.gk` instalado |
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

As saídas esperadas ficam em `expected/`.

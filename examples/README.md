# Exemplos Gecko

Os exemplos executáveis ficam em duas pastas irmãs, com o mesmo conjunto de
programas e a mesma saída:

| Pasta | Manifesto | Estilo |
| --- | --- | --- |
| `typed/` | `"type": "typed"` | 100% explícito: todo `var`/`const` e todo parâmetro de arrow tem `: Tipo` |
| `common/` | `"type": "common"` | inferência de tipos: nenhum `var`/`const` anotado |

Eles cobrem a linguagem, o frontend nativo e a ponte para a toolchain de apoio —
não apenas a sintaxe de controle. A saída esperada é compartilhada em
`expected/<nome>.txt`: `typed/foo.gk` e `common/foo.gk` produzem exatamente o
mesmo texto.

> Em `common/`, `var`/`const`, parâmetros de arrow, parâmetros de construtor,
> método e função e retornos de método e função podem omitir tipos. Parâmetros sem
> tipo usam `interface{}` (ou o tipo de um campo declarado com o mesmo nome no
> construtor); retornos sem tipo são inferidos a partir dos `return` quando
> possível e, se não houver tipo inferível, também usam `interface{}`. Canais via
> `make`, literais vazios, literais com tipo nomeado, campos de `interface`,
> parâmetros genéricos, receivers e callbacks tipados continuam exigindo tipos.
> Nos arrows que usam o parâmetro em aritmética (`callbacks.gk`), a anotação
> ainda é necessária para o compilador de apoio. Em `typed/`, parâmetros de
> construtor/método/função e o retorno de métodos e funções que produzem valor
> continuam obrigatórios; declarações sem retorno de valor podem omitir a
> anotação ou usar `): void` explicitamente. Em `common/`, anotações explícitas
> convivem com a inferência: `func announce(message): void` é válido.

## Executar

Depois de `make build`, rode um exemplo isolado com:

```sh
gecko run examples/typed/00_hello.gk
gecko run examples/common/conditions.gk
```

O manifesto da raiz do repo não declara `type` (padrão `common`), então para
testar um arquivo da pasta `typed/` de forma isolada use um projeto com
`"type": "typed"` — é o que `check.sh` faz automaticamente.

Para validar a suíte inteira (saída esperada, formatação, build, compilação
cruzada, dependências locais e diagnósticos de erro nas duas pastas):

```sh
examples/check.sh
```

O comando também faz parte de `make test`.

## Exemplos

Cada arquivo da tabela existe em `typed/` e em `common/`.

| Arquivo | Recursos |
| --- | --- |
| `00_hello.gk` | `package`, `main`, `println`, comentário |
| `variables.gk` | `var`, `const`, tipos com `:`, atribuição, ponteiros, incremento, múltipla atribuição |
| `conditions.gk` | `if`/`else if`/`else`, `switch` com e sem tag, `case`/`default` com bloco, `while` |
| `public_cases.gk` | `public case` sem chaves com escopo compartilhado, `private case` com bloco, variável hoistada com tipo explícito |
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
| `shorthand_literals.gk` | arrays, mapas e objetos literais com sintaxe abreviada |
| `typed_mode.gk` | o mesmo programa nos dois modos: `interface`/arrow tipados vs. `class` com inferência |
| `auth.gk` | função com inferência em `common/`, assinatura explícita em `typed/` e GkDoc `@param` |
| `void.gk` | resultado `void` explícito em ambos os modos, com saída idêntica |
| `inheritance.gk` | GkDoc `@param` em construtor de classe |

Os exemplos `invalid_*.gk` são negativos e ficam na raiz (compartilhados):
`examples/check.sh` confirma que `gecko build` os rejeita com mensagem, arquivo,
linha e coluna corretos. Todos mostram um fragmento numerado do código, com
destaque de sintaxe Gecko e carets no trecho ofendido; a mensagem aparece uma
vez no título e o caminho uma vez no ponteiro. As cores aparecem quando a saída
é um terminal ou `GECKO_COLOR=always`. `local_package.gk` e
`lib/greet.gk` também ficam na raiz porque dependem de um pacote local instalado
via `gpm`.

| Arquivo | Erro esperado |
| --- | --- |
| `invalid_missing_parens.gk` | condição sem parênteses |
| `invalid_case_block.gk` | `case` sem bloco `{ ... }` |
| `invalid_public_case_block.gk` | `public case` com bloco `{ ... }` |
| `invalid_public_case_type.gk` | variável de `public case` sem tipo explícito |
| `invalid_private_case_block.gk` | `private case` sem bloco `{ ... }` |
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
| `invalid_shorthand_object.gk` | entrada de objeto abreviado sem `:` |
| `invalid_typed_var.gk` | `var` inferido em modo `typed` |
| `invalid_typed_arrow.gk` | parâmetro de arrow sem tipo em modo `typed` |
| `invalid_typed_ctor_param.gk` | parâmetro de construtor sem tipo em modo `typed` |
| `invalid_typed_method_param.gk` | parâmetro de método sem tipo em modo `typed` |
| `invalid_typed_method_result.gk` | retorno de método com valor sem tipo em modo `typed` |
| `invalid_struct.gk` | `struct` não é sintaxe Gecko |
| `invalid_template_expr.gk` | expressão vazia em template string |
| `invalid_catch.gk` | `catch` sem `try` |
| `invalid_try.gk` | `try` sem `catch` ou `finally` |
| `invalid_arrow.gk` | arrow sem bloco `{ ... }` |
| `invalid_import.gk` | lista de nomes de import vazia |
| `invalid_import_no_from.gk` | sintaxe de import inválida (sem `from "module"`) |
| `invalid_type_error.gk` | literal numérico atribuído a `string` (`TypeError` com carets) |
| `invalid_gkdoc.gk` | `@param` de GkDoc com nome que não existe na função |
| `invalid_gkdoc_type.gk` | tipo de GkDoc desconhecido |
| `invalid_gkdoc_mismatch.gk` | tipo de GkDoc diferente da anotação explícita |

Blocos GkDoc (`/** ... */`) são preservados pelo formatador; `@param { Tipo }
nome - descrição` é validado contra a assinatura e, em `common/`, também fornece
o tipo do parâmetro quando ele não foi anotado.

As saídas esperadas ficam em `expected/`.

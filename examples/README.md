# Exemplos Gecko

Os exemplos executáveis ficam em duas pastas irmãs:

| Pasta | Manifesto | Estilo |
| --- | --- | --- |
| `typed/` | `"type": "typed"` | 100% explícito: todo `var`/`const` e todo parâmetro de arrow tem `: Tipo` |
| `common/` | `"type": "common"` | 100% inferido: nenhuma anotação de tipo no código |

Eles cobrem a linguagem, o frontend nativo e a biblioteca padrão —
não apenas a sintaxe de controle. A saída esperada fica em
`expected/<nome>.txt`: quando o exemplo existe nas duas pastas, `typed/foo.gk` e
`common/foo.gk` produzem exatamente o mesmo texto.

> Em `common/`, `var`/`const`, parâmetros de construtor/método/função e retornos
> de método e função omitem tipos. Parâmetros de função são inferidos pelo corpo
> e pelos locais de chamada — incluindo callbacks como `apply(4, twice)` e
> operações como `n * 2` — sem GkDoc `@param`.
>
> Alguns recursos não podem ser expressos sem sintaxe de tipo: campos de
> `interface`, parâmetros genéricos, receivers, tipo de canal em `make`, literais
> vazios e resultados nomeados. Seus exemplos ficam na raiz, fora de `common/` e
> `typed/`, com prefixo `common_`: `common_errors.gk`, `common_generics.gk`,
> `common_interfaces.gk`, `common_native_interface.gk` e
> `common_concurrency.gk`. Eles mostram que o modo common também aceita
> anotações, sem quebrar a regra de inferência integral da pasta `common/`.
> `common_explicit_types.gk` é um exemplo menor com o mesmo objetivo.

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

Os arquivos marcados com † existem em `typed/` e, em modo common com anotações,
na raiz (`common_<nome>.gk`); os demais existem em `typed/` e em `common/`.

| Arquivo | Recursos |
| --- | --- |
| `00_hello.gk` | `package`, `main`, `println`, comentário |
| `variables.gk` | `var`, `const`, tipos com `:`, atribuição, ponteiros inferidos, incremento, múltipla atribuição |
| `conditions.gk` | `if`/`else if`/`else`, `switch` com e sem tag, `case`/`default` com bloco, `while` |
| `switch_scope.gk` | declaração compartilhada antes do primeiro `case`, escopo por caso isolado, inicialização única, variável inferida em `common/` e tipada em `typed/` |
| `loops.gk` | `for` clássico, `for` condicional, `for (true)`, `in`/`of`/par, `range`, `break`, `continue`, laços aninhados |
| `functions.gk` | parâmetros e retornos inferidos em `common/`, assinaturas explícitas em `typed/`, variádicos, recursão, `defer` |
| `callbacks.gk` | callback de verdade: `run(cb)` recebendo arrow, função nomeada e closure; em `typed/` o parâmetro é `(msg: string) => void` |
| `collections.gk` | slices, arrays, mapas, `make`, `append`, `copy`, `delete`, `len`, `cap`, `range`, `sort` |
| `strings.gk` | aspas duplas com escapes (`\n`), `len` em bytes vs. `utf8.RuneCountInString`, `strconv.Atoi` com erro propagado sem panic |
| `template_strings.gk` | template strings com `${...}`: variáveis, expressões, ternários, templates aninhados e quebra de linha literal |
| `interfaces.gk` † | `interface` com campos `:`, receivers com `:` (obrigatório), métodos com resultado, ponteiros, `Stringer`, `export { Point, String }` em bloco (campos inclusos) |
| `native_interface.gk` † | `interface` nativa, tipos `String`/`Number`, `export { User }` em bloco (campos inclusos) |
| `classes.gk` | `class`, `constructor`, parâmetros-propriedade (`public`), `new`, `this`, resultado de método inferido, campos inferidos, construtor opcional |
| `inheritance.gk` | `extends`, `super`, `override` verificado, herança de campos e métodos, com GkDoc `@param` no construtor de `typed/` |
| `generics.gk` † | funções e tipos genéricos com `T: Constraint`, constraints, campos tipados |
| `errors.gk` † | retorno `error`, receiver tipado (obrigatório), `errors.New` com template string, `panic`, `recover`, `defer` |
| `null_safety.gk` † | `null`, resultado opcional inferido em `common/` e `User?` em `typed/`, `?.`, `??`, `!` |
| `try_catch.gk` | `try`/`catch`/`finally`, `throw`, template strings em mensagens de erro |
| `semicolons.gk` | `;` opcional como terminador, instruções vazias, `for (...;...;...)`, declarações e blocos com `;` |
| `concurrency.gk` † | tarefas concorrentes (`go func`), canais, `sync.WaitGroup`, `sync.Mutex`, `select` com blocos |
| `es_imports.gk` | imports ES-like: `import x from "y"`, `import { a, b } from "c"`, `import a, { b, c } from "d"` |
| `stdlib.gk` | import com alias, `math`, `sort`, `strconv`, `strings`, `time` |
| `input.gk` | builtin nativo `input`, com e sem prompt; apara só o terminador (`\n`/`\r\n`), EOF lança erro embrulhando `io.EOF` (Enter vazio retorna `""`); `readLine`/`inputInt`/`parseInt` no doc de sintaxe |
| `visibility.gk` | nome minúsculo privado até o `export { ... }` em bloco, declarações nascendo exportando (`export const`); PascalCase exporta sem marcador |
| `keywords.gk` | palavras contextuais reutilizáveis como nomes (`map`, `type`, `class`, `string`) |
| `shorthand_literals.gk` | arrays, mapas e objetos literais com sintaxe abreviada |
| `typed_mode.gk` | o mesmo programa nos dois modos: `interface`/arrow tipados vs. `class` com inferência |
| `auth.gk` | autenticação retornando `(ok, motivo)`: falha mostra a razão, não só `false`; inferência em `common/`, assinatura explícita e GkDoc em `typed/` |
| `void.gk` | resultado inferido em `common/`, `void` explícito em `typed/`, com saída idêntica |

Os exemplos `invalid_*.gk` são negativos e ficam na raiz (compartilhados):
`examples/check.sh` confirma que `gecko build` os rejeita com mensagem, arquivo,
linha e coluna corretos. Todos mostram um fragmento numerado do código, com
destaque de sintaxe Gecko e carets no trecho ofendido; a mensagem aparece uma
vez no título e o caminho uma vez no ponteiro. As cores aparecem quando a saída
é um terminal ou `GECKO_COLOR=always`. `switch_shared_scope.gk` também fica na
raiz: `check.sh` confirma que o compilador rejeita o uso de uma variável
compartilhada depois do `switch`. Os exemplos `common_*.gk` da raiz demonstram
anotações explícitas em modo common onde elas são necessárias;
`common_pointers.gk` cobre inferência de ponteiros (`new`, `&valor`, `*p`,
parâmetros e resultados de ponteiro, valores de método e `null`), e
`common_null_safety.gk` infere o resultado opcional sem `?` enquanto mantém
`?.`, `??` e `!`. Receivers de métodos continuam com tipo explícito mesmo em
modo common. `local_package.gk` e `lib/greet.gk` ficam na raiz porque dependem
de um pacote local via `gpm`. O diretório `source-root/` demonstra o campo
opcional `source.root`: `check.sh` valida imports `pgk` e `pgk/models`
resolvidos para `src` e `src/models`, preservação do campo por `gpm`, uso
simultâneo de um módulo `gpm`, e rejeição do prefixo antigo `gecko.local/...` e
de raízes absolutas ou que saem do projeto.

O diretório `testing/` é um projeto completo de testes: `cart.test.gk`
(pacote `main`, com `describe`/`it`/`expect`/`beforeEach` de
`gecko/test`) e `pricing/pricing.test.gk` (pacote biblioteca) rodam com
`gecko test`; `check.sh` valida a suíte, o filtro `-name` e a saída do
programa. Veja `doc/gecko-testing.md`.

Os diretórios `source-imports/`, `alias-only/` e `alias-collision/` são projetos
completos usados por `check.sh`: o primeiro cobre `source.root`, imports locais
curtos, aliases com fallback e `$root`, `-module`, preservação dos campos pelo
`gpm`, dependências de módulo e paridade de saída com o programa de
referência em `source-imports/reference/` (fixture interna de paridade); o segundo cobre aliases e o caminho
`gecko.local/<nome>` quando não há `source.root`; o terceiro cobre aliases que
substituem nomes da biblioteca padrão e de dependências.

| Arquivo | Erro esperado |
| --- | --- |
| `invalid_missing_parens.gk` | condição sem parênteses |
| `invalid_case_block.gk` | `case` sem bloco `{ ... }` |
| `invalid_public_case.gk` | `public case` (não suportado) |
| `invalid_private_case.gk` | `private case` (não suportado) |
| `invalid_switch_decl.gk` | declaração que não é `var` antes do primeiro `case` |
| `invalid_switch_duplicate.gk` | nome compartilhado duplicado no mesmo `switch` |
| `invalid_typed_switch_var.gk` | variável compartilhada sem tipo em modo `typed` |
| `invalid_short_decl.gk` | uso de `:=` |
| `invalid_super.gk` | `super` sem `extends` |
| `invalid_interface_field.gk` | campo de interface sem `:` |
| `invalid_class_name.gk` | classe com nome não PascalCase |
| `invalid_interface_name.gk` | interface com nome não PascalCase |
| `invalid_parent_class_name.gk` | pai de `extends` com nome não PascalCase |
| `invalid_export.gk` | lista de `export` vazia |
| `invalid_export_interface_field.gk` | campo de interface exportado diretamente (use `export { User }`) |
| `invalid_func_literal.gk` | condição sem parênteses dentro de literal de função |
| `invalid_method.gk` | condição sem parênteses dentro de método de classe |
| `invalid_range_short_decl.gk` | `:=` no cabeçalho de `range` |
| `invalid_default_block.gk` | `default` sem bloco `{ ... }` |
| `invalid_default_colon.gk` | `default:` com `:` no `switch` (use `default { ... }`) |
| `invalid_default_colon_select.gk` | `default:` com `:` no `select` (use `default { ... }`) |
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
| `invalid_go_import.gk` | import sem `from "module"` |
| `invalid_grouped_import.gk` | bloco de imports agrupados |
| `invalid_typed_func_param.gk` | parâmetro de função sem tipo em modo `typed` |
| `invalid_typed_func_result.gk` | retorno de função com valor sem tipo em modo `typed` |
| `invalid_type_error.gk` | literal numérico atribuído a `string` (`TypeError` com carets) |
| `invalid_gkdoc.gk` | `@param` de GkDoc com nome que não existe na função |
| `invalid_gkdoc_type.gk` | tipo de GkDoc desconhecido |
| `invalid_gkdoc_mismatch.gk` | tipo de GkDoc diferente da anotação explícita |

Blocos GkDoc (`/** ... */`) são preservados pelo formatador; `@param { Tipo }
nome - descrição` é validado contra a assinatura e pode fornecer um tipo
explícito quando desejado. Em `common/`, os exemplos não precisam dele: os
tipos dos parâmetros vêm da inferência. Em `typed/`, `auth.gk` e
`inheritance.gk` mantêm `@param` com o fechamento de uma linha (`...*/`).

Os exemplos não carregam header de copyright: são vitrine para copiar,
cobertos pelo `LICENSE`/`NOTICE` do projeto. As saídas esperadas ficam em
`expected/`.

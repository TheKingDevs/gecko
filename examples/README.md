# Exemplos Gecko

Layout:

| Pasta | Conteúdo |
| --- | --- |
| `common/` | exemplos em modo `common`: 100% inferido, nenhuma anotação de tipo |
| `typed/` | os mesmos programas em modo `typed`: 100% explícito, todo `var`/`const` e parâmetro de arrow com `: Tipo` |
| `annotated/` | modo `common` com anotações onde a sintaxe de tipo é obrigatória (interface, generics, receiver) |
| `projects/` | projetos completos de casos específicos: `source-root`, `source-imports`, `alias-only`, `alias-collision`, `local-package`, `testing`, `parity` |
| `invalid/` | exemplos negativos: cada arquivo deve ser rejeitado com diagnóstico |
| `expected/` | saída esperada compartilhada (`expected/<nome>.txt`) |
| `assets/`, `templates/` | arquivos embutidos pelo exemplo `embed.gk` (`assets/logo.txt`, `templates/home.html`) |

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
> vazios, resultados nomeados e o `include` tipado de `embed` (a anotação
> `[]byte`/`string`/`embed.FS` é obrigatória nos dois modos, sem inferência).
> Seus exemplos ficam em `annotated/`
> (`errors.gk`, `generics.gk`, `interfaces.gk`, `native_interface.gk`,
> `concurrency.gk`, `null_safety.gk`, `pointers.gk`, `print_roles.gk`,
> `explicit_types.gk`, `expected_literals.gk`, `embed.gk`):
> mostram que o modo common também aceita anotações, sem quebrar a regra de
> inferência integral da pasta `common/`.

## Executar

Não há `gecko.json` na raiz do repo nem em `examples/`, então um exemplo
não roda direto do checkout: `gecko run` exige um manifesto alcançável.
Depois de `make build`, copie o exemplo para um projeto temporário com o
`type` da pasta dele — é o que `check.sh` faz automaticamente para cada
exemplo:

```sh
# from the repository root, after `make build`
tmp="$(mktemp -d)"
cp examples/typed/hello_world.gk "$tmp/main.gk"
cat > "$tmp/gecko.json" <<'JSON'
{
  "name": "example",
  "version": "1.0.0",
  "description": "Gecko example.",
  "main": "main.gk",
  "type": "typed",
  "scripts": {}
}
JSON
(cd "$tmp" && "$OLDPWD/bin/gecko" run)  # $OLDPWD is the repo root
```

Para um exemplo de `common/` ou `annotated/`, use `"type": "common"`.

O exemplo `embed.gk` embute arquivos por caminhos relativos ao diretório do
pacote, então copiar só o `.gk` não basta: copie também as pastas de fixture
para o projeto temporário (é o que `check.sh` faz para esse exemplo e para os
`invalid/embed_*.gk`):

```sh
cp -R examples/assets examples/templates "$tmp/"
```

Para validar a suíte inteira (saída esperada, formatação, build, compilação
cruzada, dependências locais e diagnósticos de erro nas duas pastas):

```sh
examples/check.sh
```

`examples/check.sh` roda como parte do smoke, logo faz parte de
`make test` (build + smoke); também pode ser executado sozinho, como
gate próprio.

## Exemplos

Os arquivos marcados com † existem em `typed/` e, em modo common com anotações,
em `annotated/`; os marcados com ‡ existem só em `annotated/`; os demais
existem em `typed/` e em `common/`.

| Arquivo | Recursos |
| --- | --- |
| `hello_world.gk` | `package`, `main`, `println`, comentário |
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
| `native_interface.gk` † | `interface` nativa, tipos `string`/`number`, `export { User }` em bloco (campos inclusos) |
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
| `embed.gk` † | `include` tipado nativo: `[]byte`, `string` e `embed.FS` com padrões literais relativos ao pacote (`assets`, `templates/*.html`), `exists` (arquivo, ausente, diretório, raiz `.`, inválido) e `ReadDir` ordenado; exige copiar `assets/` e `templates/` junto |
| `input.gk` | builtin nativo `input`, com e sem prompt; apara só o terminador (`\n`/`\r\n`), EOF lança erro embrulhando `io.EOF` (Enter vazio retorna `""`); `readLine`/`inputInt`/`parseInt` no doc de sintaxe |
| `visibility.gk` | nome minúsculo privado até o `export { ... }` em bloco, declarações nascendo exportando (`export const`); PascalCase exporta sem marcador |
| `keywords.gk` | palavras contextuais reutilizáveis como nomes (`map`, `type`, `class`, `string`) |
| `shorthand_literals.gk` | arrays, mapas e objetos literais com sintaxe abreviada |
| `expected_literals.gk` ‡ | literal nomeado com tipo esperado: declaração, retorno, argumento, campo aninhado e elemento de mapa (posicional `{1, 2}` é rejeitado) |
| `modes.gk` | o mesmo programa nos dois modos: `interface`/arrow tipados vs. `class` com inferência |
| `auth.gk` | autenticação retornando `(ok, motivo)`: falha mostra a razão, não só `false`; inferência em `common/`, assinatura explícita e GkDoc em `typed/` |
| `enums.gk` | `enum` nominal, variantes, `switch` exaustivo, JSON pelo nome |
| `template_format.gk` | formato em template string com especificador |
| `regressions.gk` | regressões travadas: declarações múltiplas, receive, `errors.As` |
| `print_roles.gk` † | `print`/`println` como valor (string), `error(...)` com causa, `errors.Is` |
| `void.gk` | resultado inferido em `common/`, `void` explícito em `typed/`, com saída idêntica |
| `explicit_types.gk` ‡ | anotações explícitas em modo common: interface, generics, tipo de função/arrow e literal de objeto tipado |
| `pointers.gk` ‡ | inferência de ponteiros: `new`, `&valor`, `*p`, parâmetros e resultados de ponteiro, valores de método e `null` |

Os exemplos de `invalid/` são negativos e compartilhados pelos dois modos:
`examples/check.sh` confirma que `gecko build` os rejeita com mensagem, arquivo,
linha e coluna corretos. Todos mostram um fragmento numerado do código, com
destaque de sintaxe Gecko e carets no trecho ofendido; a mensagem aparece uma
vez no título e o caminho uma vez no ponteiro. A exceção é
`invalid/embed_missing.gk`: padrão de `include` sem match é rejeitado pelo
driver com uma única linha sem frame, nomeando o padrão e o arquivo
declarante por caminho absoluto, e `check.sh` trava exatamente esse formato. As cores aparecem quando a saída
é um terminal ou `GECKO_COLOR=always`. `invalid/switch_shared_scope.gk` é o caso de
backend: `check.sh` confirma que o compilador rejeita o uso de uma variável
compartilhada depois do `switch`. Os exemplos de `annotated/` demonstram
anotações explícitas em modo common onde elas são necessárias;
`annotated/pointers.gk` cobre inferência de ponteiros (`new`, `&valor`, `*p`,
parâmetros e resultados de ponteiro, valores de método e `null`), e
`annotated/null_safety.gk` infere o resultado opcional sem `?` enquanto mantém
`?.`, `??` e `!`. Receivers de métodos continuam com tipo explícito mesmo em
modo common. `projects/local-package/` depende
de um pacote local via `gpm`. O diretório `projects/source-root/` demonstra o campo
opcional `source.root`: `check.sh` valida imports `pgk` e `pgk/models`
resolvidos para `src` e `src/models`, preservação do campo por `gpm`, uso
simultâneo de um módulo `gpm`, e rejeição do prefixo antigo `gecko.local/...` e
de raízes absolutas ou que saem do projeto.

O diretório `projects/testing/` é um projeto completo de testes: `cart.test.gk`
(pacote `main`, com `describe`/`it`/`expect`/`beforeEach` de
`gecko/test`) e `pricing/pricing.test.gk` (pacote biblioteca) rodam com
`gecko test`; `check.sh` valida a suíte, o filtro `-name` e a saída do
programa. Veja `doc/gecko-testing.md`.

Os diretórios `projects/source-imports/`, `projects/alias-only/` e `projects/alias-collision/` são projetos
completos usados por `check.sh`: o primeiro cobre `source.root`, imports locais
curtos, aliases com fallback e `$root`, `-module`, preservação dos campos pelo
`gpm`, dependências de módulo e paridade de saída com o programa de
referência em `projects/source-imports/reference/` (fixture interna de paridade); o segundo cobre aliases e o caminho
`gecko.local/<nome>` quando não há `source.root`; o terceiro cobre aliases que
substituem nomes da biblioteca padrão e de dependências.

| Arquivo | Erro esperado |
| --- | --- |
| `invalid/missing_parens.gk` | condição sem parênteses |
| `invalid/case_block.gk` | `case` sem bloco `{ ... }` |
| `invalid/public_case.gk` | `public case` (não suportado) |
| `invalid/private_case.gk` | `private case` (não suportado) |
| `invalid/switch_decl.gk` | declaração que não é `var` antes do primeiro `case` |
| `invalid/switch_duplicate.gk` | nome compartilhado duplicado no mesmo `switch` |
| `invalid/typed_switch_var.gk` | variável compartilhada sem tipo em modo `typed` |
| `invalid/switch_shared_scope.gk` | uso de variável compartilhada depois do `switch`, rejeitado |
| `invalid/short_decl.gk` | uso de `:=` |
| `invalid/super.gk` | `super` sem `extends` |
| `invalid/interface_field.gk` | campo de interface sem `:` |
| `invalid/class_name.gk` | classe com nome não PascalCase |
| `invalid/interface_name.gk` | interface com nome não PascalCase |
| `invalid/parent_class_name.gk` | pai de `extends` com nome não PascalCase |
| `invalid/export.gk` | lista de `export` vazia |
| `invalid/export_interface_field.gk` | campo de interface exportado diretamente (use `export { User }`) |
| `invalid/func_literal.gk` | condição sem parênteses dentro de literal de função |
| `invalid/method.gk` | condição sem parênteses dentro de método de classe |
| `invalid/range_short_decl.gk` | `:=` no cabeçalho de `range` |
| `invalid/default_block.gk` | `default` sem bloco `{ ... }` |
| `invalid/default_colon.gk` | `default:` com `:` no `switch` (use `default { ... }`) |
| `invalid/default_colon_select.gk` | `default:` com `:` no `select` (use `default { ... }`) |
| `invalid/var_type.gk` | tipo de `var` sem `:` |
| `invalid/param_type.gk` | parâmetro sem `:` |
| `invalid/result_type.gk` | resultado de função sem `:` |
| `invalid/shorthand_object.gk` | entrada de objeto abreviado sem `:` |
| `invalid/shorthand_positional.gk` | literal posicional `{1, 2}` mesmo com tipo esperado (entradas são sempre nomeadas) |
| `invalid/string_int.gk` | `string(int)` não converte para texto (use `strconv.Itoa` ou `string(rune(...))`) |
| `invalid/typed_var.gk` | `var` inferido em modo `typed` |
| `invalid/typed_arrow.gk` | parâmetro de arrow sem tipo em modo `typed` |
| `invalid/typed_ctor_param.gk` | parâmetro de construtor sem tipo em modo `typed` |
| `invalid/typed_method_param.gk` | parâmetro de método sem tipo em modo `typed` |
| `invalid/typed_method_result.gk` | retorno de método com valor sem tipo em modo `typed` |
| `invalid/struct.gk` | `struct` não é sintaxe Gecko |
| `invalid/template_expr.gk` | expressão vazia em template string |
| `invalid/catch.gk` | `catch` sem `try` |
| `invalid/try.gk` | `try` sem `catch` ou `finally` |
| `invalid/arrow.gk` | arrow sem bloco `{ ... }` |
| `invalid/import.gk` | lista de nomes de import vazia |
| `invalid/import_no_from.gk` | sintaxe de import inválida (sem `from "module"`) |
| `invalid/go_import.gk` | import sem `from "module"` |
| `invalid/grouped_import.gk` | bloco de imports agrupados |
| `invalid/typed_func_param.gk` | parâmetro de função sem tipo em modo `typed` |
| `invalid/typed_func_result.gk` | retorno de função com valor sem tipo em modo `typed` |
| `invalid/type_error.gk` | literal numérico atribuído a `string` (`TypeError` com carets) |
| `invalid/gkdoc.gk` | `@param` de GkDoc com nome que não existe na função |
| `invalid/gkdoc_type.gk` | tipo de GkDoc desconhecido |
| `invalid/gkdoc_mismatch.gk` | tipo de GkDoc diferente da anotação explícita |
| `invalid/nil.gk` | `nil` não é sintaxe Gecko (use `null`) |
| `invalid/null_deref.gk` | acesso direto a valor provadamente `null` |
| `invalid/const_for.gk` | `const` como variável de loop |
| `invalid/const_no_value.gk` | `const` sem valor |
| `invalid/var_no_value.gk` | `var` sem tipo e sem valor |
| `invalid/for_empty.gk` | `for ()` não é laço infinito (use `for (true)`) |
| `invalid/for_literal.gk` | variável de loop que não é nome |
| `invalid/for_range_pair.gk` | par `= range` (use `for (k, v of xs)`) |
| `invalid/while_nonbool.gk` | condição de `while` que não é `bool` |
| `invalid/range_arity.gk` | `range(...)` com aridade errada |
| `invalid/export_nonexistent.gk` | exportar símbolo inexistente |
| `invalid/export_duplicate.gk` | export duplicado |
| `invalid/export_duplicate_prefix.gk` | export duplicado via prefixo |
| `invalid/throw_null.gk` | `throw null` (use `throw error(...)`) |
| `invalid/throw_print.gk` | `throw print(...)` não constrói erro |
| `invalid/print_error.gk` | `print(error, ...)` não constrói erro |
| `invalid/template_format.gk` | especificador de formato inválido em template |
| `invalid/template_format_args.gk` | argumentos dinâmicos de formato em falta |
| `invalid/slice_compare.gk` | comparar slices com `==` |
| `invalid/missing_method.gk` | método/campo inexistente em classe |
| `invalid/enum.gk` | variante duplicada em `enum` |
| `invalid/embed_missing.gk` | padrão de `include` sem nenhum arquivo correspondente |
| `invalid/embed_escape.gk` | padrão de `include` escapando do pacote (`../secret.txt`) |
| `invalid/embed_nonliteral.gk` | padrão de `include` que não é literal de string |
| `invalid/embed_wrong_type.gk` | `include` anotado com tipo que não é `[]byte`, `string` nem `embed.FS` |

Blocos GkDoc (`/** ... */`) são preservados pelo formatador; `@param { Tipo }
nome - descrição` é validado contra a assinatura e pode fornecer um tipo
explícito quando desejado. Em `common/`, os exemplos não precisam dele: os
tipos dos parâmetros vêm da inferência. Em `typed/`, `auth.gk` e
`inheritance.gk` mantêm `@param` com o fechamento de uma linha (`...*/`).

Os exemplos não carregam header de copyright: são vitrine para copiar,
cobertos pelo `LICENSE`/`NOTICE` do projeto. As saídas esperadas ficam em
`expected/`.

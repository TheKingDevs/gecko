# Diagnósticos

Todo erro do Gecko tem a mesma forma para humano e para máquina: o
frame de texto que o terminal mostra e o objeto estruturado que IDEs
e agentes consomem nascem do mesmo modelo, então os dois não divergem.

## Texto

```
gecko: error[GK1024]: incompatible types in age
  --> main.gk:5:20
     |
  03 | func main() {
  04 |     var a = 1
> 05 |     var age: int = "twenty"
     |                    ^^^^^^^^
  06 |     println(age)
  07 |     println(a)
     |
expected: int
received: string
help: convert the value to an integer, for example with strconv.Atoi, or change the declared type
```

O frame traz contexto (±2 linhas), span sublinhado e, quando a
categoria é clara, código estável, `expected`/`received` e `help`
acionável em linhas próprias. Sem código, o título é só `error:`.

## JSON: `-json`

`gecko build -json`, `gecko run -json` e `gecko test -json` imprimem
**um objeto JSON por diagnóstico, um por linha, em stderr**, e nada
mais no lugar do diagnóstico. O código de saída é o mesmo da forma em
texto. Em `gecko test`, só os diagnósticos de compilação viram JSON;
o resultado dos testes continua texto. Em `gecko run`, tudo depois de
`--` pertence ao programa e nunca é lido como flag.

```json
{"schemaVersion":1,"severity":"error","code":"GK1024","message":"incompatible types in age","file":"main.gk","line":5,"column":20,"endColumn":28,"expected":"int","received":"string","help":"convert the value to an integer, for example with strconv.Atoi, or change the declared type"}
```

### Contrato (schemaVersion 1)

| Campo | Tipo | Presença |
|---|---|---|
| `schemaVersion` | int | sempre; versão deste contrato |
| `severity` | string | sempre; hoje só `"error"` |
| `code` | string | só onde a categoria já tem código estável |
| `message` | string | sempre; a mesma frase do título em texto |
| `file` | string | quando há arquivo; caminho relativo ao diretório atual quando possível |
| `line`, `column` | int | quando há posição; 1-based |
| `endColumn` | int | coluna logo após o span sublinhado, na mesma linha |
| `expected`, `received` | string | só em incompatibilidade de tipos conhecida |
| `help` | string | só quando há correção concreta para ensinar |

Dentro de uma versão, campos só são adicionados — nunca renomeados
nem removidos. Mudança incompatível sobe o `schemaVersion`.

Erros sem forma de diagnóstico (manifesto inválido, por exemplo)
viram um objeto só com `schemaVersion`, `severity` e `message`.
O texto limita a 20 diagnósticos para leitura humana; o JSON emite
todos os que o compilador reportou.

## Códigos estáveis

Código é promessa de estabilidade, então o catálogo cresce por
categoria, não por mensagem: um código nomeia a categoria do erro e
não muda quando a frase do diagnóstico é reescrita. Hoje:

| Código | Categoria | Exemplo |
|---|---|---|
| `GK1001` | sintaxe (a fonte não é sintaxe Gecko) | `error[GK1001]: ':=' is not Gecko syntax: use 'var name = value'` |
| `GK1002` | nome indefinido | `error[GK1002]: undefined: nope…` |
| `GK1003` | null-safety (uso sem guarda de valor que pode ser `null`; `null` onde só um opcional cabe) | `error[GK1003]: "user" is always null here: use 'user?.name'` |
| `GK1004` | enum inválido (switch não-exaustivo, variante inexistente, duplicada ou com valor) | `error[GK1004]: switch over Color is not exhaustive: missing Color.Blue…` |
| `GK1005` | export inválido (nome inexistente, duplicado ou forma sem suporte) | `error[GK1005]: cannot export "missing"…` |
| `GK1006` | aridade (número de argumentos diferente do declarado; cardinalidade do `include`) | `error[GK1006]: take expects 1 argument (int), but got 2…` |
| `GK1007` | membro inexistente ou inacessível (field, método ou membro de pacote) | `error[GK1007]: *Dog has no field or method "speek"…` |
| `GK1008` | grafia `boolean` (o único nome é `bool`) | `error[GK1008]: boolean is not a type in Gecko: use bool` |
| `GK1009` | forma antiga de loop | `error[GK1009]: for () is not an infinite loop: use 'for (true) { ... }'` |
| `GK1010` | import não resolvido ou não usado | `error[GK1010]: cannot find package "nope/nope"…` |
| `GK1011` | redeclaração ou duplicado no mesmo escopo | `error[GK1011]: "f" is already declared in this package…` |
| `GK1012` | atribuição a `const`, a field `readonly` ou a alvo que não é variável | `error[GK1012]: name is readonly in class Person` |
| `GK1013` | conversão inválida | `error[GK1013]: cannot convert xs to int` |
| `GK1014` | retorno faltante ou inválido (número de valores diferente do declarado) | `error[GK1014]: missing return…` |
| `GK1015` | uso de valor `void` como valor | `error[GK1015]: noop() (no value) used as value` |
| `GK1024` | tipos incompatíveis (literal contra anotação, valor contra tipo esperado) | `error[GK1024]: incompatible types in age` |

O `include` tipado de arquivos embutidos (ver
[Embedded files](gecko-syntax.md#embedded-files)) reusa essas
categorias, sem código próprio: forma errada da declaração (`var`,
`const` local, sem anotação, `embed.include`, padrão que não é literal
double-quoted) e padrão inválido ou fora da forma canônica são
`GK1001`; cardinalidade — diretório ou vários arquivos numa anotação
`[]byte`/`string`, que exige exatamente um arquivo — é `GK1006`; e
anotação fora das três formas (`[]byte`, `string`, `embed.FS`),
incluindo tipo derivado ou nomeado, é `GK1024`.

Os números `GK1016`–`GK1023` não estão atribuídos: a lacuna entre
`GK1015` e `GK1024` não é categoria nem promessa — código novo só nasce
quando uma categoria ganha forma clara, e nenhum diagnóstico emite um
número dessa faixa hoje.

O mesmo código vale venha o diagnóstico do frontend ou da tradução
do compilador: é a categoria que tem dono, não o sítio. A
classificação é uma tabela única no frontend
(`gkDiagCodeFor`), consultada pelas duas camadas, então texto e
JSON nunca discordam do código.

O span sublinhado cobre o token apontado na fonte original —
identificador, literal string/char/template, número ou membro de
selector (`.speek`) — e o `endColumn` do JSON é a coluna logo após
esse mesmo span. Operadores e chaves apontados pelo compilador
continuam com um caractere, que é o tamanho do token.

Categorias ainda sem código, de propósito: exigência de tipo
explícito do modo `typed`, divergência de GkDoc, nome declarado e
não usado, limites de complexidade de expressão e erros sem forma
de diagnóstico (manifesto, import duplicado). Sem código, o título
é só `error:` e o campo `code` não aparece no JSON — código errado
seria pior que código nenhum.

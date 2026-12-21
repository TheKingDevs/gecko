# Diagnósticos

Todo erro do Gecko tem a mesma forma para humano e para máquina: o
frame de texto que o terminal mostra e o objeto estruturado que IDEs
e agentes consomem nascem do mesmo modelo, então os dois não divergem.

## Texto

```
gecko: error[GK1024]: incompatible types in age
  --> src/user.gk:4:18
     |
  03 | func main() {
> 04 |   var age: int = "twenty"
     |                  ^^^^^^^^
  05 |   println(age)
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
{"schemaVersion":1,"severity":"error","code":"GK1024","message":"incompatible types in age","file":"src/user.gk","line":4,"column":18,"endColumn":26,"expected":"int","received":"string","help":"convert the value to an integer, for example with strconv.Atoi, or change the declared type"}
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
categoria, não por mensagem. Hoje:

| Código | Categoria |
|---|---|
| `GK1024` | tipos incompatíveis (literal contra anotação, valor contra tipo esperado) |

O mesmo código vale venha o diagnóstico do frontend ou da tradução
do compilador: é a categoria que tem dono, não o sítio.

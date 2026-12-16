# Gecko

**Sintaxe que você já conhece. Binário nativo. Sem Go instalado.**

Gecko é uma linguagem compilada com cara de TypeScript/Python — classes,
imports ES, inferência de tipos — que compila `.gk` direto para executável
nativo com o compilador distribuído junto. A biblioteca padrão já é Gecko:
**278 pacotes** escritos em sintaxe Gecko nativa e embarcados na
distribuição. E enquanto não há registry próprio, qualquer módulo Go
funciona como dependência, compilado ao lado do seu código.

[English version](README-EN.md) ·
[Exemplos](src/gecko/examples) ·
[Diagramas](diagrams) ·
[Arquitetura](doc/gecko-toolchain.md) ·
[Sintaxe](doc/gecko-syntax.md)

```gk
package main

import http from "net/http"
import fmt from "fmt"

class Greeter {
	constructor(name) {
		this.name = name
	}

	hello() {
		return fmt.Sprintf("Olá, %s!", this.name)
	}
}

func main() {
	var g = new Greeter("Gecko")
	println(g.hello())

	var scores = {"Ana": 30, "Bia": 25}
	println("Ana:", scores["Ana"], "Bia:", scores["Bia"])

	http.HandleFunc("/", func(w: http.ResponseWriter, r: *http.Request) {
		fmt.Fprintln(w, g.hello())
	})
	println("ouvindo em :8080")
	http.ListenAndServe(":8080", null)
}
```

## Comece em 1 minuto

```sh
git clone https://github.com/TheKingDevs/gecko.git
cd gecko && make dist          # distribuição autocontida em dist/gecko
export PATH="$PWD/dist/gecko/bin:$PATH"

mkdir hello && cd hello
gpm init -y                    # cria gecko.json
# escreva o main.gk acima
gecko run                      # compila e executa
gecko build -o hello           # binário nativo, sem Go na máquina
GKOS=windows GKARCH=amd64 gecko build -o hello.exe   # cross-compile
```

`make dist` é o único passo que usa Go (bootstrap interno, árvore de
referência pinada). Quem recebe a distribuição — `bin/gecko`, `bin/gpm` e
`libexec/gecko/goroot` — não precisa de Go, Python nem bash para buildar.

## Por que Gecko

- **`.gk` → executável, direto.** Sem Go intermediário, sem fallback, sem
  toolchain externa. O compilador patchado vai junto na distribuição.
- **Stdlib em Gecko nativo.** 278 pacotes embarcados — a std pública
  praticamente toda e todo o `internal/*` — escritos na própria linguagem
  ([lista](src/gecko/compiler/migrated-std.txt)).
- **Dois modos, um compilador.** `common` infere tudo; `typed` exige
  `: Tipo` explícito. Mesma saída, você escolhe o rigor.
- **Módulos Go funcionam hoje.** `gpm add github.com/...` resolve pelo
  proxy público de módulos, verifica checksum de verdade e compila as
  deps `.go` ao lado das suas `.gk`.
- **Cross-compile de fábrica.** `GKOS`/`GKARCH` (ou `-os`/`-arch`) para
  Windows, macOS, Linux, BSD, plan9, js/wasm e mais — 38 variáveis `GK*`
  mapeadas e testadas (`gecko env`, `make env-check`).
- **Pacotes com verificação.** `gpm verify` re-hasheia o cache e confere
  vulnerabilidades no OSV; `gpm audit` aplica as correções.

## Performance

Sem número inventado: os dois gráficos abaixo vêm de medição real, com a
metodologia ao lado.

**Contra Go** — fixtures do CI ([`bench/baseline.json`](bench/baseline.json),
60 runs, mediana, saída idêntica por SHA256 nos três modos):

```mermaid
xychart-beta
    title "Mediana por fixture no CI (ms, menor é melhor)"
    x-axis ["http-loopback", "map-heavy"]
    y-axis "ms" 0 --> 4.5
    bar "Go" [3.81, 2.70]
    bar "Gecko common" [3.32, 2.35]
    bar "Gecko typed" [3.34, 2.37]
```

| Fixture | Go | Gecko common | Gecko typed | Pico RSS (common) |
| --- | ---: | ---: | ---: | ---: |
| http-loopback | 3,81 ms | **3,32 ms** | 3,34 ms | 6,8 MB |
| map-heavy | 2,70 ms | **2,35 ms** | 2,37 ms | 2,0 MB |

**Contra interpretadores** — mesmo workload determinístico nas três
linguagens (crivo até 300 mil + 100 mil inserções em map, mesma saída),
medido localmente em 2026-12-16: tempo de CPU do processo (inclui startup),
mediana de 21 execuções intercaladas, VM Linux x86_64 compartilhada sob
carga — por isso CPU, não relógio de parede. Gecko v1.0.0 (binário nativo),
Node.js v24.22.1, Python 3.12.3.

```mermaid
xychart-beta
    title "Tempo de CPU mediano, mesmo workload (ms, menor é melhor)"
    x-axis ["Gecko nativo", "Node.js 24", "Python 3.12"]
    y-axis "ms de CPU" 0 --> 200
    bar [7.9, 165.3, 182.8]
```

Ressalva honesta: é um workload curto e o startup dos interpretadores pesa
nele. O ponto não é “23× mais rápido que Python” — é que o Gecko entrega
binário nativo com a ergonomia de linguagem de script, e fica na mesma
faixa do Go nas fixtures do CI. Rode você mesmo: `python3 bench/perf.py`.

## Exemplos

[`src/gecko/examples`](src/gecko/examples) — cada exemplo existe em
[`common/`](src/gecko/examples/common) (inferido) e
[`typed/`](src/gecko/examples/typed) (explícito), com saída esperada em
`expected/` e a suíte inteira validada por `check.sh`:

- **Linguagem:** classes, herança, interfaces, generics, closures,
  try/catch, null-safety, template strings, switch, loops
- **Stdlib:** HTTP, JSON, arquivos, concorrência, collections, strings
- **Erros:** diagnósticos inválidos documentados (`invalid_*.gk`)

## Como funciona

```mermaid
flowchart LR
    A["fontes .gk + gecko.json"] --> B["bin/gecko<br/>staging + validação"]
    B --> C["driver embarcado"]
    C --> D["compilador Gecko patchado<br/>stdlib nativa + deps Go"]
    D --> E["linker"]
    E --> F["executável nativo"]
```

Diagramas completos em [`diagrams/`](diagrams): arquitetura, build,
execução, bootstrap e os fluxos do `gpm`. Detalhe em
[`doc/gecko-toolchain.md`](doc/gecko-toolchain.md).

## Estado do projeto

Funciona hoje: build/run/fmt/env, gpm completo, cross-compile, stdlib
nativa (278 pacotes), módulos Go, CI com gate de performance.

Em andamento, sem maquiagem: a migração de `cmd/*` para Gecko nativo
(compile, link, cgo…), os testes `*_test.gk` da stdlib ainda não migrados,
`os/user` fora do embarque (a ferramenta cgo só aceita nome `.go`),
struct tags sem grafia em shapes, `-cover` ainda não parseia a sintaxe, e
a referência é o Go 1.28 em freeze (pin em
`src/gecko/compiler/BOOTSTRAP_GO_VERSION`) — quando o 1.28 final sair, o
pin sobe.

## Contribuindo

Leia [CONTRIBUTING.md](CONTRIBUTING.md). Bugs e propostas em
[issues](https://github.com/TheKingDevs/gecko/issues), dúvidas em
[discussions](https://github.com/TheKingDevs/gecko/discussions).

Gecko é derivado do Go upstream — créditos a The Go Authors e Google LLC.
Licença estilo BSD em [LICENSE](LICENSE); veja também [PATENTS](PATENTS).
Organização [TheKingDevs](https://github.com/TheKingDevs), autor alisson farias.

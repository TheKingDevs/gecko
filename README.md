<p align="center">
  <img src="doc/assets/gecko-logo.jpg" alt="Logo do Gecko: lagartixa verde sobre a letra G" width="240">
</p>

<h1 align="center">Gecko</h1>

<p align="center"><strong>Escreva. Execute. Crie.</strong></p>

<p align="center">
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml/badge.svg?branch=master" alt="Test"></a>
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml/badge.svg?branch=master" alt="Performance regression"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-BSD--style-green" alt="Licença estilo BSD"></a>
</p>

Gecko é uma linguagem de programação compilada, de propósito geral, com
classes, imports no estilo ES e inferência de tipos. Um programa `.gk`
compila para um executável nativo: sem interpretador, sem runtime para
instalar e sem Go na máquina de quem compila ou de quem executa.

- **Compilador e biblioteca padrão na distribuição.** `gecko build` usa o
  compilador que acompanha o Gecko. A stdlib tem 332 pacotes escritos em
  Gecko — `net/http`, `crypto/tls`, `encoding/json` e o restante da std
  pública e de `internal/*`, mais `gecko/test`
  ([lista](src/gecko/compiler/migrated-std.txt), 333 entradas).
- **Dependências do ecossistema Go.** `gpm add` instala módulos Go pelo
  proxy público, verificando as assinaturas Ed25519 e ML-DSA-44 do
  log de checksums e a prova de inclusão, e compila o código `.go`
  junto com o seu `.gk`. `gpm verify` re-hasheia o cache e consulta o OSV.
- **Dois modos de tipagem.** `common` infere os tipos; `typed` exige
  anotação explícita (`: Tipo`). Os dois produzem a mesma saída.
- **Cross-compile por variável de ambiente.** `GKOS`/`GKARCH` geram
  binários para Windows, macOS, Linux, BSD, plan9, js/wasm e outros alvos,
  a partir de qualquer máquina com a distribuição instalada
  (dependências com cgo exigem compilador C do alvo).

[English version](README-EN.md) ·
[Exemplos](examples) ·
[Diagramas](diagrams) ·
[Arquitetura](doc/gecko-toolchain.md) ·
[Sintaxe](doc/gecko-syntax.md) ·
[Testes](doc/gecko-testing.md)

```gk
package main

import http from "net/http"

class Greeter {
	constructor(name) {
		this.name = name
	}

	hello() {
		return `Olá, ${this.name}!`
	}
}

func main() {
	var g = new Greeter("Gecko")
	println(g.hello())

	var scores = {"Ana": 30, "Bia": 25}
	println("Ana:", scores["Ana"], "Bia:", scores["Bia"])

	http.HandleFunc("/", func(w: http.ResponseWriter, r: *http.Request) {
		println(w, g.hello())
	})
	println("ouvindo em :8080")
	http.ListenAndServe(":8080", null)
}
```

## Instalação

Ainda não há release publicada: hoje o Gecko se instala a partir do
código-fonte, com os comandos abaixo. Quando a primeira release sair,
esta seção passa a apontar para ela.

```sh
git clone https://github.com/TheKingDevs/gecko.git
cd gecko
make bootstrap                 # once: pinned reference tree (stable Go 1.26.0+ + git + network)
export PATH="$PWD/.bootstrap/go-tip/bin:$PATH"
make dist                      # self-contained distribution in dist/gecko
export PATH="$PWD/dist/gecko/bin:$PATH"

mkdir hello && cd hello
gpm init -y                    # creates gecko.json + main.gk
# replace main.gk with the program above
gecko run                      # compile and run
gecko build -o hello           # native binary, no Go on the machine
GKOS=windows GKARCH=amd64 gecko build -o hello.exe   # cross-compile
```

Go só entra no bootstrap/pacotamento interno: `make bootstrap` usa um
Go estável 1.26.0 ou mais novo para construir a árvore pinada e `make dist` usa só essa
árvore — um Go estável sozinho não builda a distribuição (o preflight
diz isso antes de tocar em qualquer arquivo). Com uma distribuição
Gecko anterior, `make build` dispensa os dois: `GKBOOTSTRAP=/caminho/da/distribuicao make build`. Quem recebe a distribuição — `bin/gecko`, `bin/gpm`,
`bin/gecko-lsp` (diagnósticos, hover, go-to-definition e highlighting no editor) e
`libexec/gecko` — não precisa de Go, Python nem bash para buildar.

## Performance

Sem número inventado: os dois gráficos abaixo vêm de medição real, com a
metodologia ao lado.

**Contra Go** — fixtures do CI ([`bench/baseline.json`](bench/baseline.json),
60 runs, mediana, saída idêntica por SHA256 nos três modos):

```mermaid
%%{init: {"themeVariables": {"xyChart": {"plotColorPalette": "#2563eb, #16a34a, #dc2626"}}}}%%
xychart-beta
    title "Mediana por fixture no CI (ms, menor é melhor)"
    x-axis ["http Go", "http common", "http typed", "map Go", "map common", "map typed"]
    y-axis "ms" 0 --> 4.5
    bar "Go" [3.81, 0, 0, 2.70, 0, 0]
    bar "Gecko common" [0, 3.32, 0, 0, 2.35, 0]
    bar "Gecko typed" [0, 0, 3.34, 0, 0, 2.37]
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
faixa do Go nas fixtures do CI. As fixtures do CI reproduzem com
`python3 bench/perf.py`; o workload contra interpretadores foi medido
localmente e o script dele não está no repo.

## Exemplos

[`examples`](examples) — pares em [`common/`](examples/common) (inferido) e
[`typed/`](examples/typed) (explícito), variantes com anotação obrigatória em
[`annotated/`](examples/annotated), projetos completos em
[`projects/`](examples/projects), saída esperada em `expected/` e a suíte
inteira validada por `check.sh`:

- **Linguagem:** classes, herança (inclusive entre pacotes), enum nominal,
  interfaces, generics, closures, try/catch, null-safety, template
  strings, switch exaustivo, loops
- **Stdlib:** HTTP, JSON, arquivos, concorrência, collections, strings
- **Erros:** diagnósticos inválidos documentados (`invalid/`)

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

Funciona hoje: build/run/test/fmt/cache/env/version, `gpm` com init de 3
perguntas e `@latest` resolvido para a versão concreta no manifesto,
tier `-fast` só em run/test, cross-compile, stdlib nativa (332 pacotes
+ `gecko/test`), módulos Go, CI com gate de performance.

Em andamento, sem maquiagem: o frontend de produção já é o migrado em
Gecko, mas o bootstrap de um checkout limpo ainda usa o overlay stage0
(deletá-lo exige bootstrap a partir de uma release anterior, e nenhuma
release foi publicada); os testes herdados da stdlib executados são um
subset representativo, não a suíte inteira; não há relatório de
cobertura (sem flag `-cover`); e a
referência é o `go1.28rc1`, o release candidate do Go 1.28 em freeze
(pin em `src/gecko/compiler/BOOTSTRAP_GO_VERSION`) — quando o 1.28 final
sair, o pin sobe.

## Documentação

- [Sintaxe da linguagem](doc/gecko-syntax.md)
- [Testes](doc/gecko-testing.md) — `*.test.gk`, `describe`/`it`/`expect`
- [Diagnósticos](doc/gecko-diagnostics.md) — códigos estáveis e saída JSON
- [Toolchain e distribuição](doc/gecko-toolchain.md) — build, bootstrap,
  variáveis `GK*`, gates de validação
- [Exemplos](examples) e [diagramas](diagrams)
- [Notas da próxima versão](doc/next)

## Contribuindo

Leia [CONTRIBUTING.md](CONTRIBUTING.md). Bugs e propostas em
[issues](https://github.com/TheKingDevs/gecko/issues), dúvidas em
[discussions](https://github.com/TheKingDevs/gecko/discussions).

## Segurança

Vulnerabilidades são reportadas de forma privada, nunca em issue pública:
veja [SECURITY.md](SECURITY.md). Até a primeira release, só a `master`
recebe correções.

## Licença

Copyright 2026 The Gecko Authors (alisson farias and TheKingDevs) —
"The Gecko Authors" é o nome coletivo dos titulares do Gecko,
alisson farias e a organização
[TheKingDevs](https://github.com/TheKingDevs).

O código escrito para o Gecko é distribuído sob a licença estilo BSD
de três cláusulas em [LICENSE](LICENSE). Porções derivadas do projeto
Go (https://github.com/golang/go), Copyright 2009 The Go Authors e
Google LLC, permanecem sob a mesma licença, com o aviso de patentes em
[PATENTS](PATENTS). Componentes vendorizados e de terceiros mantêm os
titulares e licenças próprios. A atribuição por origem de cada arquivo
está detalhada em [LICENSE](LICENSE) e [NOTICE](NOTICE).

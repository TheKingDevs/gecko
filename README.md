<p align="center">
  <img src="doc/assets/gecko-emblem.png" alt="Oscar, o mascote do Gecko: lagartixa verde sobre a letra G" width="180">
</p>

<p align="center"><sub>Oscar, o mascote oficial da linguagem.</sub></p>

<h1 align="center">Gecko</h1>

<p align="center">
  <strong>Linguagem de backend fácil, rápida e multiplataforma.</strong><br>
  Um programa <code>.gk</code> compila para um executável nativo — sem
  interpretador, sem runtime para instalar e sem Go na máquina de quem
  compila ou de quem executa.
</p>

<p align="center">
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml/badge.svg?branch=master" alt="Test"></a>
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml/badge.svg?branch=master" alt="Performance regression"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-BSD--style-green" alt="Licença estilo BSD"></a>
</p>

O Gecko nasceu do compilador do Go e está saindo do ecossistema Go rumo
à independência: sintaxe própria com classes, herança, imports no estilo
ES, inferência de tipos, null-safety com fluxo, enum nominal com switch
exaustivo e erro como valor. A compatibilidade com módulos Go é uma
ponte — dependências `.go` compilam junto com o seu `.gk` —, não o
destino.

- **Backend pronto na stdlib.** 332 pacotes escritos em Gecko, incluindo
  `net/http`, `crypto/tls` e `encoding/json`, mais `gecko/test`
  ([lista](src/gecko/compiler/migrated-std.txt)). Deploy é um binário só.
- **Dois modos de tipagem.** `common` infere os tipos; `typed` exige
  anotação explícita (`: Tipo`). Os dois produzem a mesma saída.
- **Dependências verificadas.** `gpm add` instala módulos pelo proxy
  público conferindo as assinaturas Ed25519 e ML-DSA-44 do log de
  checksums e a prova de inclusão; o build nunca busca rede.
- **Cross-compile por variável de ambiente.** `GKOS`/`GKARCH` geram
  binários para Windows, macOS, Linux, BSD, plan9, js/wasm e outros
  alvos (dependências com cgo exigem compilador C do alvo).
- **Ferramentas no mesmo binário.** `gecko build/run/test/fmt/cache`,
  diagnósticos com códigos estáveis e saída JSON, e `gecko-lsp` com
  diagnósticos, hover e go-to-definition no editor.

[English version](README-EN.md) ·
[Exemplos](examples) ·
[Sintaxe](doc/gecko-syntax.md) ·
[Testes](doc/gecko-testing.md) ·
[Arquitetura](doc/gecko-toolchain.md)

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

	http.HandleFunc("/", func(w: http.ResponseWriter, r: *http.Request) {
		println(w, g.hello())
	})
	println("ouvindo em :8080")
	http.ListenAndServe(":8080", null)
}
```

## Instalação

Ainda não há release publicada: hoje o Gecko se instala a partir do
código-fonte. Quando a primeira release sair, esta seção passa a
apontar para ela.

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

Go só entra no bootstrap interno: `make bootstrap` usa um Go estável
1.26.0 ou mais novo para construir a árvore pinada, e um Go estável
sozinho não builda a distribuição (o preflight diz isso antes de tocar
em qualquer arquivo). Com uma distribuição Gecko anterior,
`GKBOOTSTRAP=/caminho/da/distribuicao make build` dispensa os dois.
Quem recebe a distribuição — `bin/gecko`, `bin/gpm`, `bin/gecko-lsp` e
`libexec/gecko` — não precisa de Go, Python nem bash para buildar.

## Performance

Só número medido, com metodologia: fixtures do CI
([`bench/baseline.json`](bench/baseline.json), 60 runs, mediana, saída
idêntica por SHA256 nos três modos, reproduzível com
`python3 bench/perf.py`).

| Fixture | Go | Gecko common | Gecko typed | Pico RSS (common) |
| --- | ---: | ---: | ---: | ---: |
| http-loopback | 3,81 ms | **3,32 ms** | 3,34 ms | 6,8 MB |
| map-heavy | 2,70 ms | **2,35 ms** | 2,37 ms | 2,0 MB |

## Exemplos

[`examples`](examples) traz pares em [`common/`](examples/common)
(inferido) e [`typed/`](examples/typed) (explícito), variantes com
anotação obrigatória em [`annotated/`](examples/annotated), projetos
completos em [`projects/`](examples/projects) e diagnósticos inválidos
documentados em `invalid/` — a suíte inteira é validada por
`check.sh`. Diagramas de arquitetura, build e bootstrap ficam em
[`diagrams/`](diagrams).

## Estado do projeto

Funciona hoje: build/run/test/fmt/cache/env/version, `gpm` com init de
3 perguntas e `@latest` resolvido para a versão concreta no manifesto,
tier `-fast` só em run/test, cross-compile, stdlib nativa, módulos Go
e CI com gate de performance.

Sem maquiagem: o frontend de produção já é o migrado em Gecko, mas o
bootstrap de um checkout limpo ainda usa o overlay stage0 — deletá-lo
exige bootstrap a partir de uma release anterior, e nenhuma release foi
publicada. Os testes herdados da stdlib executados são um subset
representativo, não a suíte inteira; não há relatório de cobertura; e
a referência é o `go1.28rc1` (pin em
`src/gecko/compiler/BOOTSTRAP_GO_VERSION`) — quando o Go 1.28 final
sair, o pin sobe.

## Documentação

- [Sintaxe da linguagem](doc/gecko-syntax.md)
- [Testes](doc/gecko-testing.md) — `*.test.gk`, `describe`/`it`/`expect`
- [Diagnósticos](doc/gecko-diagnostics.md) — códigos estáveis e saída JSON
- [Toolchain e distribuição](doc/gecko-toolchain.md) — build, bootstrap,
  variáveis `GK*`, gates de validação
- [Notas da próxima versão](doc/next)

## Contribuindo

Leia [CONTRIBUTING.md](CONTRIBUTING.md). Bugs e propostas em
[issues](https://github.com/TheKingDevs/gecko/issues), dúvidas em
[discussions](https://github.com/TheKingDevs/gecko/discussions).

## Segurança

Vulnerabilidades são reportadas de forma privada, nunca em issue
pública: veja [SECURITY.md](SECURITY.md). Até a primeira release, só a
`master` recebe correções.

## Licença e marca

Copyright 2026 The Gecko Authors (alisson farias and TheKingDevs) —
"The Gecko Authors" é o nome coletivo dos titulares do Gecko, alisson
farias e a organização [TheKingDevs](https://github.com/TheKingDevs).

O código escrito para o Gecko é distribuído sob a licença estilo BSD
de três cláusulas em [LICENSE](LICENSE). Porções derivadas do projeto
Go (https://github.com/golang/go), Copyright 2009 The Go Authors e
Google LLC, permanecem sob a mesma licença, com o aviso de patentes em
[PATENTS](PATENTS). Componentes vendorizados e de terceiros mantêm os
titulares e licenças próprios. A atribuição por origem de cada arquivo
está detalhada em [LICENSE](LICENSE) e [NOTICE](NOTICE).

O nome Gecko, a logo e o Oscar, mascote da linguagem, são reservados
ao projeto e não estão cobertos pela licença do código.

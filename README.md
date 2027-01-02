<p align="center">
  <img src="doc/assets/gecko-emblem.png" alt="Oscar, o mascote do Gecko: lagartixa verde sobre a letra G" width="180">
</p>

<p align="center"><sub>Oscar, o mascote oficial da linguagem.</sub></p>

<h1 align="center">Gecko</h1>

<p align="center">
  <strong>Linguagem de backend fácil, rápida e multiplataforma.</strong>
</p>

<p align="center">
  <a href="#comece-agora">Comece agora</a> ·
  <a href="#exemplos">Exemplos</a> ·
  <a href="doc/gecko-syntax.md">Sintaxe</a> ·
  <a href="doc/gecko-testing.md">Testes</a> ·
  <a href="doc/gecko-toolchain.md">Arquitetura</a>
</p>

<p align="center">
  Português · <a href="README-EN.md">English</a>
</p>

<p align="center">
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/test.yml/badge.svg?branch=master" alt="Test"></a>
  <a href="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml"><img src="https://github.com/TheKingDevs/gecko/actions/workflows/perf-regression.yml/badge.svg?branch=master" alt="Performance regression"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-BSD--style-green" alt="Licença estilo BSD"></a>
</p>

> [!WARNING]
> **Prerelease de teste publicada:
> [`v1.0.0-beta.1`](https://github.com/TheKingDevs/gecko/releases/tag/v1.0.0-beta.1).**
> Baixe o executável pronto da sua plataforma e teste sem compilar nada
> e sem Go na máquina. A referência interna ainda é um release
> candidate (`go1.28rc1`), só a `master` recebe correções e a
> compatibilidade ainda pode mudar antes da `v1.0.0`.

Um programa `.gk` compila para um executável nativo — sem
interpretador, sem runtime para instalar e sem Go na máquina de quem
compila ou de quem executa. O Gecko nasceu do compilador do Go e está
saindo do ecossistema Go rumo à independência: a compatibilidade com
módulos Go é uma ponte — dependências `.go` compilam junto com o seu
`.gk` —, não o destino.

- **Sintaxe própria, tipagem em dois modos.** Classes com herança,
  imports no estilo ES, null-safety com fluxo, enum nominal com switch
  exaustivo e erro como valor. No modo `common` os tipos são
  inferidos; no `typed`, a anotação (`: Tipo`) é explícita. Os dois
  produzem a mesma saída.
- **Backend pronto na stdlib.** 332 pacotes escritos em Gecko,
  incluindo `net/http`, `crypto/tls` e `encoding/json`, mais
  `gecko/test` ([lista](src/gecko/compiler/migrated-std.txt)). Deploy é
  um binário só.
- **Dependências verificadas, build sem rede.** `gpm add` instala
  módulos pelo proxy público conferindo as assinaturas Ed25519 e
  ML-DSA-44 do log de checksums e a prova de inclusão; depois disso o
  build consome só o que já foi instalado e verificado.
- **Diagnósticos que ensinam.** Códigos estáveis (`GK1001`…), contexto
  com a linha do erro e saída JSON para ferramentas — o mesmo modelo
  alimenta o terminal e o editor.
- **Cross-compile por variável de ambiente.** `GKOS`/`GKARCH` geram
  binários para Windows, macOS, Linux, BSD, plan9, js/wasm e outros
  alvos (dependências com cgo exigem compilador C do alvo).
- **Arquivos embutidos tipados.** `const logo: []byte =
  include("assets/logo.png")` (ou `string`, ou `embed.FS` para uma
  árvore) embute templates e assets no binário, com guardas contra
  credenciais e symlinks ([guia](doc/gecko-syntax.md#embedded-files)).
- **Ferramentas na mesma distribuição.** `gecko build/run/test/fmt/
  cache`, o gerenciador `gpm` e o `gecko-lsp` com diagnósticos, hover
  e go-to-definition no editor.

## Comece agora

### Baixar pronto (recomendado para testar)

Pegue o arquivo da sua plataforma na
[prerelease `v1.0.0-beta.1`](https://github.com/TheKingDevs/gecko/releases/tag/v1.0.0-beta.1)
— Linux, macOS e Windows em amd64/arm64, e Android arm64 para Termux.
Cada arquivo é autocontido: `bin/gecko`, `bin/gpm`, `bin/gecko-lsp` e
a toolchain embutida, sem Go na máquina. Exemplo em Linux x86_64:

```sh
curl -LO https://github.com/TheKingDevs/gecko/releases/download/v1.0.0-beta.1/gecko-v1.0.0-beta.1-linux-amd64.tar.gz
curl -LO https://github.com/TheKingDevs/gecko/releases/download/v1.0.0-beta.1/SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing   # confira antes de extrair
tar -xzf gecko-v1.0.0-beta.1-linux-amd64.tar.gz
export PATH="$PWD/gecko-v1.0.0-beta.1-linux-amd64/bin:$PATH"

mkdir hello && cd hello
gpm init -y                    # cria gecko.json + main.gk
gecko run                      # compila e executa
gecko build -o hello           # binário nativo, sem Go na máquina
```

Troque `linux-amd64` pelo seu alvo (`linux-arm64`, `darwin-amd64`,
`darwin-arm64`, `windows-amd64`, `windows-arm64`, `android-arm64`).
No Windows, extraia com o `tar` do próprio sistema e ponha a pasta
`bin` no `PATH`. A procedência de cada arquivo se confere com
`gh attestation verify <arquivo> --repo TheKingDevs/gecko`.

### Compilar do código-fonte

```sh
git clone https://github.com/TheKingDevs/gecko.git
cd gecko
make bootstrap                 # uma vez: árvore de referência pinada
export PATH="$PWD/.bootstrap/go-tip/bin:$PATH"
make dist                      # distribuição autocontida em dist/gecko
export PATH="$PWD/dist/gecko/bin:$PATH"

mkdir hello && cd hello
gpm init -y                    # cria gecko.json + main.gk
# substitua main.gk pelo primeiro exemplo abaixo
gecko run                      # compila e executa
gecko build -o hello           # binário nativo, sem Go na máquina
GKOS=windows GKARCH=amd64 gecko build -o hello.exe   # cross-compile
```

| Etapa | Precisa de |
| --- | --- |
| `make bootstrap` (uma vez) | Go estável 1.26.0+, git e rede |
| `make dist` | a árvore pinada do passo anterior |
| Usar a distribuição (`bin/gecko`, `bin/gpm`, `bin/gecko-lsp`, `libexec/gecko`) | nada: sem Go, Python ou bash |
| Cross-compile | `GKOS`/`GKARCH`; compilador C do alvo só se uma dependência usar cgo |

Go só entra no bootstrap interno: um Go estável sozinho não builda a
distribuição, e o preflight diz isso antes de tocar em qualquer
arquivo. Com uma distribuição Gecko anterior,
`GKBOOTSTRAP=/caminho/da/distribuicao make build` dispensa os dois.
Quem baixa a prerelease não precisa de nenhuma dessas etapas: elas
são só para quem compila do código-fonte.

## Exemplos

Cole um exemplo em `main.gk` no projeto criado acima e rode
`gecko run`. A suíte completa, validada por `check.sh`, fica em
[`examples`](examples): pares em [`common/`](examples/common)
(inferido) e [`typed/`](examples/typed) (explícito), variantes com
anotação obrigatória em [`annotated/`](examples/annotated), projetos
completos em [`projects/`](examples/projects) e diagnósticos inválidos
documentados em `invalid/`.

### Um servidor em um binário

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

### Enum que o switch confere inteiro

`enum` é nominal: não é `int` nem `string`, e um `switch` sem uma
variante não compila — o diagnóstico nomeia a que falta.

```gk
package main

enum Status {
	Active
	Paused
	Closed
}

func label(current) {
	switch (current) {
		case Status.Active: {
			return "ativo"
		}
		case Status.Paused: {
			return "pausado"
		}
		case Status.Closed: {
			return "fechado"
		}
	}
}

func main() {
	println(Status.Active, label(Status.Paused))
}
```

### Ausência sem panic

`User?` é o contrato seguro: `?.` atravessa a ausência e `??` dá o
valor padrão, sem checagem manual em cada uso.

```gk
package main

class User {
	constructor(public name: string) {}
}

func find(id: int): User? {
	if (id == 1) {
		return new User("bia")
	}
	return null
}

func main() {
	println(find(1)?.name ?? "sem usuário")
	println(find(2)?.name ?? "sem usuário")
}
```

## Stdlib pronta para backend

A biblioteca padrão vive neste repositório, escrita em Gecko, e viaja
dentro da distribuição — não há pacote para baixar antes do primeiro
servidor.

| Área | Pacotes |
| --- | --- |
| Rede e HTTP | `net/http`, `net`, `net/url`, `net/smtp` |
| Criptografia e TLS | `crypto/tls`, `crypto/x509`, `crypto/sha256`, `crypto/ed25519` |
| Dados | `encoding/json`, `encoding/xml`, `database/sql`, `encoding/csv` |
| Texto e arquivos | `strings`, `regexp`, `os`, `io/fs`, `path/filepath` |
| Concorrência | goroutines e canais da linguagem, `sync`, `context` |
| Testes | `gecko/test` — `describe`/`it`/`expect` em `*.test.gk` |

### Ferramentas

| Comando | O que faz |
| --- | --- |
| `gecko build` / `run` / `test` | compila, executa e testa; `-fast` é tier de desenvolvimento só em run/test |
| `gecko fmt` | formata o código no estilo canônico |
| `gecko cache info` / `clean` | mostra e limpa os caches de build |
| `gpm init` / `add` / `install` | cria o projeto e instala dependências verificadas |
| `gpm run <script>` | roda os scripts do manifesto |
| `gecko-lsp` | diagnósticos, hover e go-to-definition no editor |

### Performance

Só número medido, com metodologia: fixtures do CI
([`bench/baseline.json`](bench/baseline.json), 60 runs, mediana, saída
idêntica por SHA256 nos três modos, reproduzível com
`python3 bench/perf.py`).

| Fixture | Go | Gecko common | Gecko typed | Pico RSS (common) |
| --- | ---: | ---: | ---: | ---: |
| http-loopback | 3,81 ms | **3,32 ms** | 3,34 ms | 6,8 MB |
| map-heavy | 2,70 ms | **2,35 ms** | 2,37 ms | 2,0 MB |

## Segurança, sem prometer o que não fecha

- **Download verificado, build offline.** O `gpm` confere as duas
  assinaturas do log de checksums e a prova de inclusão a cada
  download; o build nunca busca rede e falha fechado se uma
  dependência do lock não estiver instalada.
- **Sandbox opt-in de filesystem.** `gecko test -sandbox` e
  `gpm run -sandbox <nome>` confinam o processo ao projeto via
  Landlock (Linux), falhando fechado onde o kernel não suporta. É
  confinamento de arquivo, **não de rede**: regra de rede do Landlock
  é TCP clássico por porta e o MPTCP atravessa, então nenhuma
  promessa de rede é feita aqui. Script que chama o próprio `gecko`
  dentro do sandbox precisa de `-sandbox-allow` para a distribuição e
  para o cache de build; para testes, prefira `gecko test -sandbox`,
  que confina só os binários de teste.
- **Vulnerabilidades** são reportadas de forma privada, nunca em
  issue pública: veja [SECURITY.md](SECURITY.md).

## Estado do projeto

Funciona hoje: build/run/test/fmt/cache/env/version, `gpm` com init de
3 perguntas e `@latest` resolvido para a versão concreta no manifesto,
tier `-fast` só em run/test, cross-compile, stdlib nativa, módulos Go
e CI com gate de performance.

Sem maquiagem: o frontend de produção já é o migrado em Gecko, mas o
bootstrap de um checkout limpo ainda usa o overlay stage0 — deletá-lo
exige bootstrap a partir de uma release anterior; a prerelease
`v1.0.0-beta.1` é o primeiro passo desse caminho. Os testes herdados da stdlib executados são um subset
representativo, não a suíte inteira; não há relatório de cobertura; e
a referência é o `go1.28rc1` (pin em
`src/gecko/compiler/BOOTSTRAP_GO_VERSION`) — quando o Go 1.28 final
sair, o pin sobe.

## Repositório

| Diretório | Conteúdo |
| --- | --- |
| [`examples/`](examples) | programas pequenos e projetos completos, validados por `check.sh` |
| [`doc/`](doc) | sintaxe, testes, diagnósticos, toolchain e notas da próxima versão |
| [`src/`](src) | CLI, `gpm`, compilador e stdlib em Gecko |
| [`tools/gecko-lsp/`](tools/gecko-lsp) | servidor de linguagem para editores |
| [`bench/`](bench) | fixtures e baseline do gate de performance |
| [`diagrams/`](diagrams) | arquitetura, build e bootstrap em diagramas |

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

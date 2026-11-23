# A Linguagem de Programação Gecko

Gecko é uma linguagem de programação open source e multiplataforma, criada para ser tão rápida quanto Go e tão fácil de aprender quanto TypeScript e Python.

![Imagem do Gecko](https://github.com/TheKingDevs/gecko/raw/master/doc/gecko/fiveyears.jpg)
*Imagem do Gecko por [Renee French][rf], licenciada sob a [licença Creative Commons 4.0 Attribution][cc4-by].*

## Sumário

- [Identidade](#identidade)
- [Download e instalação](#download-e-instalação)
- [Início rápido](#início-rápido)
- [Manifesto do projeto](#manifesto-do-projeto)
- [Gerenciamento de pacotes com gpm](#gerenciamento-de-pacotes-com-gpm)
- [Builds multiplataforma](#builds-multiplataforma)
- [Contribuindo](#contribuindo)
- [Versão em inglês — README-EN.md](README-EN.md)

## Identidade

| Campo | Valor |
| --- | --- |
| Projeto | `gecko` |
| Organização | TheKingDevs |
| Autor | alisson farias |
| Repositório canônico | https://github.com/TheKingDevs/gecko |
| Upstream | https://github.com/golang/go |

Gecko é derivado do projeto Go upstream. Todos os créditos upstream permanecem com The Go Authors e Google LLC. A configuração do projeto fica em [`gecko.json`](gecko.json), que é sempre obrigatório. O arquivo [`gecko-lock.json`](gecko-lock.json) é opcional e é criado pelo `gpm` somente após a instalação de pacotes. Os locais de registro, cache e lockfile são internos ao Gecko e não podem ser configurados por um projeto. Variáveis de linha de comando e de build usam o prefixo `GK` (`GKOS`, `GKARCH`, `GKROOT`, `GKPATH`, `GKPROXY` etc.).

Até que o Gecko tenha sua própria biblioteca padrão e registro, os programas usam a biblioteca padrão do Go por meio da toolchain de bootstrap e os pacotes são resolvidos a partir do proxy público de módulos Go. Isso é um detalhe de implementação: `gecko.json` e os comandos `gpm` permanecem os mesmos quando o registro próprio do Gecko estiver disponível.

A menos que indicado de outra forma, os arquivos de código-fonte do Gecko são distribuídos sob a licença estilo BSD encontrada no arquivo LICENSE. Consulte PATENTS para a concessão de patentes upstream.

### Download e instalação

#### Distribuições binárias

Distribuições binárias oficiais são publicadas em https://github.com/TheKingDevs/gecko/releases.

#### Instalar a partir do código-fonte

```sh
git clone https://github.com/TheKingDevs/gecko.git
cd gecko
make build
```

O build produz `bin/gecko` e `bin/gpm`, ambos na versão **1.0.0**. Execute `make install` para copiá-los para `$HOME/.local/bin`. É necessário ter uma toolchain Go instalada para o bootstrap; o Gecko normaliza as fontes `.gk` para a sintaxe do Go e delega a geração de código nativo a essa toolchain, preservando a velocidade característica do Go e a compilação cruzada.

### Início rápido

```sh
mkdir hello && cd hello
gpm init
cat > main.gk <<'EOF'
package main

import fmt from "fmt"

func main() {
	fmt.Println("hello, gecko")
}
EOF
gecko run
gecko build -o hello
```

### Manifesto do projeto

`gecko.json` é o único arquivo de configuração voltado ao usuário. Um projeto novo contém apenas:

```json
{
  "name": "hello",
  "version": "1.0.0",
  "description": "A Gecko project.",
  "main": "main.gk",
  "scripts": {
    "start": "gecko run",
    "dev": "gecko run",
    "build": "gecko build"
  }
}
```

`gpm init` pergunta pelos campos acima em um questionário estilo npm, com os próprios prompts do Gecko; `gpm init -y` aceita os valores padrão sem interação.

`main` é a entrada padrão para `gecko build` e `gecko run` quando nenhum caminho é informado. `outDir` é opcional e não é escrito pelo `gpm init`; quando você o adiciona, `gecko build` grava o binário nesse diretório em vez de `bin/`. Caminhos relativos são resolvidos a partir do diretório que contém `gecko.json`, e um `-o` explícito continua tendo precedência. `gecko version` e `gpm version` funcionam sem um `gecko.json`. Os scripts são executados pelo `gpm`, não pelo compilador: use `gpm run <name>` para qualquer script, ou as abreviações `gpm start`, `gpm dev` e `gpm build` para os nomes convencionais. `dependencies` e `devDependencies` são a fonte da verdade para o `gpm`, mas são omitidas até que o primeiro pacote seja instalado. Uma instalação normal adiciona `dependencies`; `-D` / `--save-dev` adiciona `devDependencies`. Configurações de registro, cache de pacotes e lockfile estão deliberadamente ausentes: o Gecko mantém esses padrões internamente para que projetos não entrem em conflito entre si. Chaves extras são ignoradas.

`source.root` e `alias` são opcionais. Com `"source": { "root": "src" }`, todos os `.gk` de `src/` entram no build e imports locais podem ser curtos, como `import user from "model/user"`. O nome do módulo gerado é o nome do projeto sanitizado; sem `source.root`, o esquema antigo `gecko.local/<nome>` permanece. Em `alias`, cada chave aponta para uma lista de diretórios relativos e `$root` expande para `source.root` (ou para o diretório de `gecko.json`). O primeiro destino existente vence:

```json
{
  "source": { "root": "src" },
  "alias": {
    "@root": ["$root"],
    "@models": ["$root/legacy", "$root/models"]
  }
}
```

Assim, `import config from "@root"` usa a raiz do módulo e `import models from "@models"` usa `src/models` quando `src/legacy` não existe. Um alias também pode substituir um nome da biblioteca padrão ou de uma dependência; fora isso, esses caminhos permanecem normais. `-module <path>` altera o módulo gerado e os imports locais. Specifiers `./`, `../`, absolutos ou com `..` são rejeitados no build, e `gecko fmt` nunca os reescreve.

`gecko build` descobre todos os arquivos `.gk` a partir dos caminhos informados, sempre lê `gecko.json`, aplica as dependências de `gecko-lock.json` (incluindo as dependências de desenvolvimento) quando o lockfile existe e grava um binário nativo (por padrão em `bin/`). As fontes instaladas em `packages/` são usadas primeiro; pacotes globais instalados em `~/.gecko/packages` são usados quando o projeto não tem uma cópia local com o mesmo nome. `gecko run` compila e executa o único pacote `main`. Não existe `gecko init` nem `gecko script`: a configuração de projeto e a execução de scripts pertencem ao `gpm`.

### Gerenciamento de pacotes com gpm

`gpm` (Gecko Package Manager) é uma ferramenta independente, versão 1.0.0, que resolve e instala dependências sem depender do compilador. `gpm init` cria apenas `gecko.json`; `gecko-lock.json` aparece após a primeira instalação de pacote. `gpm add` e `gpm update` gravam tanto o manifesto quanto o lockfile. O compilador apenas lê o lockfile, de modo que os pacotes podem ser gerenciados sem invocar `gecko build`.

`gpm add` serve para alterar do que o projeto depende: exige uma especificação, resolve-a e a registra em `gecko.json` e `gecko-lock.json`. `gpm install` sem argumentos serve para restaurar aquilo que o projeto já declara como dependência: lê as declarações e o lockfile existentes e baixa novamente os fontes (útil após clonar um projeto ou após `gpm clean`). `gpm install <spec>` é uma forma conveniente que se comporta como `gpm add` para a especificação informada.

Tanto `gpm add` quanto `gpm install` sem `-g` copiam os fontes para `packages/` na raiz do projeto e registram as dependências em `gecko.json`/`gecko-lock.json`. Com `-g`, os fontes vão para `~/.gecko/packages` e `~/.gecko/global-lock.json`, sem tocar nos arquivos do projeto. O lockfile guarda os checksums do registro, que o compilador continua usando durante o build.

```sh
gpm init                                  # criar gecko.json
gpm add example.com/greet=../local-greet  # adicionar um pacote local (grava o lockfile)
gpm add example.com/lib                   # adicionar a versão mais recente
gpm add example.com/lib@v1.2.3             # adicionar uma versão específica
gpm add example.com/lib@latest             # adicionar explicitamente a versão mais recente
gpm add -D example.com/test@v1.0.0         # adicionar às devDependencies
gpm install                               # instalar todos os pacotes declarados
gpm install example.com/lib               # instalar um pacote, adicionando-o se necessário
gpm install example.com/lib@v1.2.3         # adicionar ou mudar para uma versão específica
gpm install example.com/lib@latest         # adicionar ou mudar para a versão mais recente
gpm list                                  # listar pacotes declarados e travados
gpm run <script>                          # executar um script de gecko.json
gpm start                                 # executar o script "start"
gpm dev                                   # executar o script "dev"
gpm build                                 # executar o script "build"
gpm search greet                          # buscar no registro completo de pacotes
gpm search --limit 50 --json greet        # resultados legíveis por máquinas
gpm show example.com/greet                # mostrar um pacote travado ou em cache
gpm info example.com/lib@v1.2.3            # mostrar metadados do registro
gpm verify                                # verificar novamente os checksums em cache
gpm update example.com/lib                # mover um pacote para a versão mais recente
gpm remove example.com/greet              # remover uma dependência
gpm clean                                 # limpar ./packages do projeto
```

Por padrão, os pacotes são instalados no projeto e registrados em `gecko.json`/`gecko-lock.json`. Adicione `-g` ou `--global` a `add`, `install`, `remove`, `list`, `show`, `verify` ou `clean` para trabalhar com pacotes do usuário:

```sh
gpm add -g example.com/tool                # instalar para o usuário atual
gpm install -g                             # reinstalar todos os pacotes do usuário
gpm list -g                                # listar pacotes do usuário
gpm show -g example.com/tool               # inspecionar um pacote do usuário
gpm verify -g                              # verificar os checksums do usuário
gpm remove -g example.com/tool             # remover um pacote do usuário
gpm clean -g                               # limpar o cache de pacotes do usuário
```

Os pacotes globais ficam no diretório Gecko do próprio usuário, com um `global-lock.json` separado; eles nunca modificam o manifesto nem o lockfile do projeto. A resolução é semelhante à do npm: declarações, lockfile e fontes em `packages/` têm precedência; pacotes globais são usados como fallback quando não existe uma cópia local. Assim, `gpm show`, `gpm info`, `gpm list` e `gecko build` encontram bibliotecas instaladas nos dois escopos, e um pacote local com o mesmo nome sempre vence o global. As flags global e dev não podem ser combinadas. Comandos com `-g` não exigem `gecko.json`: funcionam em qualquer diretório. Sem `-g`, todos os comandos `gpm` continuam exigindo um `gecko.json` acessível a partir do diretório de trabalho.

`dependencies` e `devDependencies` são gravadas somente quando um pacote é adicionado; `devDependencies` exige `-D` ou `--dev`/`--save-dev`. As mesmas flags funcionam com `gpm remove`, `gpm add` e `gpm install`, que também movem um pacote entre as duas seções. As seções são removidas novamente quando seu último pacote é removido.

`gpm search` consulta o registro público completo de pacotes Go por meio da API JSON do pkg.go.dev, com resultados ordenados por relevância. Use `--limit` (até 100) e `--json` para scripts; `find`, `s` e `se` são aliases. `gpm info` usa o proxy de módulos Go e o banco de dados de checksums como registro de apoio do Gecko. Quando esses serviços estão inacessíveis, `gpm search` recorre ao índice de módulos e depois aos pacotes declarados, travados e em cache nos escopos local e global, `gpm info` recorre aos metadados travados e `gpm show` continua funcionando a partir do lockfile e do cache local. Os endpoints do registro, os diretórios de cache (`packages/` no projeto e `~/.gecko/packages` para o usuário) e o nome do lockfile (`gecko-lock.json`) são fixados pelo Gecko e não podem ser substituídos por um projeto.

### Builds multiplataforma

`make build-cross` compila a CLI do Gecko para Linux, macOS e Windows em amd64 e arm64. As mesmas variáveis funcionam para qualquer projeto Gecko:

```sh
GKOS=linux GKARCH=arm64 gecko build -o app-linux-arm64 ./cmd/app
gecko build -os windows -arch amd64 -o app.exe ./cmd/app
```

As variáveis de ambiente do Gecko usam o prefixo `GK` (`GKOS`, `GKARCH`, `GKPATH`, `GKPROXY`, `GKSUMDB`, `GKTOOLCHAIN` etc.). Elas são traduzidas internamente para o ambiente da toolchain subjacente; arquivos de código-fonte e APIs públicas usam apenas os nomes `GK*`. `GKROOT` identifica o checkout do código-fonte do Gecko e não é repassado à toolchain subjacente. Execute `gecko env` para inspecionar o mapeamento.

### Contribuindo

Gecko é o trabalho de muitos contribuidores. Agradecemos sua ajuda!

Leia as diretrizes de contribuição em [CONTRIBUTING.md](CONTRIBUTING.md) antes de abrir uma issue ou enviar um patch. Relatórios de bugs e propostas são acompanhados em https://github.com/TheKingDevs/gecko/issues e dúvidas são bem-vindas em https://github.com/TheKingDevs/gecko/discussions.

[rf]: https://reneefrench.blogspot.com/
[cc4-by]: https://creativecommons.org/licenses/by/4.0/

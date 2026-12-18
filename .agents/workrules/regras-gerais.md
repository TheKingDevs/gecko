# Regras Gerais

## 1. Entender o projeto antes de agir

- Gecko é linguagem e toolchain próprios: `gecko build` compila `.gk`
  direto para executável nativo com a toolchain distribuída junto
  (`make dist` → `dist/gecko`); usuário final não precisa de Go instalado.
  Go só é permitido no bootstrap/packaging interno e como fonte de módulos
  (dependências `.go` compiladas ao lado das fontes `.gk`).
  - Todo código customizado do projeto vive em `src/`: CLI em
    `src/cmd/gecko/`, gpm em `src/cmd/gpm/`, scripts em
    `src/gecko/scripts/`.
  - A maior parte de `src/` é a árvore derivada do Go (toolchain/stdlib) com
    identificadores renomeados mecanicamente (`.gk`, `gkroot`, `cmd/gecko`,
    `internal/gk*`); o compilador Gecko aceita essa árvore como subconjunto
    compatível de `.gk`. Migrar arquivos para sintaxe Gecko nativa de forma
    incremental e testada; **não "corrigir" renomes** em massa.
- Ler `AGENTS.md` da raiz e instruções locais relevantes (ex.:
  `src/simd/AGENTS.md`) antes de editar.
- Investigar arquivos desconhecidos ou mudanças existentes antes de sobrescrever
  ou remover; podem ser trabalho do usuário.

## 2. Build, ambiente e ferramentas

- Não existe `go.mod`/`go.work` na raiz; **não** usar `go test ./...` na raiz.
- Build principal: `make build` (gera `bin/gecko` e `bin/gpm` compilando
  `.gk` com um Gecko de bootstrap: `GKBOOTSTRAP`, senão `dist/gecko` do
  checkout, senão a distribuição é construída antes; sem Go nesse passo).
  `make dist` gera a
  distribuição self-contained em `dist/gecko`, que é o que o usuário final
  instala — validar com PATH sem `go`.
- `bin/`, `dist/`, `pkg/`, `.gecko/` e `.bootstrap/` são artefatos ignorados pelo git;
  reconstruir em vez de depurar binários obsoletos.
- Variáveis de ambiente do Gecko usam prefixo `GK*` (`GKOS`, `GKARCH`,
  `GKPROXY`, `GKSUMDB`, `GKCACHE`, `GKFLAGS`, ...). `GECKO_HOME` aponta para
  a distribuição. Usar `gecko env` para inspecionar a toolchain.
- `make test` = `build` + `smoke`. `make build-cross` faz cross-compilação para
  linux/darwin/windows × amd64/arm64 via `GKOS`/`GKARCH`.
- O `gecko` construído expõe `build`, `run`, `test`, `fmt`, `env`,
  `version`, `help`; não assumir subcomandos inexistentes.
- O harness herdado `src/*.bash`/`src/*.bat` foi removido (exigia o
  `cmd/dist` removido); os gates reais são os targets do Makefile e
  `src/gecko/scripts/*-check.sh`.

## 3. Manifestos, pacotes e scripts

- Comandos de projeto do `gpm` requerem `gecko.json`; `search`, `info`,
  `version`, `help` e comandos `--global` funcionam sem manifesto.
- Manifesto inicial tem `name`, `version`, `description`, `main`, `type` e
  `scripts`; `dependencies`/`devDependencies` são gerenciados pelo `gpm` (não
  editar manualmente sem necessidade clara). `-D`/`--dev` direciona para
  devDependencies.
- `type` aceita `"common"` (padrão quando ausente, com inferência) ou `"typed"`
  (exige tipos explícitos em declarações inferidas e parâmetros de arrow).
- Scripts do projeto rodam via `gpm run|start|dev|build`, **nunca** via `gecko`.
  `start`/`dev`/`build` são nomes de scripts no manifesto, não subcomandos reais.
- `gecko build` lê `gecko.json` e aplica `gecko-lock.json` quando presente.
- `gpm add`/`install` aceitam `module`, `module@version`, `module@latest`; a
  primeira operação relevante cria o lockfile.
- Pacotes resolvem via proxy/checksum DB público de módulos Go; `gpm search` usa
  a API de busca do pkg.go.dev. Não adicionar knobs de configuração para
  endpoints/cache/lockfile internos sem solicitação explícita.

## 4. Convenções de mudança

- Manter mudanças consistentes com estrutura, nomenclatura, estilo e padrões do
  código ao redor.
- Preferir alterações pequenas, focadas e rastreáveis ao objetivo solicitado.
- Reutilizar scripts, helpers, funções e padrões existentes antes de criar novos.
- Evitar suposições sobre comportamento externo não documentado; validar no
  código/ferramentas do repositório.
- Sempre atualizar a skill go gecko-language quando mudar sintaxe, manifesto,
  CLI, diagnósticos ou fluxos de build do Gecko.
- Para arquivos gerados (ex.: SIMD em `src/simd`), verificar
  `head -1 | grep 'Code generated'`, não editar artefatos gerados diretamente e
  regenerar a partir das entradas corretas quando aplicável.
- Respeitar convenções do repositório para PRs/release notes quando a tarefa
  envolver esses artefatos (Gerrit, `doc/next/**`, sem `RELNOTE=yes`, etc.).

## 5. Organização e clareza

- Nomear e estruturar código/regras de forma clara e objetiva.
- Documentar decisões importantes no local apropriado quando necessário para uso
  futuro, sem duplicar documentação existente.
- Manter soluções simples, previsíveis e fáceis de evoluir.

## 6. Branches semânticas e commits

Usar branches semânticas para manter a organização sempre. A quantidade de
branches é a mínima necessária: branches semânticas permanentes, uma por tipo
de trabalho, e **nenhuma branch usa sufixo** — nunca `branch/alguma-coisa`,
que cria diversas branches e quebra a organização.

```text
gecko
├─ fix       apenas correções
├─ feat      apenas novos recursos
├─ styles    apenas modificações de estilo e detalhes
├─ docs      apenas documentação e comentários
├─ refactor  refatoração de códigos/recursos
├─ test      apenas testar protótipos de recursos antes de implementar
├─ build     (ou release — nome ainda a definir) gerar os executáveis
│            finais de gecko, gpm, fmt e lsp para distribuição
└─ outras    apenas quando e se necessário, também sem sufixo

master       branch final, onde tudo das outras branches é mesclado
```

- `fix`: apenas correções. Commits também semânticos, no mesmo tipo da
  branch: `fix: detalhes` ou `fix(ref): detalhes`.
- `feat`: apenas novos recursos, seguindo a mesma lógica de commits
  (`feat: detalhes`, `feat(ref): detalhes`).
- `styles`: apenas modificações de estilo e detalhes.
- `docs`: apenas documentação e comentários.
- `refactor`: refatoração de códigos/recursos.
- `test`: usada só para testar protótipos de recursos antes de serem
  implementados, para não misturar com o trabalho real. Ao commitar de
  verdade, o trabalho vai para a sua branch final (`feat`, `fix` etc.).
- `build` ou `release`: um desses nomes será usado para a branch onde serão
  gerados os executáveis finais do gecko, gpm, fmt e lsp para serem
  distribuídos ao usuário final. O nome ainda será definido; até lá, não
  escolher por conta própria.
- Outras branches semânticas apenas quando e se necessário, sempre sem
  sufixo.
- `master` é a branch final: tudo das outras branches é mesclado nela.
- Commits seguem o mesmo tipo semântico da branch em que estão.

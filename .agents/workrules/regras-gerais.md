# Regras Gerais

## 1. Entender o projeto antes de agir

- Tratar este repositório como um fork "reskinned" do toolchain Go:
  - A maior parte de `src/` usa identificadores renomeados mecanicamente
    (`.gk`, `gkroot`, `cmd/gecko`, `internal/gk*`, etc.).
  - `.gk` não é uma linguagem nova; **não "corrigir" renomes**.
  - `cmd/gecko/main.gk` reverte renomes em tempo de build (ex.: `//gk:`→`//go:`,
    `cmd/gecko`→`cmd/go`, `gkroot`→`goroot`, `internal/gk*`→`internal/go*`).
- Ler `AGENTS.md` da raiz e instruções locais relevantes (ex.:
  `src/simd/AGENTS.md`) antes de editar.
- Investigar arquivos desconhecidos ou mudanças existentes antes de sobrescrever
  ou remover; podem ser trabalho do usuário.

## 2. Build, ambiente e ferramentas

- Não existe `go.mod`/`go.work` na raiz; **não** usar `go test ./...` na raiz.
- Build principal: `make build` (gera `bin/gecko` e `bin/gpm` v1.0.0; requer
  `go` no PATH). `scripts/build-gecko.sh` usa `go` do PATH, não
  `.bootstrap/go/bin/go`.
- `bin/`, `pkg/`, `.gecko/` e `.bootstrap/` são artefatos ignorados pelo git;
  reconstruir em vez de depurar binários obsoletos.
- Variáveis de ambiente do Gecko usam prefixo `GK*` (mapeamento 1:1 com Go):
  `GKOS`→`GOOS`, `GKARCH`→`GOARCH`, `GKTOOLCHAIN`→`GOTOOLCHAIN`,
  `GKFLAGS`→`GOFLAGS`, etc. Usar `gecko env` para inspecionar.
- `make test` = `build` + `smoke`. `make build-cross` faz cross-compilação para
  linux/darwin/windows × amd64/arm64 via `GKOS`/`GKARCH`.
- `test/README.md` menciona `bin/gecko test`, mas o `gecko` construído atualmente
  expõe apenas `build`, `run`, `env`, `version`, `help`; não assumir subcomandos
  inexistentes.
- `src/all.bash` e `src/run.bash` são harnesses derivados do Go e exigem execução
  com `GKROOT/src` como cwd; `make test` não os executa.

## 3. Manifestos, pacotes e scripts

- Todo comando `gpm` (exceto `version`/`help`) requer `gecko.json`.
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

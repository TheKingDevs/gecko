# Auditoria crítica — 2026-12-17

Auditoria sênior do projeto Gecko: estrutura, código próprio, código migrado,
padrões, segurança, distribuição, processo e QA da linguagem em si.
Método: contagens reais no HEAD, busca de chamadores, verificação de cada
resíduo conhecido no código atual e ~230 programas de QA executados
(30 válidos + ~200 inválidos/hostis). Fato medido e opinião estão separados.

## Veredito em uma frase

O Gecko é um projeto de engenharia séria com uma tese clara e provada
(`.gk` → executável nativo, sem Go para o usuário final), mas a migração
cresceu mais rápido que a verificação: **os gates não provam o código
migrado, a árvore do repo não é a árvore que executa, e a linguagem tem
três buracos centrais (try/catch, null-safety só de açúcar, herança sem
polimorfismo) que precisam de decisão, não de mais migração.**

Notas por área (0–10, opinião ancorada nos fatos abaixo):

| Área | Nota | Resumo |
|---|---|---|
| Tese e arquitetura de build | 8 | Overlay como arquivos reais, pin exato, dist sem Go provada |
| Linguagem (desenho) | 5 | Print/template bons; try/catch, optional e class enganam |
| Código próprio (CLI/gpm) | 6 | Funciona, sem testes próprios, frontend gigante |
| Código migrado | 5 | 278 pacotes embarcados, mas sem gate que os execute |
| Segurança | 5 | Base boa; projeto clonado é o vetor aberto |
| Distribuição/release | 3 | 217 MB com `.git` dentro, sem release, sem cross da dist |
| Processo/CI | 5 | Branches/commits disciplinados; CI não roda testes nem migrate-check |
| Documentação | 6 | Fiel no geral, com contradições vivas (tags, print) |

## 1. Estrutura

Bom e para não mexer: `src/` espelho GOROOT (é o que permite diff/rebase
contra o upstream), overlay do compilador como arquivos reais revisáveis
(21 arquivos, diff contido vs upstream), `migrated-std.txt` explícito e
auditável, pin do Go por SHA completo com fail-closed.

Confunde: `src/gecko` são os pacotes `go/*` renomeados, não "o Gecko";
`src/cmd/gecko` significa duas coisas (CLI própria em `gkmain`/`internal/gk*`
e a árvore do driver `cmd/go` renomeada). Renomear `src/gecko` → `src/go`
segue proposto e aguardando decisão; custo é mecânico (referências em
scripts/docs), benefício é só leitura — não é urgente, mas cada mês que
passa o custo sobe. Não renomear mais nada por estética: a dualidade
GK/GO (env `GK*`, diretivas `//go:` ×13.614, `runtime.GOOS`) é honesta,
porque compatibilidade com Go é feature.

## 2. Código próprio

- Sem nenhum arquivo de teste em `gkcli`/`gpm`; o frontend
  (`gkfrontend/frontend.gk`, ~5.200 linhas) concentra parser, validação e
  printer. A gramática Gecko vive em 4 implementações (overlay syntax,
  overlay go/parser, `src/gecko/parser` embarcado, frontend) + lista de
  keywords no LSP, sem teste de paridade entre elas. Toda mudança de
  linguagem custa até 4 lugares — o `throw print` custou.
- Exports órfãos medidos (sem chamador externo): 10 funções
  (`project.SourceRoot`, `sourcefs.NamesForTree`, `registry.FetchPkgSearch`
  etc.) e 25 dos 28 tipos do `gkfrontend`. API morta, não necessariamente
  código morto — desexportar é faxina barata e segura.
- TODO/FIXME reais nos scripts próprios: zero. Isso é bom e raro.

## 3. Código migrado e padrões

Inventário: 12.293 `.gk`, 34 `.go` (overlay, LSP, paridade — motivos
legítimos), 666 `.s` intocados, 2.039 `*_test.gk` em sintaxe Go renomeada.
278 pacotes embarcados; fora da lista apesar de migrados: `os/user`,
`iter`, `arena`, `simd/*` e outros — nesses a dist serve o Go stock do
pin, não o `.gk` do repo.

Achados por severidade:

- **P0 — Gates não provam o migrado.** CI roda dist+examples+check-direct
  (fuzz desligado). `migrate-check.sh` tem 7.802 linhas, 640 funções,
  574 só `echo skipped-isolated`; as provas das ondas de `cmd/*` são
  comentários históricos, não reexecutáveis, e ele nem está no CI.
  Os 9.868 testes herdados do Go rodam em nenhum gate. Regressão num dos
  278 pacotes só aparece se quebrar build ou exemplo.
- **P0 — Repo ≠ produto.** A dist parte do go-tip pinado + overlay e troca
  278 pacotes; `cmd/compile`, `cmd/link`, vendor etc. executam como Go
  stock enquanto o repo mantém a versão Gecko em paralelo, sem gate de
  drift. Drift hoje é detectado por humano (notas "drift ported" no código).
- **P1 — Campos duplicados sincronizados** (45 grupos, 17 arquivos):
  mutar uma grafia não atualiza a outra; o próprio código admite valor
  stale. É incompatibilidade semântica pública que compila e passa em
  teste raso — o pior tipo.
- **P1 — Forwarding por embedding**: ~2.423 métodos de delegação em 280
  arquivos. Método novo no tipo embutido exige caçar wrappers; nada
  detecta o que falta. Campos duplicados + forwarding têm a mesma raiz:
  **falta grafia de embedding em shape**. Se uma grafia nova for
  priorizada, é essa — apaga as duas maiores dívidas de uma vez.
- **P1 — `export` um por linha: 234.316 linhas.** A grafia agrupada
  existe e é usada 4 vezes. Gerado extremo: 9.550 linhas de export num
  arquivo só. Correção mecânica por área, começando pelos geradores.
- **P1 — Shapes PascalCase internos: 3.607.** PascalCase não significa
  público; é preciso caçar o `export`. Corrigir exige shape minúsculo na
  linguagem — decisão de desenho, não faxina.
- **P2 — Twins `reflect.StructOf`: dívida vencida.** 35 twins em 17
  arquivos existem porque "tags não têm grafia" — mas tags em shape já
  funcionam (fixture no gate, 110 campos com tag). README e doc se
  contradizem. Melhor retorno imediato da lista: mecânico, elimina risco
  posicional silencioso.
- **P2 — Migration notes: 7.361.** Boas onde explicam divergência
  semântica; ruído onde registram sintaxe trivial. Congelar notas novas
  triviais; não fazer faxina retroativa.

## 4. Segurança (10/10 resíduos confirmados no código atual)

Nenhum RCE remoto clássico. O risco real é **projeto clonado não
confiável** e **supply chain sem âncora**:

1. `dep.Path` do lockfile é copiado no build sem confinamento e sem
   conferir checksum (o `gpm verify` confina; o build, não) — média-alta.
2. Fonte local `../`/absoluta copia a árvore inteira (inclusive `.git` e
   segredos) para dentro do projeto, sem teto — média-alta.
3. SSRF: guarda só de IP literal na URL inicial; redirect/DNS rebinding e
   `git+https` sem guarda nenhuma; `http://` aceito — média.
4. Credencial em URL persiste verbatim em manifest/lockfile/info/erros e
   argv do git — média.
5. SumDB sem verificação de assinatura (só TLS) e gpm ignora `GKSUMDB`
   — média, anula a garantia de transparência.
6. Sem lock entre dois `gpm` concorrentes; actions do CI por tag mutável
   (7 usos); frontend sem limite de profundidade (DoS local); `GKFLAGS`
   poderoso por design (igual ao `GOFLAGS`, baixa); `gecko run` não copia
   assets `//go:embed` do projeto (correção, não segurança).

Bom e para não mexer: env `GO*` reservado bloqueado, `GKPRIVATE`/
`GKNOSUMDB`/`GKINSECURE` ignorados de propósito, confinamento de
main/outDir/alias, anti-traversal com tetos no archive, checksum
obrigatório conferido, sem hooks de install, `permissions: contents: read`.

## 5. Distribuição e processo

- Dist de **217 MB com `goroot/.git` de 41 MB dentro** (19% do total,
  vaza histórico do mantenedor). Poda imediata; depois `cover` (7,9 MB,
  CLI nem tem comando), traceviewer, strip. Sem assinatura, sem
  checksums, sem workflow de release, 0 tags — apesar de `SECURITY.md`
  prometer suporte a releases. Dist não cruza plataforma; CI só
  ubuntu/amd64. Contribuidor em checkout limpo sem release anterior não
  builda (a receita da árvore pinada só existe duplicada nos workflows).
- Branches remotas exatamente `docs/feat/master/refactor`, sem sufixo —
  regra cumprida. Mas push em branch semântica não roda CI; quem mergeia
  sem PR descobre a quebra na master. Gate de performance: 25% absoluto,
  2 fixtures, baseline de outro runner — detecta catástrofe, não regressão.

## 6. QA da linguagem (programas executados)

Passou: print/println (tela/writer/string, ordem de avaliação), template
(formatos, aninhado, ternário), generics, arrows com captura, imports ES
nas três formas, goroutine/channel/select, defer/recover, gpm com lib
local, cross-compile 4 alvos, e ~98 diagnósticos bons em código inválido
(inclusive o novo `throw print` ensinando `error(...)`).

Quebrou ou engana (repro mínimo em cada item). Correções seguras feitas
junto desta auditoria, com fixture de regressão e gates verdes: os três
P0, export inexistente/duplicado, validação de format spec/`quote`, causa
nil/não-error de `error(...)`, null em template, arrow `(): int =>` e
`u!.name`. Restam como decisão de desenho: herança, null-safety,
inferência common e as faltas P2.

- **P0** `break`/`continue` dentro de `try` derruba o compilador (panic SSA).
- **P0** `return` dentro de `try`/`catch` não compila — o padrão mais
  comum de try/catch, sem limitação documentada.
- **P0** `var x` sem tipo/valor → panic do frontend; `${1 +}` → ICE do
  backend; `${1 2}` descarta o resto em silêncio.
- **P1** `export` inexistente/typo/duplicado ignorado em silêncio — typo
  em export faz a API pública sumir sem aviso.
- **P1** Format spec de template não valida verbo/tipo (`${42:z}` →
  `%!z(int=42)`), contra a doc; `quote()` idem.
- **P1** `error("x", null)` → mensagem `xnull`; causa não-error aceita e
  colada. Template renderiza null como `<nil>`, print como `null`.
- **P1** Herança sem dispatch virtual e sem subtipo: `describe()` da base
  chama o `speak` da base; `var a: Animal = dog` não compila. Quem
  escreve `class/extends` espera o contrário — decisão ou bug, precisa
  estar na doc em destaque ou mudar.
- **P1** Null-safety é açúcar de ponteiro: `u.name` sem `?.` compila e dá
  SIGSEGV; `User?` é `*User`; slice/map/error anuláveis sem `?`. A
  linguagem vende segurança que não entrega.
- **P1** Inferência common não infere retorno de chamada de pacote;
  campo de classe via `this.x = v` fica `any` e quebra aritmética;
  array de closures vira `[]any` não chamável; `u!.name` não compila.
- **P2** Sem enum, sem set literal, sem static/getter, sem embedding em
  interface, sem alias em import nomeado, sem `?.` em índice — faltas
  aceitáveis se documentadas com mensagem "não suportado" em vez de
  syntax error cru vazando token/lowering (`_geckoThis`, `NewDog`,
  `_geckoPrintln_<hash>` aparecem em erros do usuário).
- Arquivo hostil não crasha (200k parênteses ok), mas cadeia `1+1+...`
  e array aninhado são quadráticos (10k termos = 15s).

## 7. Top 5 riscos

1. Regressão invisível no código migrado (sem gate executando testes).
2. Projeto clonado como vetor (dep.Path + fonte local + SSRF).
3. Divergência repo × produto sem detecção de drift.
4. Linguagem prometendo (null-safety, herança, try/catch) o que não entrega.
5. Supply chain sem âncora (SumDB, actions, dist sem assinatura/release).

## 8. Top 5 próximas ações (em ordem)

1. Rodar subset dos `*_test.gk` da std em CI (precisa `gecko test` ou
   harness via driver) e colocar `migrate-check`/`env-check` no CI.
2. Fechar o vetor projeto-clonado: confinar `dep.Path` no build, fonte
   local com opt-in, validar IP em dial/redirect/git.
3. Podar a dist (`.git` fora já) e criar release assinada com checksums,
   ao menos linux/amd64, com workflow.
4. Decidir e documentar (ou corrigir) herança e null-safety; corrigir
   try/catch (return/break/continue) como superfície central.
5. Grafia de embedding em shape — apaga forwarding e campos duplicados;
   junto, aposentar os 35 twins StructOf usando tags que já existem.

## 9. O que NÃO mexer

Pin exato + overlay como arquivos reais; `migrated-std.txt` explícito;
`.s` e diretivas `//go:`; dualidade GK/GO por compatibilidade;
migration notes de divergência semântica; testes `*_test.gk` em sintaxe
Go antes de existir `gecko test` rodando-os (migrar teste que não executa
é churn); print/template como idioma de saída (o erro era só o papel
Errorf, corrigido: erro é valor, `throw` com template e `error(...)`).

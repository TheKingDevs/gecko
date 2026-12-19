## Compiler {#compiler}

## Assembler {#assembler}

## Linker {#linker}

## Bootstrap {#bootstrap}

The distribution layout is flatter: the bundled toolchain root is now
`libexec/gecko` itself (`libexec/gecko/bin/driver`,
`libexec/gecko/src`, `libexec/gecko/pkg/tool`) instead of the nested
`libexec/gecko/goroot`. `GKROOT` and `GECKO_HOME` keep working as
before, and a previous distribution can still bootstrap a build.

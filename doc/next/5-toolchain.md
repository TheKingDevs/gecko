## Compiler {#compiler}

<!-- github.com/TheKingDevs/gecko/issue/83032 -->

[Generic type aliases](/ref/spec#Alias_declarations) were introduced in
[Gecko 1.24](/doc/go1.24#language), but due to an oversight, the compiler and
[gecko/types] checked for language version Gecko 1.23 instead of Gecko 1.24.
Starting with Gecko 1.28, declaring a generic type alias requires language
version Gecko 1.24 or later. Packages targeting Gecko 1.23 (for instance, via
`go 1.23` in `go.mod`) that declare generic type aliases will now be
rejected unless updated to at least `go 1.24`.
See [issue #83032](/issue/83032).

## Assembler {#assembler}

## Linker {#linker}

## Bootstrap {#boostrap}

<!-- github.com/TheKingDevs/gecko/issue/69315 -->
As mentioned in the [Gecko 1.26 release notes](/doc/go1.26#bootstrap), Gecko 1.28 now requires
Gecko 1.26.0 or later for bootstrap.
We expect that Gecko 1.30 will require a minor release of Gecko 1.28.0 or later for bootstrap.

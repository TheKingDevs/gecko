## Standard library {#library}

The shipped standard library is written in Gecko: 332 packages (the
public std plus `internal/*`) plus `gecko/test`, listed in
`src/gecko/compiler/migrated-std.txt`. Package APIs keep their names;
what changed is the implementation language and that the distribution
carries them as `.gk` sources.

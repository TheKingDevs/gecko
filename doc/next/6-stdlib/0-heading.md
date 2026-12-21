## Standard library {#library}

The shipped standard library is written in Gecko: 332 packages (the
public std plus `internal/*`) plus `gecko/test`, listed in
`src/gecko/compiler/migrated-std.txt`. Package APIs keep their names;
what changed is the implementation language and that the distribution
carries them as `.gk` sources.

On Android, the pure resolver in `net` now reads `resolv.conf` and
`hosts` from `$PREFIX/etc` when the `/etc` files do not exist, which
is where terminal environments on Android keep them. A cross-built
binary running there previously fell back to querying `[::1]:53` and
every hostname lookup failed. Other systems are unchanged: `/etc`
always wins and `PREFIX` is never consulted off Android.

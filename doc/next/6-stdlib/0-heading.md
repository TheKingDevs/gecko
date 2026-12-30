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

`crypto/tls` session resumption now always requires the previously
verified chain path when revalidating a cached session against the
current roots, instead of accepting any successful verification. A
root removed from the trust store but cross-signed by another trusted
CA could previously keep a session resumable without the new CA's
constraints being evaluated against the leaf (CVE-2026-78666, fixed
upstream after the pinned go1.28rc1; the fix is carried here ahead of
the next pin bump).

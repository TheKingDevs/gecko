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

`html/template` now filters every `<meta http-equiv="refresh">` content
URL form per the HTML declarative refresh specification, including
omitted `url=`, dynamic delays and full dynamic content values, and
fails closed with `ErrAmbigContext` when `http-equiv="refresh"` follows
a dynamic `content` attribute; non-refresh `<meta>` elements are
escaped as plain attributes. `time.ParseDuration` now checks overflow
before summing components, so two components of 2^63 no longer wrap
the total to zero and return without an error. Both fixes landed
upstream after the pinned go1.28rc1 and are carried here ahead of the
next pin bump.

The bundled `go/parser` package now understands `enum` declarations in
Gecko mode, including `export enum`: an enum lowers to a struct type
with a private variant index, a holder variable with one field per
variant and the `String`/`MarshalText`/`UnmarshalText` methods, and
`Color.Red` on an enum declared in the file is rewritten to the holder
field. Tools built on the parser, such as `go/format` and `go/doc`,
no longer fail on files that declare an enum. Malformed enums (a
duplicate or lowercase variant, a variant carrying a value, an empty
variant list) are parse errors teaching the plain spelling, matching
the compiler.

On Linux, `syscall.SysProcAttr` carries the Landlock fields inherited
from the pinned tree (`UseLandlock`, `LandlockFD`, `LandlockFlags`,
plus `NoNewPrivs`): a subprocess can be placed under a Landlock policy
before exec while the parent keeps its rights. The caller builds the
ruleset and passes its file descriptor; the standard library ships no
ruleset builder. Read the network side narrowly: Landlock network
rules are port-based and cover classic TCP (UDP and on-disk UNIX
sockets only on newer kernel ABIs), and an MPTCP connection is not
covered by a TCP rule — verified on Linux 7.0 (ABI 8), where a confined
child was refused file access outside its ruleset and a classic TCP
dial, and still connected over MPTCP. Filesystem rules are the strong
side; do not present a Landlock policy as network confinement. The
build and its driver are not confined by default. Confinement is
opt-in only: `-sandbox` confines `gecko test` test binaries and
`gpm run` scripts (repeatable `-sandbox-allow dir` adds a writable
directory), filesystem only — the network is not restricted. A
kernel without Landlock refuses the run instead of running
unconfined.

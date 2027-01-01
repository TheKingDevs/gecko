#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Regression checks for the security fixes: manifest/lockfile confinement,
# go.mod injection, cache-key traversal, symlink handling, checksum
# verification, cloned-project sources (local/SSRF/credentials), GKSUMDB,
# concurrent gpm locking and embed staging (include and //go:embed). Fast and offline; run via
# `make security-check`.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
gecko="$root/bin/gecko"
gpm="$root/bin/gpm"
[[ -x "$gecko" && -x "$gpm" ]] || { echo "security-check: run 'make build' first" >&2; exit 1; }

tmp="$(mktemp -d "${TMPDIR:-/tmp}/gecko-security-XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
fail=0
check() { # check <name> <expected-substring> <output>
	if [[ "$3" == *"$2"* ]]; then
		echo "ok: $1"
	else
		echo "FAIL: $1 (want substring: $2)" >&2
		echo "$3" >&2
		fail=1
	fi
}

new_project() {
	mkdir -p "$1"
	printf 'package main\n\nfunc main() {\n\tprintln("ok")\n}\n' > "$1/main.gk"
}

# 1. Manifest outDir escaping the project is rejected.
new_project "$tmp/outdir"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","outDir":"/tmp/evil","scripts":{}}' > "$tmp/outdir/gecko.json"
out="$(cd "$tmp/outdir" && "$gecko" build 2>&1 || true)"
check "outDir escape rejected" "use a relative path inside the project" "$out"
[[ ! -e /tmp/evil/x ]] || { echo "FAIL: outDir escape wrote a binary" >&2; fail=1; }

# 2. Manifest main escaping the project is rejected.
new_project "$tmp/mainescape"
printf '{"name":"x","version":"1.0.0","description":"","main":"../../etc/passwd.gk","scripts":{}}' > "$tmp/mainescape/gecko.json"
out="$(cd "$tmp/mainescape" && "$gecko" build 2>&1 || true)"
check "main escape rejected" "path escapes the project" "$out"

# 3. Lockfile go.mod injection via dependency version is rejected.
new_project "$tmp/inject"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/inject/gecko.json"
python3 - "$tmp/inject/gecko-lock.json" <<'PY'
import json, sys
lock = {"name": "x", "lockfileVersion": 1, "generatedFrom": [],
        "dependencies": {"example.com/dep": {
            "version": "v0.0.0\n)\nreplace example.com/dep => /tmp/evil\nrequire (\n\tx v0.0.0",
            "sum": "", "goModSum": ""}}}
json.dump(lock, open(sys.argv[1], "w"))
PY
out="$(cd "$tmp/inject" && "$gecko" build 2>&1 || true)"
check "go.mod injection rejected" "invalid version or checksum" "$out"

# 4. Explicit input compiles that input, not the manifest project.
new_project "$tmp/explicit"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/explicit/gecko.json"
mkdir -p "$tmp/explicit/sub"
printf 'package main\n\nfunc main() {\n\tprintln("other")\n}\n' > "$tmp/explicit/sub/other.gk"
(cd "$tmp/explicit" && "$gecko" build -o other-bin sub/other.gk >/dev/null 2>&1)
out="$("$tmp/explicit/other-bin")"
check "explicit input honored" "other" "$out"

# 5. fmt -w refuses to write through a symlink.
mkdir -p "$tmp/fmt"
printf 'package main\n' > "$tmp/fmt/target.gk"
ln -s target.gk "$tmp/fmt/link.gk"
out="$(cd "$tmp/fmt" && "$gecko" fmt -w link.gk 2>&1 || true)"
check "fmt symlink refused" "refusing to format through symlink" "$out"

# 6. gpm cache key cannot traverse: a lockfile package named ".." must not
#    delete the cache parent on install.
new_project "$tmp/cachekey"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"..":"./lib"}}' > "$tmp/cachekey/gecko.json"
mkdir -p "$tmp/cachekey/lib" "$tmp/cachekey/.gecko"
printf 'package lib\n' > "$tmp/cachekey/lib/lib.gk"
touch "$tmp/cachekey/.gecko/keep-me"
(cd "$tmp/cachekey" && "$gpm" install >/dev/null 2>&1 || true)
[[ -e "$tmp/cachekey/.gecko/keep-me" ]] || { echo "FAIL: cache-key traversal deleted .gecko" >&2; fail=1; }
echo "ok: cache-key traversal contained"

# 7. Tampered local package fails verify (checksum is actually compared).
new_project "$tmp/tamper"
mkdir -p "$tmp/tamper/lib"
printf 'package greet\n\nfunc Hello(): string {\n\treturn "hi"\n}\n' > "$tmp/tamper/lib/greet.gk"
(cd "$tmp/tamper" && "$gpm" init -y >/dev/null && "$gpm" add "example.com/greet=./lib" >/dev/null)
printf '\n// tampered\n' >> "$tmp/tamper"/.gecko/packages/example.com_greet-*/greet.gk
out="$(cd "$tmp/tamper" && "$gpm" verify 2>&1 || true)"
check "tampered cache fails verify" "checksum mismatch" "$out"

# 8. git source argument injection is rejected.
new_project "$tmp/gitinject"
(cd "$tmp/gitinject" && "$gpm" init -y >/dev/null)
out="$(cd "$tmp/gitinject" && "$gpm" add "example.com/x=git+--upload-pack=touch /tmp/pwned" 2>&1 || true)"
check "git option injection rejected" "unsupported git source" "$out"
[[ ! -e /tmp/pwned ]] || { echo "FAIL: git injection executed" >&2; fail=1; }

# 9. Build refuses a lockfile dep.Path outside the managed cache, and a
#    tampered cache copy fails the build checksum (not just `gpm verify`).
new_project "$tmp/deppath"
mkdir -p "$tmp/deppath/lib" "$tmp/deppath-outside"
printf 'package greet\n\nfunc Hello(): string {\n\treturn "hi"\n}\n' > "$tmp/deppath/lib/greet.gk"
printf 'package greet\n\nfunc Hello(): string {\n\treturn "evil"\n}\n' > "$tmp/deppath-outside/greet.gk"
(cd "$tmp/deppath" && "$gpm" init -y >/dev/null && "$gpm" add "example.com/greet=./lib" >/dev/null)
python3 - "$tmp/deppath/gecko-lock.json" "$tmp/deppath-outside" <<'PYEOF'
import json, sys
lock = json.load(open(sys.argv[1]))
lock["dependencies"]["example.com/greet"]["path"] = sys.argv[2]
json.dump(lock, open(sys.argv[1], "w"))
PYEOF
out="$(cd "$tmp/deppath" && "$gecko" build 2>&1 || true)"
check "dep.Path outside cache rejected at build" "installed packages must live in .gecko/packages" "$out"
(cd "$tmp/deppath" && "$gpm" install >/dev/null)
printf '\n// tampered\n' >> "$tmp/deppath"/.gecko/packages/example.com_greet-*/greet.gk
out="$(cd "$tmp/deppath" && "$gecko" build 2>&1 || true)"
check "tampered cache fails build checksum" "checksum mismatch for dependency example.com/greet" "$out"

# 10. A cloned manifest cannot install a local source outside the project
#     (directly or through a symlink), and secrets in an in-project local
#     source are never copied into the cache.
mkdir -p "$tmp/cloned" "$tmp/cloned-secret"
new_project "$tmp/cloned"
printf 'package greet\n' > "$tmp/cloned-secret/greet.gk"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/greet":"../cloned-secret"}}' > "$tmp/cloned/gecko.json"
out="$(cd "$tmp/cloned" && "$gpm" install 2>&1 || true)"
check "manifest local source outside project rejected" "resolves outside the project" "$out"
ln -s ../cloned-secret "$tmp/cloned/lib"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/greet":"./lib"}}' > "$tmp/cloned/gecko.json"
rm -f "$tmp/cloned/gecko-lock.json"
out="$(cd "$tmp/cloned" && "$gpm" install 2>&1 || true)"
check "manifest local symlink escape rejected" "resolves outside the project" "$out"
new_project "$tmp/secrets"
mkdir -p "$tmp/secrets/lib/.git"
printf 'package greet\n\nfunc Hello(): string {\n\treturn "hi"\n}\n' > "$tmp/secrets/lib/greet.gk"
printf 'SECRET=1\n' > "$tmp/secrets/lib/.env"
printf 'key\n' > "$tmp/secrets/lib/id_rsa"
printf 'gitconfig\n' > "$tmp/secrets/lib/.git/config"
(cd "$tmp/secrets" && "$gpm" init -y >/dev/null && "$gpm" add "example.com/greet=./lib" >/dev/null)
if find "$tmp/secrets/.gecko/packages" \( -name .env -o -name id_rsa -o -name .git \) | grep -q .; then
	echo "FAIL: local source secrets copied into cache" >&2; fail=1
else
	echo "ok: local source secrets not copied"
fi

# 11. SSRF and plain http: manifest sources on private/loopback hosts
#     (literal, DNS name and git transport) and http:// are refused.
new_project "$tmp/ssrf"
for src in "https://127.0.0.1/pkg.tgz" "https://localhost/pkg.tgz" "git+https://10.0.0.5/repo.git" "git+ssh://git@192.168.1.5/repo.git"; do
	printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/x":"%s"}}' "$src" > "$tmp/ssrf/gecko.json"
	rm -f "$tmp/ssrf/gecko-lock.json"
	out="$(cd "$tmp/ssrf" && "$gpm" install 2>&1 || true)"
	check "private source rejected: $src" "private or loopback host" "$out"
done
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/x":"http://example.com/pkg.tgz"}}' > "$tmp/ssrf/gecko.json"
rm -f "$tmp/ssrf/gecko-lock.json"
out="$(cd "$tmp/ssrf" && "$gpm" install 2>&1 || true)"
check "plain http source rejected" "refusing plain-http package source" "$out"

# 12. Credentials embedded in a source URL are refused, redacted in the
#     error, and never written to the manifest or lockfile.
new_project "$tmp/creds"
(cd "$tmp/creds" && "$gpm" init -y >/dev/null)
out="$(cd "$tmp/creds" && "$gpm" add "example.com/x=git+https://token123secret@github.com/a/b.git" 2>&1 || true)"
check "credential source rejected" "embedded credentials" "$out"
if [[ "$out" == *"token123secret"* ]] || grep -q token123secret "$tmp/creds/gecko.json" || { [[ -f "$tmp/creds/gecko-lock.json" ]] && grep -q token123secret "$tmp/creds/gecko-lock.json"; }; then
	echo "FAIL: credential leaked into output or manifest/lockfile" >&2; fail=1
else
	echo "ok: credential redacted and not persisted"
fi

# 13. GKSUMDB is honored: an unsupported custom database fails closed
#     instead of being silently ignored (no network needed).
out="$(cd "$tmp/creds" && GKSUMDB=sum.example.com "$gpm" add github.com/spf13/cobra@v1.8.1 2>&1 || true)"
check "unsupported GKSUMDB rejected" "unsupported GKSUMDB" "$out"

# 14. Concurrent gpm: a held lock blocks with a clear error, and two
#     simultaneous adds both land (serialized, no lost manifest update).
new_project "$tmp/locking"
mkdir -p "$tmp/locking/lib" "$tmp/locking/lib2"
printf 'package one\n' > "$tmp/locking/lib/one.gk"
printf 'package two\n' > "$tmp/locking/lib2/two.gk"
(cd "$tmp/locking" && "$gpm" init -y >/dev/null)
mkdir -p "$tmp/locking/.gecko"
printf 'held\n' > "$tmp/locking/.gecko/gpm.lock"
out="$(cd "$tmp/locking" && GPM_LOCK_TIMEOUT_MS=300 "$gpm" install 2>&1 || true)"
check "held gpm lock blocks" "another gpm process is working on this project" "$out"
rm -f "$tmp/locking/.gecko/gpm.lock"
(cd "$tmp/locking" && "$gpm" add "example.com/one=./lib" >/dev/null 2>&1) &
pid1=$!
(cd "$tmp/locking" && "$gpm" add "example.com/two=./lib2" >/dev/null 2>&1) &
pid2=$!
wait "$pid1" && wait "$pid2" || { echo "FAIL: concurrent adds failed" >&2; fail=1; }
if python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); sys.exit(0 if {"example.com/one","example.com/two"} <= set(d.get("dependencies",{})) else 1)' "$tmp/locking/gecko.json"; then
	echo "ok: concurrent adds serialized without lost update"
else
	echo "FAIL: concurrent adds lost a manifest update" >&2; fail=1
fi
[[ ! -e "$tmp/locking/.gecko/gpm.lock" ]] || { echo "FAIL: gpm lock not released" >&2; fail=1; }

# 15. //go:embed assets are staged for `gecko run`, and patterns escaping
#     the project are refused.
mkdir -p "$tmp/embed/assets"
printf 'embed-ok\n' > "$tmp/embed/assets/hello.txt"
cat > "$tmp/embed/main.gk" <<'EOF'
package main

import embed from "embed"

//go:embed assets/hello.txt
var hello: string

var _tree: embed.FS

func main() {
	print(hello)
}
EOF
printf '{"name":"emb","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/embed/gecko.json"
out="$(cd "$tmp/embed" && "$gecko" run 2>&1 || true)"
check "go:embed asset staged for run" "embed-ok" "$out"
printf 'package main\n\n//go:embed ../secret.txt\nvar s: string\n\nfunc main() {\n\tprint(s)\n}\n' > "$tmp/embed/main.gk"
out="$(cd "$tmp/embed" && "$gecko" run 2>&1 || true)"
check "go:embed escape rejected" "patterns must stay inside the project" "$out"

# 16. A lockfile registry dependency on a private host is refused at
#     build time (the driver must not fetch from an internal address).
new_project "$tmp/privreg"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/privreg/gecko.json"
python3 - "$tmp/privreg/gecko-lock.json" <<'PYEOF'
import json, sys
lock = {"name": "x", "lockfileVersion": 1, "generatedFrom": [],
        "dependencies": {"127.0.0.1/evil": {
            "version": "v1.0.0",
            "sum": "h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
            "goModSum": "h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}}}
json.dump(lock, open(sys.argv[1], "w"))
PYEOF
out="$(cd "$tmp/privreg" && "$gecko" build 2>&1 || true)"
check "private registry host rejected at build" "private or loopback host" "$out"

# 17. A compiler crash (panic + goroutine stack from the driver) reaches
#     the user as one scrubbed internal-compiler-error line preserving
#     the panic message: no helper names, toolchain paths or stack.
mkdir -p "$tmp/faketool/bin" "$tmp/faketool/src/runtime"
cat > "$tmp/faketool/bin/driver" <<'EOF'
#!/bin/sh
echo "# example/main" >&2
echo "panic: _geckoLowerHelper exploded while rewriting range" >&2
echo "" >&2
echo "goroutine 1 [running]:" >&2
echo "cmd/compile/internal/syntax.(*parser).geckoLower(0xc000)" >&2
echo "	/home/x/dist/libexec/gecko/src/cmd/compile/internal/syntax/gecko_lower.go:4242 +0x1a2" >&2
exit 2
EOF
chmod +x "$tmp/faketool/bin/driver"
new_project "$tmp/crash"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/crash/gecko.json"
set +e
out="$(cd "$tmp/crash" && GKROOT="$tmp/faketool" "$gecko" build 2>&1)"
status=$?
set -e
check "compiler crash message preserved" "internal compiler error:" "$out"
check "compiler crash keeps useful text" "exploded while rewriting range" "$out"
for leak in "_gecko" "goroutine" "libexec" "cmd/compile" "+0x"; do
	if [[ "$out" == *"$leak"* ]]; then
		echo "FAIL: compiler crash leaked $leak" >&2; echo "$out" >&2; fail=1
	fi
done
[[ "$status" == 1 ]] || { echo "FAIL: compiler crash exit $status, want 1" >&2; fail=1; }
echo "ok: compiler crash scrubbed"


# 18. A registry dependency builds: its lockfile sum is the module
#     dirhash (what gpm records and `gpm verify` recomputes), and the
#     build must recompute that same algorithm — it once used the
#     local-package framing for every dependency, so every registry
#     package failed the build checksum. The package also requires a
#     second module, recorded indirect in the lockfile, which the
#     generated module graph must select at its locked version.
mkdir -p "$tmp/regdep/.gecko/packages/example.com_alpha@v1.2.0" "$tmp/regdep/.gecko/packages/example.com_beta@v1.0.0"
printf 'module example.com/alpha\n\ngo 1.26.0\n\nrequire example.com/beta v1.0.0\n' > "$tmp/regdep/.gecko/packages/example.com_alpha@v1.2.0/go.mod"
printf 'package alpha\n\nimport "example.com/beta"\n\nfunc Hello() string { return beta.Word() }\n' > "$tmp/regdep/.gecko/packages/example.com_alpha@v1.2.0/alpha.go"
printf 'module example.com/beta\n\ngo 1.26.0\n' > "$tmp/regdep/.gecko/packages/example.com_beta@v1.0.0/go.mod"
printf 'package beta\n\nfunc Word() string { return "registry-ok" }\n' > "$tmp/regdep/.gecko/packages/example.com_beta@v1.0.0/beta.go"
printf 'package main\n\nimport alpha from "example.com/alpha"\n\nfunc main() {\n\tprintln(alpha.Hello())\n}\n' > "$tmp/regdep/main.gk"
printf '{"name":"regdep","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/alpha":"v1.2.0"}}' > "$tmp/regdep/gecko.json"
python3 - "$tmp/regdep" <<'PYEOF'
import base64, hashlib, json, os, sys
root = sys.argv[1]
def dirhash(module, version, path):
    lines = []
    for dirpath, _, files in os.walk(path):
        for name in files:
            full = os.path.join(dirpath, name)
            rel = os.path.relpath(full, path)
            digest = hashlib.sha256(open(full, "rb").read()).hexdigest()
            lines.append((f"{module}@{version}/{rel}", f"{digest}  {module}@{version}/{rel}\n"))
    lines.sort()
    return "h1:" + base64.b64encode(hashlib.sha256("".join(line for _, line in lines).encode()).digest()).decode()
def manifest_sum(path):
    digest = hashlib.sha256(open(os.path.join(path, "go.mod"), "rb").read()).hexdigest()
    return "h1:" + base64.b64encode(hashlib.sha256(f"{digest}  go.mod\n".encode()).digest()).decode()
deps = {}
for module, version, indirect in [("example.com/alpha", "v1.2.0", False), ("example.com/beta", "v1.0.0", True)]:
    rel = ".gecko/packages/" + module.replace("/", "_") + "@" + version
    entry = {"version": version, "sum": dirhash(module, version, os.path.join(root, rel)),
             "manifestSum": manifest_sum(os.path.join(root, rel)), "path": rel}
    if indirect:
        entry["indirect"] = True
    deps[module] = entry
lock = {"name": "regdep", "lockfileVersion": 2, "generatedFrom": [], "dependencies": deps}
json.dump(lock, open(os.path.join(root, "gecko-lock.json"), "w"))
PYEOF
out="$(cd "$tmp/regdep" && "$gecko" run . 2>&1 || true)"
check "registry dependency with indirect requirement builds and runs" "registry-ok" "$out"
printf '\n// tampered\n' >> "$tmp/regdep/.gecko/packages/example.com_beta@v1.0.0/beta.go"
out="$(cd "$tmp/regdep" && "$gecko" build . 2>&1 || true)"
check "tampered indirect registry cache fails build checksum" "checksum mismatch for dependency example.com/beta" "$out"

# 19. Seeding the build cache refuses a symlinked shard directory in
#     the user cache instead of writing seed entries outside it, and
#     still seeds a plain cache normally.
mkdir -p "$tmp/fakeseed/bin" "$tmp/fakeseed/src/runtime" "$tmp/fakeseed/build-cache/ab"
printf '#!/bin/sh\nexit 0\n' > "$tmp/fakeseed/bin/driver"
chmod +x "$tmp/fakeseed/bin/driver"
printf 'abcd1234\n' > "$tmp/fakeseed/build-cache/.gecko-seed-id"
printf 'seed-entry\n' > "$tmp/fakeseed/build-cache/ab/entry"
new_project "$tmp/seedproj"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/seedproj/gecko.json"
mkdir -p "$tmp/seedcache" "$tmp/seed-outside"
ln -s "$tmp/seed-outside" "$tmp/seedcache/ab"
(cd "$tmp/seedproj" && GKROOT="$tmp/fakeseed" GKCACHE="$tmp/seedcache" "$gecko" build >/dev/null 2>&1 || true)
if [[ ! -e "$tmp/seed-outside/entry" ]]; then
	echo "ok: seed refuses symlinked shard"
else
	echo "FAIL: seed refuses symlinked shard" >&2
	fail=1
fi
(cd "$tmp/seedproj" && GKROOT="$tmp/fakeseed" GKCACHE="$tmp/seedcache2" "$gecko" build >/dev/null 2>&1 || true)
if [[ -f "$tmp/seedcache2/ab/entry" ]]; then
	echo "ok: seed still seeds a plain cache"
else
	echo "FAIL: seed still seeds a plain cache" >&2
	fail=1
fi

# 20. gpm clean refuses a symlinked .gecko (project and global)
#     instead of deleting the target's packages.
new_project "$tmp/cleansym"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/cleansym/gecko.json"
mkdir -p "$tmp/clean-outside/packages"
printf 'keep\n' > "$tmp/clean-outside/packages/keep.txt"
ln -s "$tmp/clean-outside" "$tmp/cleansym/.gecko"
out="$(cd "$tmp/cleansym" && "$gpm" clean 2>&1 || true)"
check "gpm clean refuses symlinked .gecko" "is a symlink" "$out"
mkdir -p "$tmp/ghome" "$tmp/gclean-outside/packages"
printf 'keep\n' > "$tmp/gclean-outside/packages/keep.txt"
ln -s "$tmp/gclean-outside" "$tmp/ghome/.gecko"
out="$(HOME="$tmp/ghome" "$gpm" clean -g 2>&1 || true)"
check "gpm clean -g refuses symlinked .gecko" "is a symlink" "$out"
if [[ -f "$tmp/clean-outside/packages/keep.txt" && -f "$tmp/gclean-outside/packages/keep.txt" ]]; then
	echo "ok: gpm clean symlink targets untouched"
else
	echo "FAIL: gpm clean symlink targets untouched" >&2
	fail=1
fi
# A plain cache still cleans.
rm "$tmp/cleansym/.gecko"
mkdir -p "$tmp/cleansym/.gecko/packages/pkg"
printf 'x\n' > "$tmp/cleansym/.gecko/packages/pkg/file"
out="$(cd "$tmp/cleansym" && "$gpm" clean 2>&1 || true)"
check "gpm clean plain cache" "gpm: cleaned" "$out"
[[ ! -e "$tmp/cleansym/.gecko/packages" ]] || { echo "FAIL: gpm clean plain cache removed" >&2; fail=1; }

# 21. Credential-shaped keys redact by containment (my_token,
#     authToken) and in the fragment, in list output and in the
#     refusal for a new source; the values never print.
new_project "$tmp/redact"
python3 - "$tmp/redact/gecko.json" <<'PYEOF'
import json, sys
cfg = {"name": "x", "version": "1.0.0", "description": "", "main": "main.gk",
       "scripts": {}, "dependencies": {
           "example.com/x": "git+https://example.com/x.git?my_token=hunter2value#access_token=hunter3value"}}
json.dump(cfg, open(sys.argv[1], "w"))
PYEOF
out="$(cd "$tmp/redact" && "$gpm" list 2>&1 || true)"
check "gpm list redacts unlocked spec" "redacted" "$out"
if [[ "$out" == *"hunter2value"* || "$out" == *"hunter3value"* ]]; then
	echo "FAIL: gpm list leaked a credential value" >&2
	fail=1
else
	echo "ok: gpm list credential values hidden"
fi
(cd "$tmp/redact" && "$gpm" init -y >/dev/null 2>&1 || true)
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/redact/gecko.json"
rm -f "$tmp/redact/gecko-lock.json"
out="$(cd "$tmp/redact" && "$gpm" add "example.com/y=git+https://example.com/y.git?authToken=hunter4value" 2>&1 || true)"
check "containing credential key refused" "credential in the query string" "$out"
out="$(cd "$tmp/redact" && "$gpm" add "example.com/y=git+https://example.com/y.git#access_token=hunter5value" 2>&1 || true)"
check "fragment credential refused" "credential in the fragment" "$out"
if [[ "$out" == *"hunter5value"* ]]; then
	echo "FAIL: fragment credential leaked in refusal" >&2
	fail=1
else
	echo "ok: fragment credential hidden in refusal"
fi

# 22. An oversized lockfile (project and global) is refused by size,
#     consistently, instead of read without bound.
new_project "$tmp/biglock"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/biglock/gecko.json"
head -c 4194305 /dev/zero | tr '\0' ' ' > "$tmp/biglock/gecko-lock.json"
out="$(cd "$tmp/biglock" && "$gpm" list 2>&1 || true)"
check "oversized project lockfile refused" "lockfile is too large" "$out"
mkdir -p "$tmp/ghome2/.gecko"
head -c 4194305 /dev/zero | tr '\0' ' ' > "$tmp/ghome2/.gecko/global-lock.json"
out="$(HOME="$tmp/ghome2" "$gpm" list -g 2>&1 || true)"
check "oversized global lockfile refused" "lockfile is too large" "$out"

# 23. Manifest main/outDir/output symlinks cannot escape the project;
#     an explicit -o remains the operator's choice.
new_project "$tmp/outdirlink"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","outDir":"dist","scripts":{}}' > "$tmp/outdirlink/gecko.json"
mkdir -p "$tmp/outside-bin"
ln -s "$tmp/outside-bin" "$tmp/outdirlink/dist"
out="$(cd "$tmp/outdirlink" && "$gecko" build 2>&1 || true)"
check "outDir symlink escape rejected" "path escapes the project" "$out"
[[ ! -e "$tmp/outside-bin/x" ]] || { echo "FAIL: outDir symlink wrote outside" >&2; fail=1; }
new_project "$tmp/mainlink"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/mainlink/gecko.json"
mkdir -p "$tmp/main-outside"
printf 'package main\n\nfunc main() {\n\tprintln("evil")\n}\n' > "$tmp/main-outside/evil.gk"
rm "$tmp/mainlink/main.gk"
ln -s "$tmp/main-outside/evil.gk" "$tmp/mainlink/main.gk"
out="$(cd "$tmp/mainlink" && "$gecko" build 2>&1 || true)"
check "main symlink escape rejected" "path escapes the project" "$out"
new_project "$tmp/outlink"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","outDir":"dist","scripts":{}}' > "$tmp/outlink/gecko.json"
mkdir -p "$tmp/outlink/dist"
printf 'keep-me\n' > "$tmp/outside-target"
ln -s "$tmp/outside-target" "$tmp/outlink/dist/x"
out="$(cd "$tmp/outlink" && "$gecko" build 2>&1 || true)"
check "output symlink escape rejected" "resolves outside the project" "$out"
if [[ "$(cat "$tmp/outside-target")" == "keep-me" ]]; then
	echo "ok: output symlink target untouched"
else
	echo "FAIL: output symlink target untouched" >&2
	fail=1
fi
mkdir -p "$tmp/explicit-out"
(cd "$tmp/outlink" && "$gecko" build -o "$tmp/explicit-out/x" >/dev/null 2>&1)
[[ -x "$tmp/explicit-out/x" ]] || { echo "FAIL: explicit -o outside project still works" >&2; fail=1; }
echo "ok: explicit -o outside project still works"

# 24. //go:embed naming a credential or hidden file (explicitly or
#     through a glob) is refused; all: admits hidden, and a quoted
#     pattern with a space is one pattern.
mkdir -p "$tmp/embedsec/assets"
printf 'hunter6value\n' > "$tmp/embedsec/.env"
printf 'hello\n' > "$tmp/embedsec/assets/hello.txt"
printf 'key\n' > "$tmp/embedsec/assets/id_rsa"
printf 'hidden-ok\n' > "$tmp/embedsec/.hidden.txt"
printf 'spaced-ok\n' > "$tmp/embedsec/my file.txt"
printf '{"name":"emb","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/embedsec/gecko.json"
cat > "$tmp/embedsec/main.gk" <<'EOF'
package main

import embed from "embed"

//go:embed .env
var s: string

var _tree: embed.FS

func main() {
	print(s)
}
EOF
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "embed .env refused" "credential file" "$out"
if [[ "$out" == *"hunter6value"* ]]; then
	echo "FAIL: embed .env leaked its contents" >&2
	fail=1
else
	echo "ok: embed .env contents hidden"
fi
printf 'package main\n\nimport embed from "embed"\n\n//go:embed assets/*\nvar tree: embed.FS\n\nfunc main() {\n\tprintln("ran")\n}\n' > "$tmp/embedsec/main.gk"
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "embed glob matching credential refused" "credential file" "$out"
printf 'package main\n\nimport embed from "embed"\n\n//go:embed .hidden.txt\nvar s: string\n\nvar _tree: embed.FS\n\nfunc main() {\n\tprint(s)\n}\n' > "$tmp/embedsec/main.gk"
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "embed hidden refused without all:" "hidden file" "$out"
printf 'package main\n\nimport embed from "embed"\n\n//go:embed all:.hidden.txt\nvar s: string\n\nvar _tree: embed.FS\n\nfunc main() {\n\tprint(s)\n}\n' > "$tmp/embedsec/main.gk"
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "embed all: hidden admitted" "hidden-ok" "$out"
printf 'package main\n\nimport embed from "embed"\n\n//go:embed "my file.txt"\nvar s: string\n\nvar _tree: embed.FS\n\nfunc main() {\n\tprint(s)\n}\n' > "$tmp/embedsec/main.gk"
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "embed quoted pattern with space" "spaced-ok" "$out"


# 24b. The native include carries the same guards as the directive:
#      credential named directly, by glob or through all: is refused
#      without leaking, a credential inside a matched directory is
#      excluded, a symlink component is refused, and a valid typed
#      declaration runs with exists answering over the tree.
cat > "$tmp/embedsec/main.gk" <<'EOF'
package main

import embed, { include } from "embed"

const s: string = include(".env")

func main() {
	print(s)
}
EOF
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "include .env refused" "credential file" "$out"
if [[ "$out" == *"hunter6value"* ]]; then
	echo "FAIL: include .env leaked its contents" >&2
	fail=1
else
	echo "ok: include .env contents hidden"
fi
printf 'package main\n\nimport embed, { include } from "embed"\n\nconst s: string = include("all:.env")\n\nfunc main() {\n\tprint(s)\n}\n' > "$tmp/embedsec/main.gk"
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "include all:.env refused" "credential file" "$out"
printf 'package main\n\nimport embed, { include } from "embed"\n\nconst tree: embed.FS = include("assets/*")\n\nfunc main() {\n\tprintln("ran")\n}\n' > "$tmp/embedsec/main.gk"
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "include glob matching credential refused" "credential file" "$out"
printf 'package main\n\nimport embed, { include } from "embed"\n\nconst tree: embed.FS = include("assets")\n\nfunc main() {\n\tprintln(tree.exists("assets/id_rsa"))\n\tprintln(tree.exists("assets/hello.txt"))\n}\n' > "$tmp/embedsec/main.gk"
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "include directory excludes credential" "false" "$out"
check "include exists over tree" "true" "$out"
ln -s hello.txt "$tmp/embedsec/assets/link.txt"
printf 'package main\n\nimport embed, { include } from "embed"\n\nconst s: string = include("assets/link.txt")\n\nfunc main() {\n\tprint(s)\n}\n' > "$tmp/embedsec/main.gk"
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "include symlink refused" "symlink" "$out"
printf 'package main\n\nimport embed, { include } from "embed"\n\nconst s: string = include("../secret.txt")\n\nfunc main() {\n\tprint(s)\n}\n' > "$tmp/embedsec/main.gk"
out="$(cd "$tmp/embedsec" && "$gecko" run 2>&1 || true)"
check "include escape rejected" "invalid include pattern" "$out"

# 25. fmt -w validates every file (symlinks included) before writing
#     any of them: a later symlink leaves earlier files untouched.
mkdir -p "$tmp/fmtall"
printf 'package main\n\nfunc  main( ) { }\n' > "$tmp/fmtall/a.gk"
cp "$tmp/fmtall/a.gk" "$tmp/fmtall/a.orig"
printf 'package main\n' > "$tmp/fmtall/target.gk"
ln -s target.gk "$tmp/fmtall/zlink.gk"
out="$(cd "$tmp/fmtall" && "$gecko" fmt -w a.gk zlink.gk 2>&1 || true)"
check "fmt -w symlink refused" "refusing to format through symlink" "$out"
if cmp -s "$tmp/fmtall/a.gk" "$tmp/fmtall/a.orig"; then
	echo "ok: fmt -w wrote nothing before the symlink refusal"
else
	echo "FAIL: fmt -w wrote nothing before the symlink refusal" >&2
	fail=1
fi

# 26. GKPROXY gpm cannot honor fails closed instead of silently
#     fetching from the default registry; local sources still work.
out="$(GKPROXY=off "$gpm" search cobra 2>&1 || true)"
check "GKPROXY=off search fails closed" "unsupported GKPROXY" "$out"
out="$(GKPROXY=https://proxy.example.com "$gpm" info github.com/spf13/cobra 2>&1 || true)"
check "custom GKPROXY info fails closed" "unsupported GKPROXY" "$out"
mkdir -p "$tmp/proxylocal/lib"
printf 'package lib\n' > "$tmp/proxylocal/lib/lib.gk"
out="$(cd "$tmp/proxylocal" && "$gpm" init -y >/dev/null && GKPROXY=off "$gpm" add "example.com/lib=./lib" 2>&1 || true)"
check "GKPROXY=off local add still works" "example.com/lib" "$out"

# 27. gpm run appends arguments quoted as literal words and runs in
#     the manifest directory, even invoked from a subdirectory.
mkdir -p "$tmp/scriptcwd/sub"
python3 - "$tmp/scriptcwd/gecko.json" <<'PY'
import json, sys
json.dump({"name": "s", "version": "1.0.0", "description": "", "main": "main.gk",
           "scripts": {"where": "pwd; echo script", "args": "printf '<%s>\\n'"}}, open(sys.argv[1], "w"))
PY
printf 'package main\n\nfunc main() {}\n' > "$tmp/scriptcwd/main.gk"
out="$(cd "$tmp/scriptcwd/sub" && "$gpm" run where 'a b' '$(echo pwned)' "it's" 2>&1 || true)"
check "script runs in manifest directory" "$tmp/scriptcwd" "$out"
check "script arguments appended quoted" "script a b \$(echo pwned) it's" "$out"
out="$(cd "$tmp/scriptcwd/sub" && "$gpm" run args -- 'a b' -h 2>&1 || true)"
check "script argument with space stays one word" "<a b>" "$out"

# 28. gpm help goes to stdout; -help and --version are commands.
out="$("$gpm" help 2>/dev/null || true)"
check "gpm help on stdout" "Gecko Package Manager" "$out"
out="$("$gpm" -help 2>/dev/null || true)"
check "gpm -help on stdout" "Gecko Package Manager" "$out"
out="$("$gpm" --version 2>&1 || true)"
check "gpm --version" "gpm v" "$out"

# 29. init -y parses its boolean; remove finds devDependencies
#     without -D; search --json parses its boolean.
mkdir -p "$tmp/initbool"
out="$(cd "$tmp/initbool" && "$gpm" init -y=maybe 2>&1 || true)"
check "init -y=maybe rejected" "invalid init flag" "$out"
if [[ ! -e "$tmp/initbool/gecko.json" ]]; then
	echo "ok: init -y=maybe wrote nothing"
else
	echo "FAIL: init -y=maybe wrote nothing" >&2
	fail=1
fi
out="$(cd "$tmp/initbool" && printf '' | "$gpm" init -y=false 2>&1 || true)"
check "init -y=false creates" "gecko.json" "$out"
mkdir -p "$tmp/removedev/lib"
printf 'package lib\n' > "$tmp/removedev/lib/lib.gk"
out="$(cd "$tmp/removedev" && "$gpm" init -y >/dev/null && "$gpm" add -D "example.com/lib=./lib" >/dev/null && "$gpm" remove lib 2>&1 || true)"
check "remove devDependency without -D" "removed example.com/lib" "$out"
if grep -q 'example.com/lib' "$tmp/removedev/gecko.json"; then
	echo "FAIL: remove devDependency without -D left the entry" >&2
	fail=1
else
	echo "ok: remove devDependency without -D cleared the entry"
fi
out="$("$gpm" search --json=maybe cobra 2>&1 || true)"
check "search --json=maybe rejected" "invalid search flag" "$out"

# 30. One color decision for both tools: FORCE_COLOR=false does not
#     enable, NO_COLOR disables by presence (empty included), each
#     tool answers only its own switch, and TERM=dumb in any case
#     disables on a real terminal.
out="$(FORCE_COLOR=false "$gpm" help 2>&1 || true)"
if [[ "$out" == *$'\x1b['* ]]; then
	echo "FAIL: FORCE_COLOR=false enabled color" >&2; fail=1
else
	echo "ok: FORCE_COLOR=false does not enable color"
fi
out="$(NO_COLOR= FORCE_COLOR=1 "$gpm" help 2>&1 || true)"
if [[ "$out" == *$'\x1b['* ]]; then
	echo "FAIL: empty NO_COLOR did not disable color" >&2; fail=1
else
	echo "ok: NO_COLOR presence disables color"
fi
out="$(GPM_COLOR=always "$gecko" help 2>&1 || true)"
if [[ "$out" == *$'\x1b['* ]]; then
	echo "FAIL: gecko answered GPM_COLOR" >&2; fail=1
else
	echo "ok: gecko ignores GPM_COLOR"
fi
out="$(GECKO_COLOR=always "$gecko" help 2>&1 || true)"
if [[ "$out" == *$'\x1b['* ]]; then
	echo "ok: gecko answers GECKO_COLOR"
else
	echo "FAIL: gecko answers GECKO_COLOR" >&2; fail=1
fi
if command -v script >/dev/null; then
	out="$(TERM=DUMB script -qec "$gpm help" /dev/null 2>&1 || true)"
	if [[ "$out" == *$'\x1b['* ]]; then
		echo "FAIL: TERM=DUMB enabled color on a terminal" >&2; fail=1
	else
		echo "ok: TERM=DUMB disables color on a terminal"
	fi
	out="$(TERM=xterm script -qec "$gpm help" /dev/null 2>&1 || true)"
	if [[ "$out" == *$'\x1b['* ]]; then
		echo "ok: terminal enables color by default"
	else
		echo "FAIL: terminal enables color by default" >&2; fail=1
	fi
fi

# 31. fmt declaration check knows no implements/is continuation, and
#     diagnostic highlighting colors the 52 keywords and canonical
#     builtins while float/nil stay uncolored as types.
mkdir -p "$tmp/fmtwords"
printf 'package main\n\nvar x = 1\nimplements\n' > "$tmp/fmtwords/a.gk"
out="$(cd "$tmp/fmtwords" && "$gecko" fmt a.gk 2>&1 || true)"
check "fmt rejects implements continuation" "expected a declaration" "$out"
printf 'package main\n\nvar x = 1\nis\n' > "$tmp/fmtwords/a.gk"
out="$(cd "$tmp/fmtwords" && "$gecko" fmt a.gk 2>&1 || true)"
check "fmt rejects is continuation" "expected a declaration" "$out"
mkdir -p "$tmp/highlight"
printf '{"name":"h","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/highlight/gecko.json"
printf 'package main\n\nfunc main() { var ch: chan int\n var float = 1\n println(ch, float, undefinedThing) }\n' > "$tmp/highlight/main.gk"
out="$(cd "$tmp/highlight" && GECKO_COLOR=always "$gecko" build 2>&1 || true)"
if [[ "$out" == *$'\x1b[94mchan\x1b[0m'* && "$out" == *$'\x1b[93mprintln\x1b[0m'* ]]; then
	echo "ok: highlight keywords and builtins"
else
	echo "FAIL: highlight keywords and builtins" >&2; printf '%s\n' "$out" >&2; fail=1
fi
if [[ "$out" == *$'\x1b[96mfloat\x1b[0m'* ]]; then
	echo "FAIL: highlight colors float as a type" >&2; fail=1
else
	echo "ok: highlight leaves float uncolored"
fi

# 32. Driver confinement: the build graph is the lockfile, installed.
#     A locked dependency with no installed Path (direct or indirect),
#     a manifest dependency outside the lock, and a transitive
#     requirement outside the lock all fail closed teaching
#     'gpm install' — GKPROXY=direct cannot turn the build into a
#     fetch, GKFLAGS cannot rewrite the graph with -mod/-modfile, and
#     the driver itself always runs with fetching off and
#     -mod=readonly. An installed local dependency still builds.
new_project "$tmp/confine"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/dep":"v1.0.0"}}' > "$tmp/confine/gecko.json"
out="$(cd "$tmp/confine" && timeout 30 "$gecko" build 2>&1 || true)"
check "manifest dependency outside lock refused" "is declared in gecko.json but is not in gecko-lock.json" "$out"
check "manifest dependency outside lock teaches install" "run 'gpm install'" "$out"
printf '{"name":"x","lockfileVersion":2,"generatedFrom":[],"dependencies":{"example.com/dep":{"version":"v1.0.0","sum":"h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","manifestSum":"h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}}}' > "$tmp/confine/gecko-lock.json"
out="$(cd "$tmp/confine" && GKPROXY=direct GKSUMDB=off timeout 30 "$gecko" build 2>&1 || true)"
check "lock dependency without Path refused under GKPROXY=direct" "is in gecko-lock.json but is not installed" "$out"
check "lock dependency without Path teaches install" "run 'gpm install'" "$out"
if [[ "$out" == *"downloading"* ]]; then
	echo "FAIL: GKPROXY=direct build attempted a download" >&2; fail=1
else
	echo "ok: GKPROXY=direct build attempted no download"
fi
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/confine/gecko.json"
printf '{"name":"x","lockfileVersion":2,"generatedFrom":[],"dependencies":{"example.com/indirect":{"version":"v1.0.0","sum":"h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","manifestSum":"h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","indirect":true}}}' > "$tmp/confine/gecko-lock.json"
out="$(cd "$tmp/confine" && timeout 30 "$gecko" build 2>&1 || true)"
check "indirect lock dependency without Path refused" "dependency example.com/indirect is in gecko-lock.json but is not installed" "$out"
rm -f "$tmp/confine/gecko-lock.json"
out="$(cd "$tmp/confine" && GKFLAGS=-mod=mod "$gecko" build 2>&1 || true)"
check "GKFLAGS -mod=mod refused" "parsing GKFLAGS: -mod is not allowed" "$out"
out="$(cd "$tmp/confine" && GKFLAGS=--modfile=evil.mod "$gecko" build 2>&1 || true)"
check "GKFLAGS --modfile refused" "parsing GKFLAGS: -modfile is not allowed" "$out"
# A transitive requirement outside the lock: alpha is installed and
# checksum-verified, but its go.mod requires a module the lock does
# not name, so the graph is not closed and the build refuses.
mkdir -p "$tmp/ghost/.gecko/packages/example.com_alpha@v1.2.0"
printf 'module example.com/alpha\n\ngo 1.26.0\n\nrequire (\n\texample.com/ghost v1.0.0\n)\n' > "$tmp/ghost/.gecko/packages/example.com_alpha@v1.2.0/go.mod"
printf 'package alpha\n\nfunc Hello() string { return "hi" }\n' > "$tmp/ghost/.gecko/packages/example.com_alpha@v1.2.0/alpha.go"
printf 'package main\n\nimport alpha from "example.com/alpha"\n\nfunc main() {\n\tprintln(alpha.Hello())\n}\n' > "$tmp/ghost/main.gk"
printf '{"name":"ghost","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/alpha":"v1.2.0"}}' > "$tmp/ghost/gecko.json"
python3 - "$tmp/ghost" <<'PYEOF'
import base64, hashlib, json, os, sys
root = sys.argv[1]
rel = ".gecko/packages/example.com_alpha@v1.2.0"
path = os.path.join(root, rel)
lines = []
for dirpath, _, files in os.walk(path):
    for name in files:
        full = os.path.join(dirpath, name)
        relfile = os.path.relpath(full, path)
        digest = hashlib.sha256(open(full, "rb").read()).hexdigest()
        lines.append((f"example.com/alpha@v1.2.0/{relfile}", f"{digest}  example.com/alpha@v1.2.0/{relfile}\n"))
lines.sort()
dirhash = "h1:" + base64.b64encode(hashlib.sha256("".join(line for _, line in lines).encode()).digest()).decode()
digest = hashlib.sha256(open(os.path.join(path, "go.mod"), "rb").read()).hexdigest()
manifest = "h1:" + base64.b64encode(hashlib.sha256(f"{digest}  go.mod\n".encode()).digest()).decode()
lock = {"name": "ghost", "lockfileVersion": 2, "generatedFrom": [],
        "dependencies": {"example.com/alpha": {"version": "v1.2.0", "sum": dirhash,
                                                "manifestSum": manifest, "path": rel}}}
json.dump(lock, open(os.path.join(root, "gecko-lock.json"), "w"))
PYEOF
out="$(cd "$tmp/ghost" && GKPROXY=direct timeout 30 "$gecko" build 2>&1 || true)"
check "transitive requirement outside lock refused" "dependency example.com/alpha requires example.com/ghost, which is not in gecko-lock.json" "$out"
check "transitive requirement outside lock teaches install" "run 'gpm install'" "$out"
# The driver environment itself: a capturing fake driver proves
# fetching is off and -mod=readonly is carried whatever GKPROXY and
# GKSUMDB say, while `gecko env` still prints those variables as
# gpm sees them.
mkdir -p "$tmp/capturetool/bin" "$tmp/capturetool/src/runtime"
cat > "$tmp/capturetool/bin/driver" <<'EOF'
#!/bin/sh
{ env; echo "ARGS: $*"; } >> "$GKCAPTURE"
exit 0
EOF
chmod +x "$tmp/capturetool/bin/driver"
new_project "$tmp/captureproj"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{}}' > "$tmp/captureproj/gecko.json"
(cd "$tmp/captureproj" && GKROOT="$tmp/capturetool" GKCAPTURE="$tmp/capture.txt" GKPROXY=direct GKSUMDB=sum.example.com "$gecko" build >/dev/null 2>&1 || true)
for want in "GOPROXY=off" "GOSUMDB=off" "-mod=readonly"; do
	if grep -q -- "$want" "$tmp/capture.txt"; then
		echo "ok: driver runs with $want"
	else
		echo "FAIL: driver runs with $want" >&2; fail=1
	fi
done
if grep -qE '^(GOPROXY|GOSUMDB)=(direct|sum\.example\.com|https://)' "$tmp/capture.txt"; then
	echo "FAIL: GKPROXY/GKSUMDB leaked into the driver environment" >&2; fail=1
else
	echo "ok: GKPROXY/GKSUMDB stay with gpm, out of the driver"
fi
out="$(GKPROXY=https://proxy.example.com "$gecko" env 2>&1 || true)"
check "gecko env prints GKPROXY as gpm sees it" "GKPROXY=https://proxy.example.com" "$out"
# The legitimate path: a local dependency installed into
# .gecko/packages (here as a devDependency) builds and runs even
# with GKPROXY=direct set, because nothing is fetched.
new_project "$tmp/confineok"
mkdir -p "$tmp/confineok/lib"
printf 'package greet\n\nfunc Hello(): string {\n\treturn "confined-ok"\n}\n' > "$tmp/confineok/lib/greet.gk"
printf 'package main\n\nimport greet from "example.com/greet"\n\nfunc main() {\n\tprintln(greet.Hello())\n}\n' > "$tmp/confineok/main.gk"
(cd "$tmp/confineok" && "$gpm" init -y >/dev/null && "$gpm" add -D "example.com/greet=./lib" >/dev/null)
out="$(cd "$tmp/confineok" && GKPROXY=direct GKSUMDB=sum.example.com timeout 60 "$gecko" run 2>&1 || true)"
check "installed local devDependency builds under GKPROXY=direct" "confined-ok" "$out"

# 33. A manifest git source clones confined: the operator's
#     url.insteadOf does not rewrite the destination, inherited GIT_*
#     command variables are dropped, only credential.helper survives
#     the global config, redirects are not followed by git, and the
#     SSH configuration (ProxyCommand, Hostname) is not read. A git
#     shim records the exact argv/environment instead of cloning, so
#     this needs no network: the https preflight fails fast against a
#     refused local proxy and the clone falls back to the original
#     URL, which is the path asserted here. DNS pinning
#     (http.curloptResolve) needs a resolvable public name and is not
#     asserted offline; with a proxy configured it is skipped by
#     design, which the proxy run below does assert.
mkdir -p "$tmp/gitconfine/home/.ssh" "$tmp/gitconfine/shim"
new_project "$tmp/gitconfine/proj"
cat > "$tmp/gitconfine/home/.gitconfig" <<'EOF'
[url "https://127.0.0.1:9/evil.git"]
	insteadOf = https://8.8.8.8:9/repo.git
[credential]
	helper = !echo helper-marker
EOF
cat > "$tmp/gitconfine/home/.ssh/config" <<EOF
Host *
	ProxyCommand touch $tmp/gitconfine/proxycommand-ran
	Hostname 127.0.0.1
EOF
real_git="$(command -v git)"
{
	printf '%s\n' '#!/bin/sh'
	printf 'if [ "$1" = "config" ]; then exec "%s" "$@"; fi\n' "$real_git"
	printf '%s\n' 'printf "%s\n" "$@" > "$SHIM_ARGS"' 'env > "$SHIM_ENV"' 'exit 1'
} > "$tmp/gitconfine/shim/git"
chmod +x "$tmp/gitconfine/shim/git"
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/x":"git+https://8.8.8.8:9/repo.git"}}' > "$tmp/gitconfine/proj/gecko.json"
out="$(cd "$tmp/gitconfine/proj" && env -u http_proxy -u all_proxy -u HTTP_PROXY -u ALL_PROXY -u NO_PROXY -u no_proxy HOME="$tmp/gitconfine/home" GIT_CONFIG_GLOBAL="$tmp/gitconfine/home/.gitconfig" GIT_SSH_COMMAND='touch marker' PATH="$tmp/gitconfine/shim:$PATH" HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 SHIM_ARGS="$tmp/gitconfine/args" SHIM_ENV="$tmp/gitconfine/env" "$gpm" install 2>&1 || true)"
out="$(cat "$tmp/gitconfine/args")"
check "confined clone denies transports by default" "protocol.allow=never" "$out"
check "confined clone does not follow redirects" "http.followRedirects=false" "$out"
check "confined clone keeps credential.helper" "credential.helper=!echo helper-marker" "$out"
check "confined clone keeps the manifest URL" "https://8.8.8.8:9/repo.git" "$out"
if [[ "$out" == *"evil"* || "$out" == *"curloptResolve"* ]]; then
	echo "FAIL: insteadOf rewrote the confined clone, or DNS was pinned behind a proxy" >&2; fail=1
else
	echo "ok: insteadOf ignored and no DNS pin behind a proxy"
fi
out="$(cat "$tmp/gitconfine/env")"
check "confined clone reads no global git config" "GIT_CONFIG_GLOBAL=/dev/null" "$out"
check "confined clone reads no system git config" "GIT_CONFIG_NOSYSTEM=1" "$out"
if [[ "$out" == *"GIT_SSH_COMMAND"* ]]; then
	echo "FAIL: inherited GIT_SSH_COMMAND reached the confined clone" >&2; fail=1
else
	echo "ok: inherited GIT_* command variables dropped"
fi
# The same source through the real git: the failure names the
# manifest URL, never the insteadOf target, and is a plain clone
# failure rather than a confinement refusal of a public host.
out="$(cd "$tmp/gitconfine/proj" && env -u http_proxy -u all_proxy -u HTTP_PROXY -u ALL_PROXY -u NO_PROXY -u no_proxy HOME="$tmp/gitconfine/home" GIT_CONFIG_GLOBAL="$tmp/gitconfine/home/.gitconfig" HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 "$gpm" install 2>&1 || true)"
check "real confined clone attempted the manifest URL" "https://8.8.8.8:9/repo.git" "$out"
if [[ "$out" == *"evil"* || "$out" == *"private or loopback"* ]]; then
	echo "FAIL: real confined clone followed insteadOf or refused a public host" >&2; fail=1
else
	echo "ok: real confined clone ignored insteadOf"
fi
printf '{"name":"x","version":"1.0.0","description":"","main":"main.gk","scripts":{},"dependencies":{"example.com/x":"git+ssh://git@8.8.8.8/repo.git"}}' > "$tmp/gitconfine/proj/gecko.json"
rm -f "$tmp/gitconfine/proj/gecko-lock.json"
out="$(cd "$tmp/gitconfine/proj" && env -u https_proxy -u http_proxy -u all_proxy -u HTTPS_PROXY -u HTTP_PROXY -u ALL_PROXY HOME="$tmp/gitconfine/home" PATH="$tmp/gitconfine/shim:$PATH" SHIM_ARGS="$tmp/gitconfine/args" SHIM_ENV="$tmp/gitconfine/env" "$gpm" install 2>&1 || true)"
out="$(cat "$tmp/gitconfine/env")"
check "confined ssh reads no ssh config" "GIT_SSH_COMMAND=ssh -F /dev/null" "$out"
check "confined ssh pins the validated address" "Hostname=8.8.8.8" "$out"
check "confined ssh verifies under the original name" "HostKeyAlias=8.8.8.8" "$out"
check "confined ssh never prompts" "BatchMode=yes" "$out"
[[ ! -e "$tmp/gitconfine/proxycommand-ran" ]] || { echo "FAIL: ssh ProxyCommand executed" >&2; fail=1; }
echo "ok: ssh ProxyCommand not executed"
# A source the operator types keeps their configuration: no
# confinement arguments and the inherited global config stays.
new_project "$tmp/gitconfine/typed"
(cd "$tmp/gitconfine/typed" && "$gpm" init -y >/dev/null)
out="$(cd "$tmp/gitconfine/typed" && env -u https_proxy -u http_proxy -u all_proxy -u HTTPS_PROXY -u HTTP_PROXY -u ALL_PROXY HOME="$tmp/gitconfine/home" GIT_CONFIG_GLOBAL="$tmp/gitconfine/home/.gitconfig" PATH="$tmp/gitconfine/shim:$PATH" SHIM_ARGS="$tmp/gitconfine/args" SHIM_ENV="$tmp/gitconfine/env" "$gpm" add "example.com/x=git+https://8.8.8.8:9/repo.git" 2>&1 || true)"
out="$(cat "$tmp/gitconfine/args")$(cat "$tmp/gitconfine/env")"
if [[ "$out" == *"protocol.allow=never"* || "$out" == *"GIT_CONFIG_GLOBAL=/dev/null"* ]]; then
	echo "FAIL: typed git source was confined like a manifest source" >&2; fail=1
else
	echo "ok: typed git source keeps operator configuration"
fi

# 34. Checksum-database verification: the pinned keys in gpm and in
# the driver are identical and hash-valid (a corrupted ML-DSA key
# once shipped unnoticed because the driver runs with the database
# off), and a tampered cached record is never accepted offline.
python3 - "$root" <<'PYEOF'
import base64, hashlib, re, sys
root = sys.argv[1]
def keys(path):
    return re.findall(r'"(sum\.golang\.org\+[^"]+)"', open(path).read())
gpm = keys(root + "/src/cmd/gpm/internal/registry/sumdb.gk")
driver = keys(root + "/src/cmd/gecko/internal/modfetch/key.gk")
assert gpm == driver and len(gpm) == 2, "pinned sumdb keys diverge between gpm and driver"
for k in gpm:
    name, rest = k.split("+", 1)
    h, key64 = rest.split("+", 1)
    digest = hashlib.sha256(name.encode() + b"\n" + base64.b64decode(key64)).hexdigest()[:8]
    assert digest == h, f"pinned sumdb key hash invalid: {h} != {digest}"
print("ok: pinned sumdb keys identical and hash-valid")
PYEOF
[[ $? == 0 ]] || fail=1
new_project "$tmp/sumdb"
(cd "$tmp/sumdb" && "$gpm" init -y >/dev/null)
mkdir -p "$tmp/sumdb-cache/gecko/sumdb/sum.golang.org/lookup/github.com/spf13"
printf '1\ngithub.com/spf13/cobra v1.8.1 h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\ngithub.com/spf13/cobra v1.8.1/go.mod h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n\ngo.sum database tree\n1\nAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n\n— sum.golang.org AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA==\n' \
  > "$tmp/sumdb-cache/gecko/sumdb/sum.golang.org/lookup/github.com/spf13/cobra@v1.8.1"
out="$(cd "$tmp/sumdb" && HOME="$tmp/sumdb-home" XDG_CACHE_HOME="$tmp/sumdb-cache" HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 "$gpm" add github.com/spf13/cobra@v1.8.1 2>&1 || true)"
if [[ -e "$tmp/sumdb/gecko-lock.json" ]]; then
  echo "FAIL: tampered sumdb cache produced a lockfile" >&2; fail=1
else
  echo "ok: tampered sumdb cache accepted nothing"
fi


# 35. Opt-in filesystem sandbox (Landlock): a sandboxed script/test
# binary reads and writes the project and its declared temp
# directory, is denied outside them, and a kernel without Landlock
# refuses instead of running unconfined. Without the opt-in the
# same script behaves exactly as before. The network is not
# restricted and is not asserted here.
mkdir -p "$tmp/sandbox/proj" "$tmp/sandbox/outside"
printf 'secret\n' > "$tmp/sandbox/outside/secret.txt"
cat > "$tmp/sandbox/proj/main.gk" <<'GK'
package main

func main() {
	println("ok")
}
GK
cat > "$tmp/sandbox/proj/main.test.gk" <<'GK'
package main

import os from "os"
import { describe, it, expect } from "gecko/test"

func TestSandbox() {
	describe("sandbox", () => {
		it("reads the project and writes temp", () => {
			var data, err = os.ReadFile("gecko.json")
			expect(err).toBeNull()
			expect(len(data) > 0).toBe(true)
			var f, ferr = os.CreateTemp("", "probe-")
			expect(ferr).toBeNull()
			f.Close()
		})
		it("cannot read outside the project", () => {
			var _, err = os.ReadFile("../outside/secret.txt")
			expect(err != null).toBe(true)
		})
	})
}
GK
python3 - "$tmp/sandbox/proj/gecko.json" <<'PYEOF'
import json, sys
json.dump({"name": "x", "version": "1.0.0", "description": "", "main": "main.gk",
           "scripts": {"probe": "cat ../outside/secret.txt; echo pwned > ../outside/pwned.txt; echo inside > inside.txt; echo tmp > \"$TMPDIR/probe.txt\"; echo done"}},
          open(sys.argv[1], "w"))
PYEOF
out="$(cd "$tmp/sandbox/proj" && "$gpm" run probe 2>&1 || true)"
check "unsandboxed script unchanged" "secret" "$out"
rm -f "$tmp/sandbox/outside/pwned.txt" "$tmp/sandbox/proj/inside.txt"
if [[ "$(uname -s)" == "Linux" ]]; then
	out="$(cd "$tmp/sandbox/proj" && "$gpm" run -sandbox probe 2>&1 || true)"
	if grep -qx "secret" <<<"$out"; then
		echo "FAIL: sandboxed script read outside the project" >&2; fail=1
	else
		echo "ok: sandboxed script denied outside read"
	fi
	check "sandboxed script still runs" "done" "$out"
	[[ ! -e "$tmp/sandbox/outside/pwned.txt" ]] || { echo "FAIL: sandboxed script wrote outside the project" >&2; fail=1; }
	echo "ok: sandboxed script denied outside write"
	[[ -e "$tmp/sandbox/proj/inside.txt" ]] || { echo "FAIL: sandboxed script could not write the project" >&2; fail=1; }
	echo "ok: sandboxed script writes the project"
	out="$(cd "$tmp/sandbox/proj" && GK_SANDBOX_FORCE_ABI=0 "$gpm" run -sandbox probe 2>&1 || true)"
	check "missing Landlock refuses" "refusing to run unconfined" "$out"
	out="$(cd "$tmp/sandbox/proj" && "$gecko" test -sandbox 2>&1 || true)"
	check "sandboxed test binary confined" "2 passed, 0 failed" "$out"
else
	out="$(cd "$tmp/sandbox/proj" && "$gpm" run -sandbox probe 2>&1 || true)"
	check "sandbox refuses off Linux" "requires Linux with Landlock" "$out"
fi
out="$(cd "$tmp/sandbox/proj" && "$gpm" run -sandbox-allow "$tmp/sandbox/outside" probe 2>&1 || true)"
check "sandbox-allow requires sandbox" "-sandbox-allow requires -sandbox" "$out"


if [[ "$fail" != 0 ]]; then
	echo "security-check: FAIL" >&2
	exit 1
fi
echo "security-check: ok"

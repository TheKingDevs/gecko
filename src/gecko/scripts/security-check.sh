#!/usr/bin/env bash
# Regression checks for the security fixes: manifest/lockfile confinement,
# go.mod injection, cache-key traversal, symlink handling and checksum
# verification. Fast and offline; run via `make security-check`.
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
out="$(cd "$tmp/outdir" && GKDIRECT=0 "$gecko" build 2>&1 || true)"
check "outDir escape rejected" "use a relative path inside the project" "$out"
[[ ! -e /tmp/evil/x ]] || { echo "FAIL: outDir escape wrote a binary" >&2; fail=1; }

# 2. Manifest main escaping the project is rejected.
new_project "$tmp/mainescape"
printf '{"name":"x","version":"1.0.0","description":"","main":"../../etc/passwd.gk","scripts":{}}' > "$tmp/mainescape/gecko.json"
out="$(cd "$tmp/mainescape" && GKDIRECT=0 "$gecko" build 2>&1 || true)"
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
out="$(cd "$tmp/inject" && GKDIRECT=0 "$gecko" build 2>&1 || true)"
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

if [[ "$fail" != 0 ]]; then
	echo "security-check: FAIL" >&2
	exit 1
fi
echo "security-check: ok"

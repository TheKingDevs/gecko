#!/usr/bin/env bash
# Validates the Gecko native frontend and Go module compatibility.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"
root="$(cd ../.. && pwd)"
gecko="$root/bin/gecko"

if [[ ! -x "$gecko" ]]; then
	echo "gecko: run 'make build' first" >&2
	exit 1
fi

# The committed source must already be in native frontend form.
"$gecko" fmt main.gk | diff -u main.gk -

"$gecko" build
test -x dist/native-frontend

output="$(dist/native-frontend)"
expected="$(printf 'less than two\nfound two\ngreater than two\nloop 0\nloop 1\nwhile 2\nwhile 3\ncase-hello')"
if [[ "$output" != "$expected" ]]; then
	printf 'native-frontend: unexpected output\n%s\n' "$output" >&2
	exit 1
fi

output="$("$gecko" build bad/main.gk 2>&1 || true)"
if ! printf '%s\n' "$output" | grep -q 'bad/main.gk:4:2: if requires parentheses'; then
	printf 'native-frontend: old syntax was not rejected\n%s\n' "$output" >&2
	exit 1
fi

echo "native-frontend: ok"

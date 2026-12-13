#!/usr/bin/env bash
# Stream gpm add progress through a pseudo-terminal so the live, colored
# progress line is visible. Set DEMO_DELAY=0 to remove the pause between
# packages, or GPM to point at a different gpm binary.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
gpm=${GPM:-$root/bin/gpm}
if [[ ! -x "$gpm" ]]; then
	make -C "$root" build >/dev/null
fi

tmp=${TMPDIR:-/tmp}/gpm-progress-demo.$$
rm -rf "$tmp"
mkdir -p "$tmp/lib"
trap 'rm -rf "$tmp"' EXIT

printf 'package tool\n\nfunc Hello() string { return "ok" }\n' > "$tmp/lib/tool.gk"
(cd "$tmp" && "$gpm" init -y >/dev/null)

delay=${DEMO_DELAY:-0.3}
specs=(
	'example.com/tool-a=./lib'
	'example.com/tool-b=./lib'
	'example.com/tool-c=./lib'
)

if command -v script >/dev/null 2>&1; then
	cmd="cd '$tmp'"
	for spec in "${specs[@]}"; do
		cmd+=" && GPM_COLOR=always '$gpm' add '$spec'"
		if [[ "$delay" != "0" ]]; then
			cmd+=" && sleep '$delay'"
		fi
	done
	script -q -c "$cmd" /dev/null
else
	echo 'script(1) is unavailable; showing plain redirected output instead.' >&2
	for spec in "${specs[@]}"; do
		(cd "$tmp" && "$gpm" add "$spec")
		if [[ "$delay" != "0" ]]; then
			sleep "$delay"
		fi
	done
fi

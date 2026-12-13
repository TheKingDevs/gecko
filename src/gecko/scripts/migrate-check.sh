#!/usr/bin/env bash
# migrate-check.sh [cmp|errors|utf16|list|ring|adler32|fnv|heap|all]
#
# Proves a migrated src/ package still behaves identically: copies the
# package sources into a throwaway user project outside the repo, adds it
# as a local library with gpm, exercises the public API from main.gk and
# compares the output with the expected text. Everything runs through the
# self-contained distribution with no Go on PATH.
#
# errors/wrap.gk imports internal/reflectlite, which only resolves inside
# the std tree, so the isolated errors project copies errors.gk+join.gk
# only; wrap.gk is reported as skipped here and must be proven by swapping
# the files into a copy of the distribution goroot (see migration notes).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
gecko="$root/dist/gecko/bin/gecko"
gpm="$root/dist/gecko/bin/gpm"
[[ -x "$gecko" && -x "$gpm" ]] || { echo "migrate-check: run 'make dist' first" >&2; exit 1; }

which="${1:-all}"
work="$(mktemp -d "${XDG_CACHE_HOME:-$HOME/.cache}/gecko-migrate-check.XXXXXX")"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/home"
run_env() { env -i HOME="$work/home" PATH=/usr/bin:/bin "$@"; }

check_project() {
	local name="$1" expected="$2"
	local project="$work/$name"
	(cd "$project" && run_env "$gpm" init -y >/dev/null)
	(cd "$project" && run_env "$gpm" add "example.com/$name=./lib" >/dev/null)
	local actual
	actual="$(cd "$project" && run_env "$gecko" run 2>&1)" || {
		echo "migrate-check: $name failed to run:" >&2
		echo "$actual" >&2
		exit 1
	}
	if [[ "$actual" != "$expected" ]]; then
		echo "migrate-check: $name output mismatch" >&2
		diff -u <(printf '%s\n' "$expected") <(printf '%s\n' "$actual") >&2 || true
		exit 1
	fi
	echo "migrate-check: $name ok"
}

check_cmp() {
	local project="$work/cmp"
	mkdir -p "$project/lib"
	cp "$root/src/cmp/cmp.gk" "$project/lib/cmp.gk"
	cat >"$project/main.gk" <<'EOF'
package main

import cmp from "example.com/cmp"
import math from "math"

func main() {
	println(cmp.Less(1, 2), cmp.Less("a", "aa"), cmp.Less(1.0, math.NaN()), cmp.Less(math.NaN(), 1.0))
	println(cmp.Compare(1, 2), cmp.Compare("a", "aa"), cmp.Compare(1.5, 1.5), cmp.Compare(math.NaN(), math.NaN()))
	println(cmp.Compare(math.Copysign(0, -1), 0.0), cmp.Compare(uintptr(3), uintptr(4)))
	println(cmp.Or("", "default"), cmp.Or(0, 0, 7), cmp.Or(0, 0))
}
EOF
	check_project cmp 'true true false true
-1 -1 0 0
0 -1
default 7 0'
}

check_errors() {
	local project="$work/errors"
	mkdir -p "$project/lib"
	cp "$root/src/errors/errors.gk" "$root/src/errors/join.gk" "$project/lib/"
	echo "migrate-check: errors/wrap.gk skipped in isolated project (imports internal/reflectlite)"
	cat >"$project/main.gk" <<'EOF'
package main

import errors from "example.com/errors"

func main() {
	var a = errors.New("boom")
	var b = errors.New("boom")
	println(a.Error(), a == b)
	println(errors.ErrUnsupported.Error())
	println(errors.Join(null, null) == null)
	println(errors.Join(null, a, null).Error())
	println(errors.Join(a, errors.New("bam")).Error())
}
EOF
	check_project errors 'boom false
unsupported operation
true
boom
boom
bam'
}

check_utf16() {
	local project="$work/utf16"
	mkdir -p "$project/lib"
	cp "$root/src/unicode/utf16/utf16.gk" "$project/lib/utf16.gk"
	cat >"$project/main.gk" <<'EOF'
package main

import utf16 from "example.com/utf16"

func main() {
	println(utf16.IsSurrogate(0xd800), utf16.IsSurrogate(0xe000), utf16.IsSurrogate('a'))
	println(utf16.DecodeRune(0xd83d, 0xde00), utf16.DecodeRune('a', 'b'))
	var r1: rune
	var r2: rune
	r1, r2 = utf16.EncodeRune(0x1f600)
	println(r1, r2)
	r1, r2 = utf16.EncodeRune('a')
	println(r1, r2)
	println(utf16.RuneLen('a'), utf16.RuneLen(0x1f600), utf16.RuneLen(-1), utf16.RuneLen(0xd800))
	println(utf16.Encode([]rune{'a', 0x1f600, 0xd800}))
	println(utf16.AppendRune([]uint16{}, 'a'))
	println(utf16.AppendRune([]uint16{97}, 0x1f600))
	println(utf16.AppendRune([]uint16{}, -1))
	println(utf16.Decode([]uint16{97, 55357, 56832, 0xd800}))
	println(utf16.Decode([]uint16{}))
}
EOF
	check_project utf16 'true false false
128512 65533
55357 56832
65533 65533
1 2 -1 -1
[97 55357 56832 65533]
[97]
[97 55357 56832]
[65533]
[97 128512 65533]
[]'
}

check_list() {
	local project="$work/list"
	mkdir -p "$project/lib"
	cp "$root/src/container/list/list.gk" "$project/lib/list.gk"
	cat >"$project/main.gk" <<'EOF'
package main

import list from "example.com/list"

func dump(l: *list.List) {
	var e = l.Front()
	for (e = l.Front(); e != null; e = e.Next()) {
		print(e.Value, " ")
	}
	println("| len", l.Len())
}

func main() {
	var l = list.New()
	println(l.Len(), l.Front() == null, l.Back() == null)
	var e4 = l.PushBack(4)
	var e1 = l.PushFront(1)
	l.InsertBefore(3, e4)
	var e2 = l.InsertAfter(2, e1)
	dump(l)
	println(l.Front().Value, l.Back().Value, e2.Prev().Value, e2.Next().Value)
	println(e1.Prev() == null, e4.Next() == null)
	l.MoveToFront(e4)
	dump(l)
	l.MoveToBack(e4)
	dump(l)
	l.MoveBefore(e4, e1)
	dump(l)
	l.MoveAfter(e4, e2)
	dump(l)
	println(l.Remove(e2))
	dump(l)
	var other = list.New()
	other.PushBack(7)
	other.PushBack(8)
	println(l.InsertBefore(99, other.Front()) == null, l.InsertAfter(99, other.Front()) == null)
	l.MoveToFront(other.Front())
	dump(l)
	l.PushBackList(other)
	dump(l)
	l.PushFrontList(other)
	dump(l)
	l.PushBackList(l)
	dump(l)
	var z: list.List
	z.PushBack(9)
	z.PushFront(8)
	dump(&z)
	println(z.Init() == &z, z.Len(), z.Front() == null)
	var e = &list.Element{Value: "x"}
	println(e.Value, e.Next() == null, e.Prev() == null)
}
EOF
	check_project list '0 true true
1 2 3 4 | len 4
1 4 1 3
true true
4 1 2 3 | len 4
1 2 3 4 | len 4
4 1 2 3 | len 4
1 2 4 3 | len 4
2
1 4 3 | len 3
true true
1 4 3 | len 3
1 4 3 7 8 | len 5
7 8 1 4 3 7 8 | len 7
7 8 1 4 3 7 8 7 8 1 4 3 7 8 | len 14
8 9 | len 2
true 0 true
x true true'
}

check_ring() {
	local project="$work/ring"
	mkdir -p "$project/lib"
	cp "$root/src/container/ring/ring.gk" "$project/lib/ring.gk"
	cat >"$project/main.gk" <<'EOF'
package main

import ring from "example.com/ring"

func dump(r: *ring.Ring) {
	r.Do(func(v: any) {
		print(v, " ")
	})
	println("| len", r.Len())
}

func main() {
	println(ring.New(0) == null, ring.New(-3) == null)
	var r = ring.New(5)
	println(r.Len(), r.Value == null)
	var i = 0
	var p = r
	for (i = 0; i < 5; i++) {
		p.Value = i
		p = p.Next()
	}
	dump(r)
	println(r.Next().Value, r.Prev().Value, r.Move(2).Value, r.Move(-1).Value, r.Move(7).Value, r.Move(0) == r)
	var s = ring.New(2)
	s.Value = 10
	s.Next().Value = 11
	var back = r.Link(s)
	println(back.Value)
	dump(r)
	var removed = r.Unlink(2)
	dump(r)
	dump(removed)
	println(r.Unlink(0) == null, r.Unlink(-1) == null)
	var z: ring.Ring
	println(z.Len(), z.Next() == &z, z.Prev() == &z, z.Move(3) == &z)
	var one = ring.New(1)
	one.Value = "x"
	dump(one)
	println(one.Next() == one, one.Prev() == one)
	var empty: *ring.Ring
	println(empty.Len())
	empty.Do(func(v: any) {
		println("never", v)
	})
	println("done")
}
EOF
	check_project ring 'true true
5 true
0 1 2 3 4 | len 5
1 4 2 4 2 true
1
0 10 11 1 2 3 4 | len 7
0 1 2 3 4 | len 5
10 11 | len 2
true true
1 true true true
x | len 1
true true
0
done'
}

check_adler32() {
	# adler32.gk imports internal/byteorder, which only resolves inside
	# the std tree, so the isolated project cannot build it; the package
	# is reported as skipped here and must be proven by swapping the
	# files into a copy of the distribution goroot (see migration notes).
	echo "migrate-check: adler32 skipped-isolated (imports internal/byteorder)"
}

check_fnv() {
	# fnv.gk imports internal/byteorder, which only resolves inside
	# the std tree, so the isolated project cannot build it; the package
	# is reported as skipped here and must be proven by swapping the
	# files into a copy of the distribution goroot (see migration notes).
	echo "migrate-check: fnv skipped-isolated (imports internal/byteorder)"
}

check_heap() {
	local project="$work/heap"
	mkdir -p "$project/lib"
	cp "$root/src/container/heap/heap.gk" "$project/lib/heap.gk"
	cat >"$project/main.gk" <<'EOF'
package main

import heap from "example.com/heap"

type IntHeap []int

func (h: IntHeap) Len(): int {
	return len(h)
}

export Len

func (h: IntHeap) Less(i: int, j: int): boolean {
	return h[i] < h[j]
}

export Less

func (h: IntHeap) Swap(i: int, j: int) {
	h[i], h[j] = h[j], h[i]
}

export Swap

func (h: *IntHeap) Push(x: any) {
	(*h) = append(*h, x.(int))
}

export Push

func (h: *IntHeap) Pop(): any {
	var old = *h
	var n = len(old)
	var x = old[n-1]
	(*h) = old[0 : n-1]
	return x
}

export Pop

func main() {
	var h = &IntHeap{2, 1, 5}
	heap.Init(h)
	println((*h)[0], h.Len())
	heap.Push(h, 3)
	heap.Push(h, 0)
	println((*h)[0], h.Len())
	var out: []int
	for (h.Len() > 0) {
		out = append(out, heap.Pop(h).(int))
	}
	println(out)
	var h2 = &IntHeap{10, 20, 30, 40}
	heap.Init(h2)
	println(heap.Remove(h2, 1), (*h2)[0], h2.Len())
	(*h2)[0] = 99
	heap.Fix(h2, 0)
	println((*h2)[0])
	var h3 = &IntHeap{7}
	heap.Init(h3)
	println(heap.Pop(h3), h3.Len())
	var h4 = &IntHeap{}
	heap.Init(h4)
	heap.Push(h4, 42)
	println(heap.Pop(h4), h4.Len())
}
EOF
	check_project heap '1 3
0 5
[0 1 2 3 5]
20 10 3
30
7 0
42 0'
}

case "$which" in
cmp) check_cmp ;;
utf16) check_utf16 ;;
list) check_list ;;
ring) check_ring ;;
adler32) check_adler32 ;;
fnv) check_fnv ;;
heap) check_heap ;;
errors) check_errors ;;
all) check_cmp; check_errors; check_utf16; check_list; check_ring; check_adler32; check_fnv; check_heap ;;
*) echo "usage: migrate-check.sh [cmp|errors|utf16|list|ring|adler32|fnv|heap|all]" >&2; exit 2 ;;
esac

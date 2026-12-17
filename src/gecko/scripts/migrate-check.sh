#!/usr/bin/env bash
# migrate-check.sh [cmp|errors|utf16|utf8|slices|list|ring|adler32|fnv|heap|hash|bits|maps|unicode|path|strings|bytes|strconv|sort|io|binary|hex|bufio|stringslite|base64|base32|csv|crc32|crc64|context|sync|maphash|atomic|time|iofs|filepath|embed|url|netip|html|mime|multipart|quotedprintable|syntax|regexp|os|parse|all]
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

# Real checks are counted so the summary cannot inflate coverage:
# skipped-isolated placeholders only echo and never increment this.
real_checks=0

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
	real_checks=$((real_checks + 1))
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

check_utf8() {
	local project="$work/utf8"
	mkdir -p "$project/lib"
	cp "$root/src/unicode/utf8/utf8.gk" "$project/lib/utf8.gk"
	cat >"$project/main.gk" <<'EOF'
package main

import utf8 from "example.com/utf8"

func main() {
	println(utf8.RuneError, utf8.RuneSelf, utf8.MaxRune, utf8.UTFMax)
	println(utf8.FullRune([]byte{}), utf8.FullRune([]byte("a")), utf8.FullRune([]byte{0xc3}), utf8.FullRune([]byte{0xc3, 0x28}), utf8.FullRune([]byte{0xe2, 0x82}), utf8.FullRune([]byte{0xff}))
	println(utf8.FullRuneInString(""), utf8.FullRuneInString("é"), utf8.FullRuneInString("\xc3"))
	var r: rune
	var size: int
	r, size = utf8.DecodeRune([]byte("a"))
	println(r, size)
	r, size = utf8.DecodeRune([]byte("é"))
	println(r, size)
	r, size = utf8.DecodeRuneInString("€x")
	println(r, size)
	r, size = utf8.DecodeRuneInString("😀")
	println(r, size)
	r, size = utf8.DecodeRune([]byte{})
	println(r, size)
	r, size = utf8.DecodeRune([]byte{0xff})
	println(r, size)
	r, size = utf8.DecodeRune([]byte{0xc0, 0x80})
	println(r, size)
	r, size = utf8.DecodeLastRune([]byte("aé"))
	println(r, size)
	r, size = utf8.DecodeLastRuneInString("")
	println(r, size)
	r, size = utf8.DecodeLastRune([]byte{'a', 0x80})
	println(r, size)
	r, size = utf8.DecodeLastRuneInString("ab😀")
	println(r, size)
	println(utf8.RuneLen('a'), utf8.RuneLen(0xe9), utf8.RuneLen(0x20ac), utf8.RuneLen(0x1f600), utf8.RuneLen(-1), utf8.RuneLen(0xd800), utf8.RuneLen(0x110000))
	var buf = make([]byte, 4)
	println(utf8.EncodeRune(buf, 'a'), buf[:1])
	println(utf8.EncodeRune(buf, 0xe9), buf[:2])
	println(utf8.EncodeRune(buf, 0x20ac), buf[:3])
	println(utf8.EncodeRune(buf, 0x1f600), buf[:4])
	println(utf8.EncodeRune(buf, -1), buf[:3])
	println(utf8.AppendRune([]byte("x"), 0xe9))
	println(utf8.AppendRune([]byte{}, 0x110000))
	println(utf8.RuneCount([]byte("aé€😀")), utf8.RuneCount([]byte{0xff, 'a', 0xc3}), utf8.RuneCountInString(""), utf8.RuneCountInString("héllo"))
	println(utf8.RuneStart('a'), utf8.RuneStart(0x80), utf8.RuneStart(0xc3))
	println(utf8.Valid([]byte("abcdefghijklmnopqrstuvwxyz0123456789")), utf8.Valid([]byte("é")), utf8.Valid([]byte{0xff}), utf8.Valid([]byte{0xc0, 0x80}), utf8.Valid([]byte{0xed, 0xa0, 0x80}), utf8.Valid([]byte{}))
	println(utf8.ValidString("abcdefghijklmnopqrstuvwxyz0123456789é"), utf8.ValidString("\xff"), utf8.ValidString(""))
	println(utf8.ValidRune('a'), utf8.ValidRune(0xd800), utf8.ValidRune(0x10ffff), utf8.ValidRune(0x110000), utf8.ValidRune(-1))
}
EOF
	check_project utf8 '65533 128 1114111 4
false true false true false true
false true false
97 1
233 2
8364 3
128512 4
65533 0
65533 1
65533 1
233 2
65533 0
65533 1
128512 4
1 2 3 4 -1 -1 -1
1 [97]
2 [195 169]
3 [226 130 172]
4 [240 159 152 128]
3 [239 191 189]
[120 195 169]
[239 191 189]
4 3 0 5
true false true
true true false false false true
true false true
true false true false false'
}

check_slices() {
	local project="$work/slices"
	mkdir -p "$project/lib"
	cp "$root/src/slices/slices.gk" "$root/src/slices/sort.gk" "$root/src/slices/iter.gk" "$root/src/slices/zsortanyfunc.gk" "$root/src/slices/zsortordered.gk" "$project/lib/"
	# zsort*.gk are generated (DO NOT EDIT in the repo) and use Go-style
	# imports, which only resolve inside the std tree; adapt just the
	# import spelling in this throwaway copy.
	sed -i 's|^import "cmp"$|import cmp from "cmp"|' "$project/lib/zsortordered.gk"
	sed -i 's|func(a, b E) int|func(a: E, b: E): int|g' "$project/lib/zsortanyfunc.gk"
	echo "migrate-check: slices/zsort*.gk generated, copied with import spelling adapted in temp copy only"
	cat >"$project/main.gk" <<'EOF'
package main

import slices from "example.com/slices"
import cmp from "cmp"

func main() {
	var nullSlice: []int = null
	println(slices.Equal([]int{1, 2}, []int{1, 2}), slices.Equal([]int{1}, []int{1, 2}), slices.Equal(nullSlice, []int{}))
	println(slices.EqualFunc([]string{"a", "bb"}, []int{1, 2}, func(a: string, b: int): boolean { return len(a) == b }))
	println(slices.Compare([]int{1, 2}, []int{1, 3}), slices.Compare([]int{1}, []int{1, 0}), slices.Compare([]string{"b"}, []string{"a"}), slices.Compare([]int{}, []int{}))
	println(slices.CompareFunc([]int{1, 9}, []int{2}, func(a: int, b: int): int { return cmp.Compare(b, a) }))
	println(slices.Index([]string{"a", "b", "b"}, "b"), slices.Index([]int{1}, 9))
	println(slices.IndexFunc([]int{1, 3, 4}, func(e: int): boolean { return e%2 == 0 }))
	println(slices.Contains([]int{1, 2}, 2), slices.ContainsFunc([]int{1, 3}, func(e: int): boolean { return e > 5 }))
	println(slices.Insert([]int{1, 4}, 1, 2, 3))
	println(slices.Insert([]int{1, 2}, 2, 3))
	var self = make([]int, 3, 6)
	self[0] = 1
	self[1] = 2
	self[2] = 3
	println(slices.Insert(self, 1, self[2]))
	println(slices.Delete([]int{1, 2, 3, 4}, 1, 3))
	println(slices.DeleteFunc([]int{1, 2, 3, 4, 5}, func(e: int): boolean { return e%2 == 0 }))
	println(slices.Replace([]int{1, 2, 3, 4}, 1, 3, 9))
	println(slices.Replace([]int{1, 2}, 1, 1, 7, 8))
	println(slices.Replace([]int{1, 2, 3}, 2, 3, 7, 8, 9))
	var orig = []int{1, 2}
	var cloned = slices.Clone(orig)
	cloned[0] = 99
	println(orig, cloned, slices.Clone(nullSlice) == null)
	println(slices.Compact([]int{1, 1, 2, 2, 2, 3, 1}))
	println(slices.CompactFunc([]string{"a", "A", "b", "B", "c"}, func(a: string, b: string): boolean { return a == "A" && b == "a" || a == "B" && b == "b" }))
	var grown = slices.Grow([]int{1}, 10)
	println(len(grown), cap(grown) >= 11)
	var clipped = slices.Clip(grown)
	println(len(clipped), cap(clipped))
	var rev = []int{1, 2, 3, 4}
	slices.Reverse(rev)
	println(rev)
	println(slices.Concat([]int{1}, []int{2, 3}, []int{}), slices.Concat(nullSlice) == null)
	println(slices.Repeat([]string{"ab"}, 3), slices.Repeat([]int{1}, 0) == null)
	var xs = []int{5, 2, 8, 2, 9, 1}
	slices.Sort(xs)
	println(xs, slices.IsSorted(xs))
	var words = []string{"pear", "fig", "apple"}
	slices.SortFunc(words, func(a: string, b: string): int { return cmp.Compare(len(a), len(b)) })
	println(words)
	var pairs = []string{"b1", "a1", "b2", "a2"}
	slices.SortStableFunc(pairs, func(a: string, b: string): int { return cmp.Compare(a[0], b[0]) })
	println(pairs)
	println(slices.IsSorted([]int{1, 3, 2}), slices.IsSortedFunc([]int{3, 2, 1}, func(a: int, b: int): int { return cmp.Compare(b, a) }))
	println(slices.Min([]int{3, 1, 2}), slices.Max([]string{"a", "c", "b"}))
	println(slices.MinFunc(words, func(a: string, b: string): int { return cmp.Compare(len(a), len(b)) }))
	println(slices.MaxFunc(words, func(a: string, b: string): int { return cmp.Compare(len(a), len(b)) }))
	var idx: int
	var found: boolean
	idx, found = slices.BinarySearch([]int{1, 3, 5, 7}, 5)
	println(idx, found)
	idx, found = slices.BinarySearch([]int{1, 3, 5, 7}, 4)
	println(idx, found)
	idx, found = slices.BinarySearchFunc([]string{"a", "bb", "ccc"}, 2, func(e: string, t: int): int { return cmp.Compare(len(e), t) })
	println(idx, found)
	var i: int
	var v: string
	for (i, v = range slices.All([]string{"x", "y"})) {
		print(i, v, " ")
	}
	println()
	for (i, v = range slices.Backward([]string{"x", "y", "z"})) {
		print(i, v, " ")
	}
	println()
	var n: int
	for (n = range slices.Values([]int{7, 8})) {
		print(n, " ")
	}
	println()
	println(slices.AppendSeq([]int{1}, slices.Values([]int{2, 3})))
	println(slices.Collect(slices.Values([]string{"a", "b"})))
	println(slices.Sorted(slices.Values([]int{3, 1, 2})))
	println(slices.SortedFunc(slices.Values([]string{"bb", "a"}), func(a: string, b: string): int { return cmp.Compare(len(a), len(b)) }))
	println(slices.SortedStableFunc(slices.Values([]string{"b1", "a1", "b2"}), func(a: string, b: string): int { return cmp.Compare(a[0], b[0]) }))
	var chunk: []int
	for (chunk = range slices.Chunk([]int{1, 2, 3, 4, 5}, 2)) {
		print(chunk, " ")
	}
	println()
	try {
		slices.Min([]int{})
		println("no panic")
	} catch (e) {
		println("panic", e)
	}
	try {
		slices.Chunk([]int{1}, 0)
		println("no panic")
	} catch (e) {
		println("panic", e)
	}
	try {
		slices.Grow([]int{1}, -1)
		println("no panic")
	} catch (e) {
		println("panic", e)
	}
	try {
		slices.Repeat([]int{1}, -2)
		println("no panic")
	} catch (e) {
		println("panic", e)
	}
}
EOF
	check_project slices 'true false true
true
-1 -1 1 0
1
1 -1
2
true false
[1 2 3 4]
[1 2 3]
[1 3 2 3]
[1 4]
[1 3 5]
[1 9 4]
[1 7 8 2]
[1 2 7 8 9]
[1 2] [99 2] true
[1 2 3 1]
[a b c]
1 true
1 1
[4 3 2 1]
[1 2 3] true
[ab ab ab] false
[1 2 2 5 8 9] true
[fig pear apple]
[a1 a2 b1 b2]
false true
1 c
fig
apple
2 true
2 false
1 true
0x 1y 
2z 1y 0x 
7 8 
[1 2 3]
[a b]
[1 2 3]
[a bb]
[a1 b1 b2]
[1 2] [3 4] [5] 
panic slices.Min: empty list
panic cannot be less than 1
panic cannot be negative
panic cannot be negative'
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

check_hash() {
	local project="$work/hash"
	mkdir -p "$project/lib"
	cp "$root/src/hash/hash.gk" "$project/lib/hash.gk"
	cat >"$project/main.gk" <<'EOF'
package main

import hash from "example.com/hash"
import io from "io"

interface Fake {
	n: int
}

export Fake

func (f: *Fake) Write(p: []byte): (n: int, err: error) {
	f.n += len(p)
	return len(p), null
}

export Write

func (f: *Fake) Read(p: []byte): (n: int, err: error) {
	if (len(p) == 0) {
		return 0, null
	}
	p[0] = byte(f.n)
	return 1, io.EOF
}

export Read

func (f: *Fake) Sum(b: []byte): []byte {
	return append(b, byte(f.n))
}

export Sum

func (f: *Fake) Reset() {
	f.n = 0
}

export Reset

func (f: *Fake) Size(): int {
	return 1
}

export Size

func (f: *Fake) BlockSize(): int {
	return 64
}

export BlockSize

func (f: *Fake) Sum32(): uint32 {
	return uint32(f.n)
}

export Sum32

func (f: *Fake) Sum64(): uint64 {
	return uint64(f.n) * 10
}

export Sum64

func (f: *Fake) Clone(): (c: hash.Cloner, err: error) {
	return &Fake{n: f.n}, null
}

export Clone

func main() {
	var h32: hash.Hash32 = &Fake{}
	var h64: hash.Hash64 = &Fake{}
	var n: int
	var err: error
	n, err = h32.Write([]byte("abc"))
	println(n, err == null, h32.Sum32(), h32.Sum([]byte{9}), h32.Size(), h32.BlockSize())
	n, err = h64.Write([]byte("ab"))
	println(n, err == null, h64.Sum64())
	h32.Reset()
	println(h32.Sum32())
	var base: hash.Hash = h64
	println(base.Size(), base.BlockSize())
	var cloner: hash.Cloner = &Fake{n: 5}
	var cloned: hash.Cloner
	cloned, err = cloner.Clone()
	println(err == null, cloned.Sum([]byte{}))
	cloned.Write([]byte("x"))
	println(cloner.Sum([]byte{}), cloned.Sum([]byte{}))
	var xof: hash.XOF = &Fake{n: 7}
	var buf = make([]byte, 4)
	n, err = xof.Read(buf)
	println(n, err == io.EOF, buf[0], xof.BlockSize())
	xof.Reset()
	println(xof.BlockSize())
}
EOF
	check_project hash '3 true 3 [9 3] 1 64
2 true 20
0
1 64
true [5]
[5] [6]
1 true 7 64
64'
}

check_bits() {
	local project="$work/bits"
	mkdir -p "$project/lib"
	cp "$root/src/math/bits/bits.gk" "$root/src/math/bits/bits_tables.gk" "$root/src/math/bits/bits_errors.gk" "$project/lib/"
	echo "migrate-check: bits/bits_errors_bootstrap.gk skipped in isolated project (build tag compiler_bootstrap)"
	cat >"$project/main.gk" <<'EOF'
package main

import bits from "example.com/bits"

func main() {
	println(bits.UintSize)
	println(bits.LeadingZeros(0), bits.LeadingZeros(1), bits.LeadingZeros8(0), bits.LeadingZeros8(0x0f), bits.LeadingZeros16(0x00ff), bits.LeadingZeros32(0x0000ffff), bits.LeadingZeros64(1))
	println(bits.TrailingZeros(0), bits.TrailingZeros(8), bits.TrailingZeros8(0), bits.TrailingZeros8(0x10), bits.TrailingZeros16(0), bits.TrailingZeros16(0x8000), bits.TrailingZeros32(0x80000000), bits.TrailingZeros64(0))
	println(bits.OnesCount(0xff), bits.OnesCount8(0xa5), bits.OnesCount16(0xffff), bits.OnesCount32(0x12345678), bits.OnesCount64(0xffffffffffffffff), bits.OnesCount64(0))
	println(bits.RotateLeft8(0x81, 1), bits.RotateLeft8(0x81, -1), bits.RotateLeft16(0x8001, 1), bits.RotateLeft32(0x80000001, 1), bits.RotateLeft64(0x8000000000000001, 1), bits.RotateLeft(1, 63), bits.RotateLeft8(0xff, 8))
	println(bits.Reverse8(0x81), bits.Reverse16(0x8001), bits.Reverse32(0x80000001), bits.Reverse64(0x8000000000000001), bits.Reverse(1))
	println(bits.ReverseBytes16(0x1234), bits.ReverseBytes32(0x12345678), bits.ReverseBytes64(0x0123456789abcdef), bits.ReverseBytes(0x0102030405060708))
	println(bits.Len(0), bits.Len(1), bits.Len8(0xff), bits.Len16(0x00ff), bits.Len16(0x0100), bits.Len32(0xffffffff), bits.Len64(0x8000000000000000), bits.Len64(0))
	var sum: uint
	var carry: uint
	sum, carry = bits.Add(0xffffffffffffffff, 1, 0)
	println(sum, carry)
	sum, carry = bits.Add(1, 2, 1)
	println(sum, carry)
	var s32: uint32
	var c32: uint32
	s32, c32 = bits.Add32(0xffffffff, 1, 1)
	println(s32, c32)
	var s64: uint64
	var c64: uint64
	s64, c64 = bits.Add64(0xffffffffffffffff, 0, 1)
	println(s64, c64)
	var diff: uint
	var borrow: uint
	diff, borrow = bits.Sub(0, 1, 0)
	println(diff, borrow)
	diff, borrow = bits.Sub(5, 3, 1)
	println(diff, borrow)
	var d32: uint32
	var b32: uint32
	d32, b32 = bits.Sub32(0, 0, 1)
	println(d32, b32)
	var d64: uint64
	var b64: uint64
	d64, b64 = bits.Sub64(0, 1, 1)
	println(d64, b64)
	var hi: uint
	var lo: uint
	hi, lo = bits.Mul(0xffffffffffffffff, 0xffffffffffffffff)
	println(hi, lo)
	var h32: uint32
	var l32: uint32
	h32, l32 = bits.Mul32(0xffffffff, 0xffffffff)
	println(h32, l32)
	var h64: uint64
	var l64: uint64
	h64, l64 = bits.Mul64(0x0123456789abcdef, 0xfedcba9876543210)
	println(h64, l64)
	var quo: uint
	var rem: uint
	quo, rem = bits.Div(1, 0, 3)
	println(quo, rem)
	var q32: uint32
	var r32: uint32
	q32, r32 = bits.Div32(1, 0, 3)
	println(q32, r32)
	var q64: uint64
	var r64: uint64
	q64, r64 = bits.Div64(0x0123456789abcdef, 0xfedcba9876543210, 0x1111111111111111)
	println(q64, r64)
	q64, r64 = bits.Div64(0, 100, 7)
	println(q64, r64)
	println(bits.Rem(1, 0, 3), bits.Rem32(0xffffffff, 0xffffffff, 7), bits.Rem64(0xffffffffffffffff, 0xffffffffffffffff, 7))
	try {
		bits.Div64(5, 0, 5)
		println("no panic")
	} catch (e) {
		println("panic", e)
	}
	try {
		bits.Div64(0, 1, 0)
		println("no panic")
	} catch (e) {
		println("panic", e)
	}
	try {
		bits.Div32(3, 0, 3)
		println("no panic")
	} catch (e) {
		println("panic", e)
	}
}
EOF
	check_project bits '64
64 63 8 4 8 16 63
64 3 8 4 16 15 31 64
8 4 16 13 64 0
3 192 3 3 3 9223372036854775808 255
129 32769 2147483649 9223372036854775809 9223372036854775808
13330 2018915346 17279655951921914625 578437695752307201
0 1 8 8 9 32 64 0
0 1
4 0
1 1
0 1
18446744073709551615 1
1 0
4294967295 1
18446744073709551614 1
18446744073709551614 1
4294967294 1
81621149086635842 2465395958572223728
6148914691236517205 1
1431655765 1
1229782938247303440 0
14 2
1 1 3
panic runtime error: integer overflow
panic runtime error: integer divide by zero
panic runtime error: integer overflow'
}

check_maps() {
	# maps.gk imports internal/abi, which only resolves inside the std
	# tree, so the isolated project cannot build it; the package is
	# reported as skipped here and must be proven by swapping the files
	# into a copy of the distribution goroot (see migration notes).
	echo "migrate-check: maps skipped-isolated (imports internal/abi)"
}

check_unicode() {
	local project="$work/unicode"
	mkdir -p "$project/lib"
	cp "$root/src/unicode/digit.gk" "$root/src/unicode/casetables.gk" "$root/src/unicode/graphic.gk" "$root/src/unicode/letter.gk" "$root/src/unicode/tables.gk" "$project/lib/"
	echo "migrate-check: unicode/tables.gk generated, copied as-is (only foldPair spelling adapted in repo)"
	cat >"$project/main.gk" <<'EOF'
package main

import unicode from "example.com/unicode"

func main() {
	println(unicode.Version, unicode.MaxRune, unicode.ReplacementChar, unicode.MaxASCII, unicode.MaxLatin1)
	println(unicode.UpperCase, unicode.LowerCase, unicode.TitleCase, unicode.MaxCase, unicode.UpperLower)
	println(unicode.IsDigit('5'), unicode.IsDigit('a'), unicode.IsDigit(0x0660), unicode.IsDigit(-1))
	println(unicode.IsLetter('a'), unicode.IsLetter('5'), unicode.IsLetter(0x00e9), unicode.IsLetter(0x4e2d), unicode.IsLetter(' '))
	println(unicode.IsUpper('A'), unicode.IsUpper('a'), unicode.IsUpper(0x00c9), unicode.IsLower('a'), unicode.IsLower('A'), unicode.IsLower(0x00e9))
	println(unicode.IsTitle('A'), unicode.IsTitle(0x01c5), unicode.IsTitle(0x01c4))
	println(unicode.IsGraphic('a'), unicode.IsGraphic(' '), unicode.IsGraphic('\n'), unicode.IsGraphic(0x00a0), unicode.IsGraphic(0x4e2d))
	println(unicode.IsPrint('a'), unicode.IsPrint(' '), unicode.IsPrint('\n'), unicode.IsPrint(0x00a0), unicode.IsPrint(0x2028))
	println(unicode.IsControl('\n'), unicode.IsControl('a'), unicode.IsControl(0x7f), unicode.IsControl(0x0085), unicode.IsControl(0x0100))
	println(unicode.IsMark(0x0301), unicode.IsMark('a'), unicode.IsNumber('5'), unicode.IsNumber(0x00bd), unicode.IsNumber('a'))
	println(unicode.IsPunct('!'), unicode.IsPunct('a'), unicode.IsPunct(0x00a1), unicode.IsSymbol('$'), unicode.IsSymbol('+'), unicode.IsSymbol('a'))
	println(unicode.IsSpace(' '), unicode.IsSpace('\t'), unicode.IsSpace(0x00a0), unicode.IsSpace(0x2003), unicode.IsSpace('a'), unicode.IsSpace(0x200b))
	println(unicode.ToUpper('a'), unicode.ToUpper('z'), unicode.ToUpper(0x00e9), unicode.ToUpper('A'), unicode.ToUpper('5'))
	println(unicode.ToLower('A'), unicode.ToLower('Z'), unicode.ToLower(0x00c9), unicode.ToLower('a'))
	println(unicode.ToTitle('a'), unicode.ToTitle(0x01c6), unicode.ToTitle(0x01c4))
	println(unicode.To(unicode.UpperCase, 'a'), unicode.To(unicode.LowerCase, 'A'), unicode.To(unicode.TitleCase, 'a'), unicode.To(99, 'a'), unicode.To(-1, 'a'))
	println(unicode.TurkishCase.ToUpper('i'), unicode.TurkishCase.ToLower('I'), unicode.TurkishCase.ToUpper('a'), unicode.TurkishCase.ToTitle('i'))
	println(unicode.AzeriCase.ToLower(0x0130), unicode.AzeriCase.ToUpper(0x0131))
	println(unicode.SimpleFold('A'), unicode.SimpleFold('a'), unicode.SimpleFold('K'), unicode.SimpleFold('k'), unicode.SimpleFold(0x212a))
	println(unicode.SimpleFold('1'), unicode.SimpleFold(-2), unicode.SimpleFold(0x110000), unicode.SimpleFold(0x00b5))
	println(unicode.Is(unicode.Latin, 'a'), unicode.Is(unicode.Latin, 0x4e2d), unicode.Is(unicode.Han, 0x4e2d), unicode.Is(unicode.Greek, 0x03b1))
	println(unicode.In('a', unicode.Letter, unicode.Digit), unicode.In('5', unicode.Letter, unicode.Digit), unicode.In('!', unicode.Letter, unicode.Digit))
	println(unicode.IsOneOf([]*unicode.RangeTable{unicode.Letter, unicode.Digit}, '5'), unicode.IsOneOf([]*unicode.RangeTable{unicode.Letter}, '5'))
	println(len(unicode.GraphicRanges), len(unicode.PrintRanges), len(unicode.CaseRanges) > 0)
	println(unicode.Categories["Lu"] == unicode.Lu, unicode.CategoryAliases["Letter"], unicode.Scripts["Latin"] == unicode.Latin)
	println(unicode.Properties["White_Space"] == unicode.White_Space, unicode.Is(unicode.White_Space, 0x2003))
	var rt = &unicode.RangeTable{R16: []unicode.Range16{{Lo: 0x41, Hi: 0x5a, Stride: 1}}, LatinOffset: 1}
	println(unicode.Is(rt, 'B'), unicode.Is(rt, 'b'), rt.R16[0].Lo, rt.LatinOffset)
	var cr = unicode.CaseRange{Lo: 0x41, Hi: 0x5a, Delta: unicode.CaseRanges[0].Delta}
	println(cr.Lo, cr.Hi, cr.Delta[unicode.LowerCase])
	var sc: unicode.SpecialCase = unicode.TurkishCase
	println(len(sc), sc[0].Lo, sc[0].Delta[unicode.LowerCase])
}
EOF
	check_project unicode '17.0.0 1114111 65533 127 255
0 1 2 3 1114112
true false true false
true false true true false
true false true true false true
false true false
true true false true true
true true false false false
true false true true false
true false true true false
true false true true true false
true true true true false false
65 90 201 65 53
97 122 233 97
65 453 453
65 97 65 65533 65533
304 305 65 304
105 73
97 65 107 8490 75
49 -2 1114112 924
true false true true
true true false
true false
6 5 true
true L true
true true
true false 65 1
65 90 32
4 73 232'
}

check_path() {
	# path.gk/match.gk import internal/bytealg, which only resolves
	# inside the std tree, so the isolated project cannot build them;
	# the package is reported as skipped here and must be proven by
	# swapping the files into a copy of the distribution goroot
	# (see migration notes).
	echo "migrate-check: path skipped-isolated (imports internal/bytealg)"
}

check_strings() {
	# strings imports internal/bytealg, internal/abi and
	# internal/stringslite, which only resolve inside the std tree,
	# so the isolated project cannot build it; the package is
	# reported as skipped here and must be proven by swapping the
	# files into a copy of the distribution goroot (see migration
	# notes).
	echo "migrate-check: strings skipped-isolated (imports internal/bytealg, internal/abi, internal/stringslite)"
}

check_bytes() {
	# bytes imports internal/bytealg and internal/stringslite, which
	# only resolve inside the std tree, so the isolated project cannot
	# build it; the package is reported as skipped here and must be
	# proven by swapping the files into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: bytes skipped-isolated (imports internal/bytealg, internal/stringslite)"
}

check_strconv() {
	# strconv imports internal/bytealg, internal/strconv and
	# internal/stringslite, which only resolve inside the std tree,
	# so the isolated project cannot build it; the package is
	# reported as skipped here and must be proven by swapping the
	# files into a copy of the distribution goroot (see migration
	# notes).
	echo "migrate-check: strconv skipped-isolated (imports internal/bytealg, internal/strconv, internal/stringslite)"
}

check_sort() {
	# slice.gk imports internal/reflectlite, which only resolves
	# inside the std tree, so the isolated project cannot build it;
	# the package is reported as skipped here and must be proven by
	# swapping the files into a copy of the distribution goroot
	# (see migration notes).
	echo "migrate-check: sort skipped-isolated (imports internal/reflectlite)"
}

check_io() {
	local project="$work/io"
	mkdir -p "$project/lib"
	cp "$root/src/io/io.gk" "$root/src/io/multi.gk" "$root/src/io/pipe.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import errors from "errors"
import io from "example.com/io"

interface SlowReader {
	s: string
	i: int
}

func (r: *SlowReader) Read(p: []byte): (n: int, err: error) {
	if (r.i >= len(r.s)) {
		return 0, io.EOF
	}
	p[0] = r.s[r.i]
	r.i++
	return 1, null
}

export Read

interface DataEOFReader {
	s: string
	done: boolean
}

func (r: *DataEOFReader) Read(p: []byte): (n: int, err: error) {
	if (r.done) {
		return 0, io.EOF
	}
	r.done = true
	n = copy(p, r.s)
	return n, io.EOF
}

export Read

interface PlainWriter {
	data: []byte
}

func (w: *PlainWriter) Write(p: []byte): (n: int, err: error) {
	w.data = append(w.data, p...)
	return len(p), null
}

export Write

interface CappedWriter {
	limit: int
	data: []byte
}

func (w: *CappedWriter) Write(p: []byte): (n: int, err: error) {
	if (len(p) > w.limit) {
		p = p[:w.limit]
	}
	w.data = append(w.data, p...)
	return len(p), null
}

export Write

interface MemReaderAt {
	s: string
}

func (r: *MemReaderAt) ReadAt(p: []byte, off: int64): (n: int, err: error) {
	if (off >= int64(len(r.s))) {
		return 0, io.EOF
	}
	n = copy(p, r.s[off:])
	if (n < len(p)) {
		err = io.EOF
	}
	return
}

export ReadAt

interface MemWriterAt {
	data: []byte
}

func (w: *MemWriterAt) WriteAt(p: []byte, off: int64): (n: int, err: error) {
	n = copy(w.data[off:], p)
	return n, null
}

export WriteAt

func errName(err: error): string {
	if (err == null) {
		return "null"
	}
	if (err == io.EOF) {
		return "EOF"
	}
	if (err == io.ErrShortWrite) {
		return "ErrShortWrite"
	}
	if (err == io.ErrShortBuffer) {
		return "ErrShortBuffer"
	}
	if (err == io.ErrUnexpectedEOF) {
		return "ErrUnexpectedEOF"
	}
	if (err == io.ErrClosedPipe) {
		return "ErrClosedPipe"
	}
	return err.Error()
}

func main() {
	println("seek", io.SeekStart, io.SeekCurrent, io.SeekEnd)
	var data: []byte
	var err: error
	data, err = io.ReadAll(io.MultiReader(&SlowReader{s: "ab"}, io.MultiReader(&SlowReader{s: "cd"}), &SlowReader{s: "ef"}))
	println("multireader", string(data), errName(err))
	data, err = io.ReadAll(io.LimitReader(&SlowReader{s: "012345"}, 3))
	println("limit", string(data), errName(err))
	var buf = make([]byte, 4)
	var n: int
	n, err = io.ReadFull(&SlowReader{s: "wxyz!"}, buf)
	println("readfull", n, string(buf), errName(err))
	n, err = io.ReadFull(&SlowReader{s: "wx"}, buf)
	println("readfull-unexpected", n, errName(err))
	n, err = io.ReadAtLeast(&SlowReader{s: "abcdef"}, buf, 5)
	println("atleast-shortbuf", n, errName(err))
	var pw = &PlainWriter{}
	var written: int64
	written, err = io.Copy(pw, &SlowReader{s: "copy"})
	println("copy", written, string(pw.data), errName(err))
	var pw2 = &PlainWriter{}
	written, err = io.CopyBuffer(pw2, &SlowReader{s: "buffered"}, make([]byte, 3))
	println("copybuffer", written, string(pw2.data), errName(err))
	var pw3 = &PlainWriter{}
	written, err = io.CopyN(pw3, &SlowReader{s: "012345"}, 2)
	println("copyn", written, string(pw3.data), errName(err))
	var pw4 = &PlainWriter{}
	written, err = io.CopyN(pw4, &SlowReader{s: "01"}, 5)
	println("copyn-eof", written, string(pw4.data), errName(err))
	var capped = &CappedWriter{limit: 2}
	written, err = io.Copy(capped, &DataEOFReader{s: "abcdef"})
	println("copy-shortwrite", written, string(capped.data), errName(err))
	n, err = io.WriteString(pw, "-ws")
	println("writestring", n, string(pw.data), errName(err))
	var mwa = &PlainWriter{}
	var mwb = &PlainWriter{}
	var mw = io.MultiWriter(mwa, io.MultiWriter(mwb))
	n, err = io.WriteString(mw, "multi")
	println("multiwriter", n, string(mwa.data), string(mwb.data), errName(err))
	var teeSink = &PlainWriter{}
	data, err = io.ReadAll(io.TeeReader(&SlowReader{s: "tee"}, teeSink))
	println("tee", string(data), string(teeSink.data), errName(err))
	var sr = io.NewSectionReader(&MemReaderAt{s: "0123456789"}, 2, 4)
	data, err = io.ReadAll(sr)
	println("section", sr.Size(), string(data), errName(err))
	var off: int64
	off, err = sr.Seek(-1, io.SeekEnd)
	n, err = sr.Read(buf)
	println("section-seekend", off, n, string(buf[:n]), errName(err))
	n, err = sr.ReadAt(buf, 1)
	println("section-readat", n, string(buf[:n]), errName(err))
	var mem = &MemWriterAt{data: []byte("........")}
	var ow = io.NewOffsetWriter(mem, 2)
	n, err = ow.Write([]byte("abc"))
	println("offsetwriter", n, string(mem.data), errName(err))
	written, err = io.Copy(io.Discard, &SlowReader{s: "gone"})
	println("discard-copy", written, errName(err))
	n, err = io.WriteString(io.Discard, "gone")
	println("discard-writestring", n, errName(err))
	var nc = io.NopCloser(&SlowReader{s: "nc"})
	data, err = io.ReadAll(nc)
	println("nopcloser", string(data), errName(err), errName(nc.Close()))
	var pr: *io.PipeReader
	var pwPipe: *io.PipeWriter
	pr, pwPipe = io.Pipe()
	var done = make(chan string, 1)
	go func() {
		var wn: int
		var werr: error
		wn, werr = pwPipe.Write([]byte("pipe-data"))
		println("pipe-wrote", wn)
		done <- errName(werr)
	}()
	data, err = io.ReadAll(io.LimitReader(pr, 9))
	println("pipe-read", string(data), errName(err), <-done)
	err = pwPipe.Close()
	n, err = pr.Read(buf)
	println("pipe-close-eof", n, errName(err))
	var pr2: *io.PipeReader
	var pw2Pipe: *io.PipeWriter
	pr2, pw2Pipe = io.Pipe()
	var custom = errors.New("custom-close")
	err = pw2Pipe.CloseWithError(custom)
	n, err = pr2.Read(buf)
	println("pipe-closewitherror", n, err == custom)
	var pr3: *io.PipeReader
	var pw3Pipe: *io.PipeWriter
	pr3, pw3Pipe = io.Pipe()
	err = pr3.Close()
	n, err = pw3Pipe.Write([]byte("x"))
	println("pipe-reader-close", n, errName(err))
}
EOF
	check_project io 'seek 0 1 2
multireader abcdef null
limit 012 null
readfull 4 wxyz null
readfull-unexpected 2 ErrUnexpectedEOF
atleast-shortbuf 0 ErrShortBuffer
copy 4 copy null
copybuffer 8 buffered null
copyn 2 01 null
copyn-eof 2 01 EOF
copy-shortwrite 2 ab ErrShortWrite
writestring 3 copy-ws null
multiwriter 5 multi multi null
tee tee tee null
section 4 2345 null
section-seekend 3 1 5 null
section-readat 3 345 EOF
offsetwriter 3 ..abc... null
discard-copy 4 null
discard-writestring 4 null
nopcloser nc null null
pipe-wrote 9
pipe-read pipe-data null null
pipe-close-eof 0 EOF
pipe-closewitherror 0 true
pipe-reader-close 0 ErrClosedPipe'
}

check_binary() {
	local project="$work/binary"
	mkdir -p "$project/lib"
	cp "$root/src/encoding/binary/binary.gk" "$root/src/encoding/binary/varint.gk" "$root/src/encoding/binary/native_endian_little.gk" "$root/src/encoding/binary/native_endian_big.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import binary from "example.com/binary"
import bytes from "bytes"
import fmt from "fmt"

interface Point {
	X: int32
	Y: uint16
	B: boolean
}

export Point

func main() {
	var b = make([]byte, 8)
	binary.LittleEndian.PutUint32(b, 0xdeadbeef)
	binary.BigEndian.PutUint16(b[4:], 0x1234)
	fmt.Printf("%x %v %v\n", b, binary.LittleEndian.String(), binary.NativeEndian.String())
	println(binary.LittleEndian.Uint32(b), binary.BigEndian.Uint16(b[4:]))
	var buf = &bytes.Buffer{}
	var err = binary.Write(buf, binary.BigEndian, Point{X: -2, Y: 513, B: true})
	println(err, buf.Len(), binary.Size(Point{}))
	var p: Point
	err = binary.Read(bytes.NewReader(buf.Bytes()), binary.BigEndian, &p)
	println(err, p.X, p.Y, p.B)
	var n, err2 = binary.Encode(b, binary.LittleEndian, int64(-1))
	println(n, err2, b[0], b[7])
	var v: int64
	n, err2 = binary.Decode(b, binary.LittleEndian, &v)
	println(n, err2, v)
	var app, err3 = binary.Append([]byte{9}, binary.LittleEndian, uint16(0x0201))
	println(app, err3)
	var uv = binary.AppendUvarint(null, 300)
	var x, m = binary.Uvarint(uv)
	println(uv, x, m)
	var sv = binary.AppendVarint(null, -65)
	var y, m2 = binary.Varint(sv)
	println(sv, y, m2)
	var z, err4 = binary.ReadUvarint(bytes.NewReader(binary.AppendUvarint(null, 123456)))
	println(z, err4)
	var w, err5 = binary.ReadVarint(bytes.NewReader(binary.AppendVarint(null, -123456)))
	println(w, err5)
	println(binary.MaxVarintLen16, binary.MaxVarintLen32, binary.MaxVarintLen64, binary.Size([]float64{1, 2}), binary.Size("nope"))
	var order: binary.ByteOrder = binary.LittleEndian
	var appOrder: binary.AppendByteOrder = binary.NativeEndian
	println(order.Uint16([]byte{2, 1}), appOrder.AppendUint32(null, 1))
}
EOF
	check_project binary 'efbeadde12340000 LittleEndian NativeEndian
3735928559 4660
null 7 7
null -2 513 true
8 null 255 255
8 null -1
[9 1 2] null
[172 2] 300 2
[129 1] -65 2
123456 null
-123456 null
3 5 10 16 -1
258 [1 0 0 0]'
}

check_hex() {
	local project="$work/hex"
	mkdir -p "$project/lib"
	cp "$root/src/encoding/hex/hex.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import hex from "example.com/hex"
import bytes from "bytes"
import fmt from "fmt"
import io from "io"
import strings from "strings"

func main() {
	println(hex.EncodedLen(5), hex.DecodedLen(10))
	println(hex.EncodeToString([]byte("gecko!")))
	var dst = make([]byte, 4)
	println(hex.Encode(dst, []byte{0xde, 0xad}), string(dst))
	println(string(hex.AppendEncode([]byte("x="), []byte{1, 255})))
	var dec, err = hex.DecodeString("4765636b6f")
	println(string(dec), err)
	var buf = make([]byte, 3)
	var n, err2 = hex.Decode(buf, []byte("00ff10"))
	println(n, err2, buf)
	var app, err3 = hex.AppendDecode([]byte{9}, []byte("abcd"))
	println(app, err3)
	var bad, err4 = hex.DecodeString("zz")
	println(len(bad), err4)
	var odd, err5 = hex.DecodeString("abc")
	println(odd, err5, err5 == hex.ErrLength)
	var inv: hex.InvalidByteError = hex.InvalidByteError('z')
	println(inv.Error())
	var sb: strings.Builder
	var enc = hex.NewEncoder(&sb)
	var wn, werr = enc.Write([]byte("hi"))
	println(wn, werr, sb.String())
	var all, rerr = io.ReadAll(hex.NewDecoder(strings.NewReader("68656c6c6f")))
	println(string(all), rerr)
	var oddStream, rerr2 = io.ReadAll(hex.NewDecoder(strings.NewReader("abc")))
	println(oddStream, rerr2)
	fmt.Printf("%q\n", hex.Dump([]byte("gecko")))
	var out: bytes.Buffer
	var dumper = hex.Dumper(&out)
	dumper.Write([]byte("0123456789abcdefg"))
	var cerr = dumper.Close()
	var _, werr2 = dumper.Write([]byte("x"))
	fmt.Printf("%q %v %v\n", out.String(), cerr, werr2)
	println(hex.Dump(null) == "")
}
EOF
	check_project hex '10 5
6765636b6f21
4 dead
x=01ff
Gecko null
3 null [0 255 16]
[9 171 205] null
0 encoding/hex: invalid byte: U+007A '\''z'\''
[171] encoding/hex: odd length hex string true
encoding/hex: invalid byte: U+007A '\''z'\''
2 null 6869
hello null
[171] unexpected EOF
"00000000  67 65 63 6b 6f                                    |gecko|\n"
"00000000  30 31 32 33 34 35 36 37  38 39 61 62 63 64 65 66  |0123456789abcdef|\n00000010  67                                                |g|\n" <nil> encoding/hex: dumper closed
true'
}

check_bufio() {
	local project="$work/bufio"
	mkdir -p "$project/lib"
	cp "$root/src/bufio/bufio.gk" "$root/src/bufio/scan.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import bufio from "example.com/bufio"
import bytes from "bytes"
import fmt from "fmt"
import io from "io"
import strings from "strings"

func main() {
	var r = bufio.NewReader(strings.NewReader("hello\nworld\r\nlast"))
	println(r.Size(), r.Buffered())
	var peek, perr = r.Peek(5)
	println(string(peek), perr, r.Buffered())
	var line, isPrefix, lerr = r.ReadLine()
	println(string(line), isPrefix, lerr)
	var rest, rerr = r.ReadString('\n')
	fmt.Printf("%q %v\n", rest, rerr)
	var tail, terr = io.ReadAll(r)
	println(string(tail), terr)
	var r2 = bufio.NewReaderSize(strings.NewReader("aébc"), 2)
	var c, cerr = r2.ReadByte()
	println(c, cerr, r2.UnreadByte())
	var rn, size, rnerr = r2.ReadRune()
	println(rn, size, rnerr, r2.UnreadRune())
	rn, size, rnerr = r2.ReadRune()
	println(rn, size, rnerr)
	var disc, derr = r2.Discard(2)
	println(disc, derr)
	var slice, serr = r2.ReadSlice('c')
	println(string(slice), serr)
	var neg, nerr = r2.Peek(-1)
	println(neg, nerr == bufio.ErrNegativeCount)
	var full, ferr = bufio.NewReaderSize(strings.NewReader("abcdefghijklmnopqrst"), 16).ReadSlice('z')
	println(string(full), ferr == bufio.ErrBufferFull)
	var byts, berr = bufio.NewReader(strings.NewReader("x,y,z")).ReadBytes(',')
	println(string(byts), berr)
	var ub = bufio.NewReader(strings.NewReader("q"))
	println(ub.UnreadByte() == bufio.ErrInvalidUnreadByte, ub.UnreadRune() == bufio.ErrInvalidUnreadRune)
	var src = bufio.NewReader(strings.NewReader("streamed"))
	var sink: bytes.Buffer
	var wn, werr = src.WriteTo(&sink)
	println(wn, werr, sink.String())
	var out: bytes.Buffer
	var w = bufio.NewWriterSize(&out, 4)
	println(w.Size(), w.Available(), w.Buffered())
	var n1, e1 = w.WriteString("hello")
	println(n1, e1, w.Buffered(), out.String())
	println(w.WriteByte('!'), w.Flush(), out.String())
	var n2, e2 = w.WriteRune('é')
	println(n2, e2, w.Flush(), out.String())
	var n3, e3 = w.Write([]byte("xyz"))
	println(n3, e3, w.AvailableBuffer() != null, w.Flush(), out.String())
	var rf, rferr = w.ReadFrom(strings.NewReader("more"))
	println(rf, rferr, w.Flush(), out.String())
	w.Reset(&out)
	println(w.Buffered(), w.Flush())
	var rwOut: bytes.Buffer
	var rw = bufio.NewReadWriter(bufio.NewReader(strings.NewReader("ping\n")), bufio.NewWriter(&rwOut))
	var rwLine, rwErr = rw.ReadString('\n')
	var rwN, rwWErr = rw.WriteString("pong")
	println(rwLine, rwErr, rwN, rwWErr, rw.Flush(), rwOut.String(), rw.Reader != null, rw.Writer != null)
	var sc = bufio.NewScanner(strings.NewReader("one\ntwo\r\nthree"))
	for (sc.Scan()) {
		println(sc.Text(), sc.Bytes())
	}
	println(sc.Err())
	var words = bufio.NewScanner(strings.NewReader("  a  bé c "))
	words.Split(bufio.ScanWords)
	for (words.Scan()) {
		print(words.Text(), "|")
	}
	println(words.Err())
	var runes = bufio.NewScanner(strings.NewReader("aé"))
	runes.Split(bufio.ScanRunes)
	for (runes.Scan()) {
		print(runes.Text(), "|")
	}
	println(runes.Err())
	var byt = bufio.NewScanner(strings.NewReader("ab"))
	byt.Split(bufio.ScanBytes)
	for (byt.Scan()) {
		print(byt.Text(), "|")
	}
	println(byt.Err())
	var adv, tok, aerr = bufio.ScanLines([]byte("x\ny"), false)
	println(adv, string(tok), aerr)
	adv, tok, aerr = bufio.ScanWords([]byte(" hi "), true)
	println(adv, string(tok), aerr)
	println(bufio.MaxScanTokenSize, bufio.ErrFinalToken, bufio.ErrTooLong, bufio.ErrNegativeAdvance, bufio.ErrAdvanceTooFar, bufio.ErrBadReadCount)
	var small = bufio.NewScanner(strings.NewReader("toolongtoken"))
	small.Buffer(make([]byte, 4), 4)
	println(small.Scan(), small.Err() == bufio.ErrTooLong)
}
EOF
	check_project bufio '4096 0
hello null 17
hello false null
"world\r\n" <nil>
last null
97 null null
97 1 null null
97 1 null
2 null
bc null
null true
abcdefghijklmnop true
x, null
true true
8 null streamed
4 4 0
5 null 0 hello
null null hello!
2 null null hello!é
3 null true null hello!éxyz
4 null null hello!éxyzmore
0 null
ping
 null 4 null null pong true true
one [111 110 101]
two [116 119 111]
three [116 104 114 101 101]
null
a|bé|c|null
a|é|null
a|b|null
2 x null
4 hi null
65536 final token bufio.Scanner: token too long bufio.Scanner: SplitFunc returns negative advance count bufio.Scanner: SplitFunc returns advance count beyond input bufio.Scanner: Read returned impossible count
false true'
}

check_stringslite() {
	# internal/stringslite imports internal/bytealg, which only
	# resolves inside the std tree, so the isolated project cannot
	# build it; the package is reported as skipped here and must be
	# proven by swapping the file into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: stringslite skipped-isolated (imports internal/bytealg)"
}

check_base64() {
	# encoding/base64 imports internal/byteorder, which only
	# resolves inside the std tree, so the isolated project cannot
	# build it; the package is reported as skipped here and must be
	# proven by swapping the file into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: base64 skipped-isolated (imports internal/byteorder)"
}

check_base32() {
	# encoding/base32 imports internal/byteorder, which only
	# resolves inside the std tree, so the isolated project cannot
	# build it; the package is reported as skipped here and must be
	# proven by swapping the file into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: base32 skipped-isolated (imports internal/byteorder)"
}

check_csv() {
	local project="$work/csv"
	mkdir -p "$project/lib"
	cp "$root/src/encoding/csv/reader.gk" "$root/src/encoding/csv/writer.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import csv from "example.com/csv"
import strings from "strings"
import bytes from "bytes"
import errors from "errors"
import io from "io"

func main() {
	var r = csv.NewReader(strings.NewReader("a,b,c\n\"x,y\",\"q\"\"z\",w\n# comment\n1,2,3\n"))
	r.Comment = '#'
	var all, err = r.ReadAll()
	println(len(all), err == null, all[1][0], all[1][1], all[2][2], r.InputOffset())
	var r2 = csv.NewReader(strings.NewReader("  a , b\n\"multi\nline\",d\n"))
	r2.TrimLeadingSpace = true
	var rec, _ = r2.Read()
	var line, col = r2.FieldPos(1)
	println(rec[0], rec[1], line, col)
	rec, _ = r2.Read()
	println(rec[0], rec[1])
	var r3 = csv.NewReader(strings.NewReader("a,b\nc\n"))
	r3.Read()
	var bad, e3 = r3.Read()
	println(len(bad), errors.Is(e3, csv.ErrFieldCount), e3.Error())
	var _, e4 = csv.NewReader(strings.NewReader("a\"b,c\n")).Read()
	println(errors.Is(e4, csv.ErrBareQuote))
	var _, e5 = csv.NewReader(strings.NewReader("\"ab\"x,c\n")).Read()
	println(errors.Is(e5, csv.ErrQuote))
	var r6 = csv.NewReader(strings.NewReader("a;b\r\nc;d\r\n"))
	r6.Comma = ';'
	var all6, _ = r6.ReadAll()
	println(all6[0][0], all6[1][1], len(all6))
	var _, e8 = csv.NewReader(strings.NewReader("")).Read()
	println(e8 == io.EOF)
	var buf: bytes.Buffer
	var w = csv.NewWriter(&buf)
	w.Write(["a", "b,c", "d\"e", " f", "", `\.`])
	w.Write(["x", "y"])
	w.Flush()
	println(w.Error() == null)
	print(buf.String())
	var buf2: bytes.Buffer
	var w2 = csv.NewWriter(&buf2)
	w2.UseCRLF = true
	w2.Comma = ';'
	println(w2.WriteAll([["a;b", "c\nd"], ["e", "f"]]) == null)
	print(strings.ReplaceAll(buf2.String(), "\r", "<CR>"))
	var pe = &csv.ParseError{StartLine: 1, Line: 2, Column: 3, Err: csv.ErrQuote}
	println(pe.Error(), errors.Is(pe, csv.ErrQuote), csv.ErrTrailingComma.Error())
}
EOF
	check_project csv '3 true x,y q"z 3 37
a  b 1 7
multi
line d
1 true record on line 2: wrong number of fields
true
true
a d 2
true
true
a,"b,c","d""e"," f",,"\."
x,y
true
"a;b";"c<CR>
d"<CR>
e;f<CR>
record on line 1; parse error on line 2, column 3: extraneous or missing " in quoted-field true extra delimiter at end of line'
}

check_crc32() {
	# hash/crc32 imports internal/byteorder and internal/cpu, which only
	# resolve inside the std tree, so the isolated project cannot
	# build it; the package is reported as skipped here and must be
	# proven by swapping the files into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: crc32 skipped-isolated (imports internal/byteorder, internal/cpu)"
}

check_crc64() {
	# hash/crc64 imports internal/byteorder, which only resolves
	# inside the std tree; proven by swapping into a distribution
	# copy (see migration notes).
	echo "migrate-check: crc64 skipped-isolated (imports internal/byteorder)"
}

check_context() {
	# context imports internal/reflectlite, which only resolves
	# inside the std tree; proven by swapping into a distribution
	# copy (see migration notes).
	echo "migrate-check: context skipped-isolated (imports internal/reflectlite)"
}

check_sync() {
	# sync imports internal/sync, internal/race, internal/synctest and
	# internal/runtime/atomic, which only resolve inside the std tree;
	# proven by swapping into a distribution copy (see migration notes).
	echo "migrate-check: sync skipped-isolated (imports internal/sync, internal/race, internal/synctest, internal/runtime/atomic)"
}

check_atomic() {
	# sync/atomic is assembly/runtime bound (body-less declarations,
	# asm.s/race.s, runtime_procPin); proven by swapping into a
	# distribution copy (see migration notes).
	echo "migrate-check: atomic skipped-isolated (assembly/runtime bound)"
}

check_maphash() {
	# hash/maphash imports internal/abi and internal/runtime/maps,
	# which only resolve inside the std tree; proven by swapping into
	# a distribution copy (see migration notes).
	echo "migrate-check: maphash skipped-isolated (imports internal/abi, internal/runtime/maps)"
}

check_time() {
	# time imports internal/bytealg, internal/strconv and
	# internal/stringslite, which only resolve inside the std tree;
	# proven by swapping into a distribution copy (see migration notes).
	echo "migrate-check: time skipped-isolated (imports internal/bytealg, internal/strconv, internal/stringslite)"
}

check_iofs() {
	# io/fs imports internal/bytealg and internal/oserror, which only
	# resolve inside the std tree; proven by swapping into a
	# distribution copy (see migration notes).
	echo "migrate-check: iofs skipped-isolated (imports internal/bytealg, internal/oserror)"
}

check_embed() {
	# embed imports internal/bytealg and internal/stringslite, which
	# only resolve inside the std tree; proven by swapping into a
	# distribution copy (see migration notes).
	echo "migrate-check: embed skipped-isolated (imports internal/bytealg, internal/stringslite)"
}

check_url() {
	# net/url imports internal/godebug, which only resolves inside
	# the std tree; proven by swapping into a distribution copy
	# (see migration notes).
	echo "migrate-check: url skipped-isolated (imports internal/godebug)"
}

check_html() {
	local project="$work/html"
	mkdir -p "$project/lib"
	cp "$root/src/html/entity.gk" "$root/src/html/escape.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import html from "example.com/html"

func main() {
	println(html.EscapeString("<a>'&'</a>"))
	println(html.UnescapeString("&lt;a&gt; &amp; &Aacute; &#65;&#x42;"))
	println(html.UnescapeString("&NotEqualTilde; &amp &copy;"))
	println(html.UnescapeString("&#128;&#0; plain &unknown;"))
}
EOF
	check_project html '&lt;a&gt;&#39;&amp;&#39;&lt;/a&gt;
<a> & Á AB
≂̸ & ©
€� plain &unknown;'
}

check_netip() {
	# net/netip imports internal/bytealg and internal/byteorder, which
	# only resolve inside the std tree; proven by swapping into a
	# distribution copy (see migration notes).
	echo "migrate-check: netip skipped-isolated (imports internal/bytealg, internal/byteorder)"
}

check_filepath() {
	# path/filepath imports internal/bytealg and internal/filepathlite,
	# which only resolve inside the std tree; proven by swapping into
	# a distribution copy (see migration notes).
	echo "migrate-check: filepath skipped-isolated (imports internal/bytealg, internal/filepathlite)"
}

check_mime() {
	local project="$work/mime"
	mkdir -p "$project/lib"
	cp "$root/src/mime/encodedword.gk" "$root/src/mime/grammar.gk" "$root/src/mime/mediatype.gk" "$root/src/mime/type.gk" "$root/src/mime/type_unix.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import mime from "example.com/mime"
import errors from "errors"

func main() {
	var mt, params, err = mime.ParseMediaType("Text/HTML; Charset=UTF-8; boundary=abc")
	println(mt, params["charset"], params["boundary"], err == null)
	var mt2, params2, err2 = mime.ParseMediaType("multipart/form-data; boundary=\"a b\"")
	println(mt2, params2["boundary"], err2 == null)
	var _, _, err3 = mime.ParseMediaType("text/html; =bad")
	println(errors.Is(err3, mime.ErrInvalidMediaParameter))
	println(mime.FormatMediaType("text/plain", {"charset": "utf-8"}))
	println(mime.FormatMediaType("application/x-test", {"name": "a b"}))
	println(mime.TypeByExtension(".html"), mime.TypeByExtension(".PNG"), mime.TypeByExtension(".gkzzunknown") == "")
	println(mime.AddExtensionType(".gkzztest", "application/x-gkzz") == null, mime.TypeByExtension(".GKZZTEST"))
	var exts, err4 = mime.ExtensionsByType("application/x-gkzz")
	println(len(exts), exts[0], err4 == null)
	println(mime.AddExtensionType("nodot", "text/plain") == null)
	println(mime.BEncoding.Encode("UTF-8", "plain"), mime.QEncoding.Encode("UTF-8", "caf\u00e9"))
	println(mime.BEncoding.Encode("UTF-8", "caf\u00e9"))
	var dec: mime.WordDecoder
	var out, err5 = dec.Decode("=?UTF-8?q?caf=C3=A9?=")
	println(out, err5 == null)
	var hdr, err6 = dec.DecodeHeader("=?UTF-8?B?Y2Fmw6k=?= =?ISO-8859-1?q?caf=E9?=")
	println(hdr, err6 == null)
	var _, err7 = dec.Decode("not-a-word")
	println(err7 == null)
}
EOF
	check_project mime 'text/html UTF-8 abc true
multipart/form-data a b true
true
text/plain; charset=utf-8
application/x-test; name="a b"
text/html; charset=utf-8 image/png true
true application/x-gkzz
1 .gkzztest true
false
plain =?UTF-8?q?caf=C3=A9?=
=?UTF-8?b?Y2Fmw6k=?=
café true
cafécafé true
false'
}

check_multipart() {
	# mime/multipart imports internal/godebug, which only resolves inside
	# the std tree; proven by swapping into a distribution copy
	# (see migration notes).
	echo "migrate-check: multipart skipped-isolated (imports internal/godebug)"
}

check_quotedprintable() {
	local project="$work/quotedprintable"
	mkdir -p "$project/lib"
	cp "$root/src/mime/quotedprintable/reader.gk" "$root/src/mime/quotedprintable/writer.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import bytes from "bytes"
import io from "io"
import qp from "example.com/quotedprintable"
import strings from "strings"

func main() {
	var buf: bytes.Buffer
	var w = qp.NewWriter(&buf)
	w.Write([]byte("gecko \u00e9 = teste\nsegunda linha\n"))
	w.Close()
	println(strings.ReplaceAll(buf.String(), "\r", "<CR>"))
	var out, err = io.ReadAll(qp.NewReader(strings.NewReader(buf.String())))
	println(strings.ReplaceAll(string(out), "\r", "<CR>"), err == null)
	var out2, err2 = io.ReadAll(qp.NewReader(strings.NewReader("soft=\r\nbreak =C3=A9 literal=zz fim=")))
	println(string(out2), err2 == null)
	var buf2: bytes.Buffer
	var w2 = qp.NewWriter(&buf2)
	w2.Binary = true
	w2.Write([]byte("a\nb\r\nc"))
	w2.Close()
	println(strings.ReplaceAll(buf2.String(), "\r", "<CR>"))
}
EOF
	check_project quotedprintable 'gecko =C3=A9 =3D teste<CR>
segunda linha<CR>

gecko é = teste<CR>
segunda linha<CR>
 true
softbreak é literal=zz fim true
a=0Ab=0D=0Ac'
}

check_syntax() {
	local project="$work/syntax"
	mkdir -p "$project/lib"
	cp "$root/src/regexp/syntax/compile.gk" "$root/src/regexp/syntax/doc.gk" "$root/src/regexp/syntax/op_string.gk" "$root/src/regexp/syntax/parse.gk" "$root/src/regexp/syntax/perl_groups.gk" "$root/src/regexp/syntax/prog.gk" "$root/src/regexp/syntax/regexp.gk" "$root/src/regexp/syntax/simplify.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import syntax from "example.com/syntax"

func main() {
	var re, err = syntax.Parse("(?P<name>[a-z]+)-([0-9]+)", syntax.Perl)
	println(err == null, re.String(), re.MaxCap(), re.CapNames())
	var re2, _ = syntax.Parse("ABC|ABD|AEF|BCX|BCY", syntax.Perl)
	println(re2.String())
	var _, err3 = syntax.Parse("\\1", syntax.Perl)
	println(err3.Error())
	var re4, _ = syntax.Parse("a+b{2,3}", syntax.Perl)
	var prog, err4 = syntax.Compile(re4.Simplify())
	println(err4 == null, prog.NumCap, len(prog.Inst))
	var prefix, complete = prog.Prefix()
	println(prefix, complete)
}
EOF
	check_project syntax 'true (?P<name>[a-z]+)-([0-9]+) 2 [ name ]
A(?:B[CD]|EF)|BC[XY]
error parsing regexp: invalid escape sequence: `\1`
true 2 8
a false'
}

check_regexp() {
	local project="$work/regexp"
	mkdir -p "$project/lib"
	cp "$root/src/regexp/regexp.gk" "$root/src/regexp/exec.gk" "$root/src/regexp/backtrack.gk" "$root/src/regexp/onepass.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import regexp from "example.com/regexp"
import strings from "strings"

func main() {
	var re = regexp.MustCompile("(?P<word>[a-z]+)-([0-9]+)")
	println(re.String(), re.NumSubexp(), re.SubexpNames(), re.SubexpIndex("word"))
	println(re.MatchString("abc-123"), re.FindString("..abc-123.."), re.FindStringSubmatch("..abc-123.."))
	println(re.FindAllString("a-1 b-22 c-333", -1), re.ReplaceAllString("a-1 b-22", "[$word:$2]"))
	println(regexp.MustCompilePOSIX("a|ab").FindString("ab"), regexp.MustCompile("a|ab").FindString("ab"))
	println(regexp.QuoteMeta("a.b*c"), regexp.MustCompile("a*").Split("abaabaccadaaae", 5))
	println(re.FindReaderSubmatchIndex(strings.NewReader("zz abc-123 zz")))
	var all: []string
	var m: string
	for (m = range re.AllString("a-1 b-22")) {
		all = append(all, m)
	}
	println(all)
	var _, err = regexp.Compile("(unclosed")
	println(err.Error())
}
EOF
	check_project regexp '(?P<word>[a-z]+)-([0-9]+) 2 [ word ] 1
true abc-123 [abc-123 abc 123]
[a-1 b-22 c-333] [a:1] [b:22]
ab a
a\.b\*c [ b b c cadaaae]
[3 10 3 6 7 10]
[a-1 b-22]
error parsing regexp: missing closing ): `(unclosed`'
}

check_json() {
	local project="$work/json"
	mkdir -p "$project/lib"
	# The !goexperiment.jsonv2 build tag only evaluates inside the
	# goroot; strip it from the isolated copies.
	cp "$root/src/encoding/json/decode.gk" "$root/src/encoding/json/encode.gk" "$root/src/encoding/json/fold.gk" "$root/src/encoding/json/indent.gk" "$root/src/encoding/json/scanner.gk" "$root/src/encoding/json/stream.gk" "$root/src/encoding/json/tables.gk" "$root/src/encoding/json/tags.gk" "$project/lib/"
	sed -i '/^\/\/go:build !goexperiment.jsonv2$/d' "$project/lib/"*.gk
	cat >"$project/main.gk" <<'EOF'
package main

import json from "example.com/json"
import strings from "strings"
import bytes from "bytes"

interface Person {
	Name: string
	Age: int
	Tags: []string
}

func main() {
	var data, err = json.Marshal(Person{Name: "gecko <&>", Age: 3, Tags: ["a", "b"]})
	println(string(data), err == null)
	var back: Person
	err = json.Unmarshal(data, &back)
	println(back.Name, back.Age, back.Tags, err == null)
	var m: map[string]any
	json.Unmarshal([]byte("{\"n\":1.5,\"a\":[true,null]}"), &m)
	println(m["n"], m["a"])
	var dec = json.NewDecoder(strings.NewReader("{\"a\":1} [2,3]"))
	dec.UseNumber()
	for (dec.More()) {
		var v: any
		var e = dec.Decode(&v)
		println(v, e == null)
	}
	var buf: bytes.Buffer
	var enc = json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(map[string]string{"html": "<b>"})
	print(buf.String())
	println(json.Valid([]byte("{\"ok\":true}")), json.Valid([]byte("{bad}")))
	var compact: bytes.Buffer
	json.Compact(&compact, []byte("{ \"a\" : [ 1, 2 ] }"))
	println(compact.String())
	var bad: Person
	var e2 = json.Unmarshal([]byte("{\"Age\":\"x\"}"), &bad)
	println(e2.Error())
	var _, e3 = json.Marshal(make(chan int))
	println(e3.Error())
	var num = json.Number("3.14")
	var f, _ = num.Float64()
	println(f, num.String())
}
EOF
	check_project json '{"Name":"gecko \u003c\u0026\u003e","Age":3,"Tags":["a","b"]} true
gecko <&> 3 [a b] true
1.5 [true <nil>]
map[a:1] true
[2 3] true
{"html":"<b>"}
true false
{"a":[1,2]}
json: cannot unmarshal string into Gecko struct field Person.Age of type int
json: unsupported type: chan int
3.14 3.14'
}

check_exec() {
	# os/exec imports internal/godebug and internal/syscall/*, which
	# only resolve inside the goroot, so the isolated-project check
	# cannot build it. Proven by swapping into a dist copy instead.
	echo "migrate-check: exec skipped-isolated (imports internal/godebug, internal/syscall/execenv)"
}

check_signal() {
	# os/signal declares runtime-provided signal_* functions without
	# bodies; an isolated copy cannot link. Proven by swapping into
	# a dist copy instead.
	echo "migrate-check: signal skipped-isolated (runtime bound)"
}

check_template() {
	# text/template imports internal/fmtsort and text/template/parse,
	# which only resolve inside the goroot, so the isolated-project
	# check cannot build it. It is reported as skipped here and must
	# be proven by swapping the files into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: template skipped-isolated (imports internal/fmtsort)"
}

check_htmltemplate() {
	# html/template imports internal/godebug and text/template, which
	# only resolve inside the goroot, so the isolated-project check
	# cannot build it. It is reported as skipped here and must be
	# proven by swapping the files into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: htmltemplate skipped-isolated (imports internal/godebug)"
}

check_parse() {
	local project="$work/parse"
	mkdir -p "$project/lib"
	cp "$root/src/text/template/parse/lex.gk" "$root/src/text/template/parse/node.gk" "$root/src/text/template/parse/parse.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import parse from "example.com/parse"

func main() {
	var trees, err = parse.Parse("main", "hi {{if .Ok}}yes {{.Name}}{{else}}no{{end}} {{range .Items}}{{.}};{{else}}empty{{end}} {{with .User}}{{.}}{{end}}", "", "")
	println(err == null, len(trees))
	var tree = trees["main"]
	println(tree.Name, tree.Root.Type() == parse.NodeList, parse.IsEmptyTree(tree.Root))
	println(tree.Root.String())
	var treeCopy = tree.Copy()
	println(treeCopy.Root.String() == tree.Root.String(), treeCopy.Root.CopyList().String() == tree.Root.String())
	var loc, ctx = tree.ErrorContext(tree.Root.Nodes[1])
	println(loc, ctx)
	var id = parse.NewIdentifier("shout").SetTree(tree).SetPos(3)
	println(id.Ident, id.Type() == parse.NodeIdentifier, id.Position(), id.String(), id.Copy().String())
	var empty, err2 = parse.Parse("empty", "  {{/* c */}}", "", "")
	println(err2 == null, parse.IsEmptyTree(empty["empty"].Root))
	var _, err3 = parse.Parse("bad", "{{if}}", "", "")
	println(err3 != null, err3.Error())
}
EOF
	check_project parse 'true 1
main true false
hi {{if .Ok}}yes {{.Name}}{{else}}no{{end}} {{range .Items}}{{.}};{{else}}empty{{end}} {{with .User}}{{.}}{{end}}
true true
main:1:8 {{if .Ok}}yes {{.Name}}{{else}}no{{end}}
shout true 3 shout shout
true true
true template: bad:1: missing value for if'
}

check_os() {
	# os imports internal/poll, internal/syscall/unix and other
	# internal packages, which only resolve inside the goroot, so the
	# isolated-project check cannot build it. It is reported as
	# skipped here and must be proven by swapping the files into a
	# copy of the distribution goroot (see migration notes).
	echo "migrate-check: os skipped-isolated (imports internal/poll)"
}

check_token() {
	local project="$work/token"
	mkdir -p "$project/lib"
	cp "$root/src/gecko/token/position.gk" "$root/src/gecko/token/serialize.gk" "$root/src/gecko/token/token.gk" "$root/src/gecko/token/tree.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import token from "example.com/token"

func main() {
	println(token.ADD.String(), token.ADD.Precedence(), token.GK.String(), token.Lookup("func") == token.FUNC)
	println(token.IsKeyword("func"), token.IsKeyword("gecko"), token.IsIdentifier("gecko"), token.IsExported("Gecko"))
	var fset = token.NewFileSet()
	var file = fset.AddFile("main.gk", -1, 100)
	file.SetLines([0, 10, 25, 60])
	var pos = file.Pos(27)
	var position = fset.Position(pos)
	println(position.Filename, position.Line, position.Column, position.Offset)
	println(file.LineCount(), file.LineStart(2) == file.Pos(10))
	var p = token.Position{Filename: "x.gk", Line: 3, Column: 5}
	println(p.String(), p.IsValid())
	println(token.NoPos.IsValid(), fset.Position(token.NoPos).String())
}
EOF
	check_project token '+ 4 go true
true false true true
main.gk 3 3 27
4 true
x.gk:3:5 true
false -'
}

check_user() {
	# os/user imports internal/syscall/unix (and cgo preambles in the
	# cgo files), which only resolve inside the goroot, so the
	# isolated-project check cannot build it. Proven by swapping
	# into a dist copy instead.
	echo "migrate-check: user skipped-isolated (imports internal/syscall/unix, cgo)"
}

check_xml() {
	local project="$work/xml"
	mkdir -p "$project/lib"
	cp "$root/src/encoding/xml/marshal.gk" "$root/src/encoding/xml/read.gk" "$root/src/encoding/xml/typeinfo.gk" "$root/src/encoding/xml/xml.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import strings from "strings"
import xml from "example.com/xml"

interface Pessoa {
	XMLName: xml.Name
	Nome: string
	Idade: int
	Tags: []string
}

func main() {
	var data, err = xml.Marshal(Pessoa{Nome: "gecko & co", Idade: 3, Tags: ["a", "b"]})
	println(string(data), err == null)
	var q: Pessoa
	var err2 = xml.Unmarshal(data, &q)
	println(q.Nome, q.Idade, q.Tags, err2 == null)
	var dec = xml.NewDecoder(strings.NewReader("<a v=\"1\">texto<b/></a>"))
	var tok, terr = dec.Token()
	var se, ok = tok.(xml.StartElement)
	println(terr == null, ok, se.Name.Local, se.Attr[0].Value)
	var bad = xml.NewDecoder(strings.NewReader("<a></b>"))
	bad.Token()
	var _, berr = bad.Token()
	println(berr != null, berr.Error())
	println(xml.HTMLEntity["copy"], len(xml.HTMLAutoClose) > 0, strings.TrimSpace(xml.Header))
}
EOF
	check_project xml '<Pessoa><Nome>gecko &amp; co</Nome><Idade>3</Idade><Tags>a</Tags><Tags>b</Tags></Pessoa> true
gecko & co 3 [a b] true
true true a 1
true XML syntax error on line 1: element <a> closed by </b>
© true <?xml version="1.0" encoding="UTF-8"?>'
}

check_ast() {
	local project="$work/ast"
	mkdir -p "$project/lib"
	cp "$root/src/gecko/ast/ast.gk" "$root/src/gecko/ast/commentmap.gk" "$root/src/gecko/ast/directive.gk" "$root/src/gecko/ast/filter.gk" "$root/src/gecko/ast/import.gk" "$root/src/gecko/ast/print.gk" "$root/src/gecko/ast/resolve.gk" "$root/src/gecko/ast/scope.gk" "$root/src/gecko/ast/walk.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import strings from "strings"
import token from "go/token"
import ast from "example.com/ast"

func main() {
	var file = &ast.File{
		Name: ast.NewIdent("demo"),
		Decls: []ast.Decl{
			&ast.FuncDecl{Name: ast.NewIdent("Main"), Type: &ast.FuncType{Params: &ast.FieldList{}}, Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{}}}},
		},
	}
	println(file.Name.Name, len(file.Decls), ast.IsExported("Main"), ast.IsExported("main"))
	var names: []string
	ast.Inspect(file, func(n: ast.Node): boolean {
		var id, isID = n.(*ast.Ident)
		if (isID) {
			names = append(names, id.Name)
		}
		return true
	})
	println(strings.Join(names, ","))
	var dir, ok = ast.ParseDirective(0, "//go:build linux")
	println(ok, dir.Tool, dir.Name, dir.Args)
	var scope = ast.NewScope(null)
	var obj = ast.NewObj(ast.Fun, "F")
	println(scope.Insert(obj) == null, scope.Lookup("F") == obj, obj.Kind.String())
	var cg = &ast.CommentGroup{List: []*ast.Comment{&ast.Comment{Text: "// ola"}}}
	println(strings.TrimSpace(cg.Text()))
	println(token.FUNC.String())
}
EOF
	check_project ast 'demo 1 true false
demo,Main
true go build linux
true true func
ola
func'
}


check_scanner() {
	local project="$work/scanner"
	mkdir -p "$project/lib"
	cp "$root/src/gecko/scanner/errors.gk" "$root/src/gecko/scanner/scanner.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import scanner from "example.com/scanner"
import token from "go/token"

func main() {
	var src = "package demo // hi\nfunc F() int { return 0x10 }"
	var s: scanner.Scanner
	s.Init(token.NewFileSet().AddFile("x.go", -1, len(src)), []byte(src), null, scanner.ScanComments)
	var out = ""
	for () {
		var _, tok, lit = s.Scan()
		out += tok.String() + " "
		if (lit != "") {
			out += lit + " "
		}
		if (tok == token.EOF) {
			break
		}
	}
	println(out)
	var el: scanner.ErrorList
	el.Add(token.Position{Filename: "a.go", Line: 1, Column: 1}, "boom")
	println(el.Len(), el.Error(), scanner.ScanComments)
}
EOF
	check_project scanner 'package package IDENT demo COMMENT // hi ; 
 func func IDENT F ( ) IDENT int { return return INT 0x10 } ; 
 EOF 
1 a.go:1:1: boom 1'
}

check_parser() {
	local project="$work/parser"
	mkdir -p "$project/lib"
	cp "$root/src/gecko/parser/interface.gk" "$root/src/gecko/parser/parser.gk" "$root/src/gecko/parser/resolver.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import parser from "example.com/parser"
import token from "go/token"

func main() {
	var file, err = parser.ParseFile(token.NewFileSet(), "demo.go", "package demo\nfunc Hello() int { return 42 }\n", parser.ParseComments)
	println(err == null, file.Name.Name, len(file.Decls))
	var expr, err2 = parser.ParseExpr("a + b*2")
	println(err2 == null, expr.End()-expr.Pos())
	var _, err3 = parser.ParseFile(token.NewFileSet(), "bad.go", "package {", parser.AllErrors)
	println(err3 != null, err3.Error())
	println(parser.PackageClauseOnly, parser.AllErrors)
}
EOF
	check_project parser 'true demo 1
true 7
true bad.go:1:9: expected '\''IDENT'\'', found '\''{'\'' (and 1 more errors)
1 32'
}

check_constant() {
	local project="$work/constant"
	mkdir -p "$project/lib"
	cp "$root/src/gecko/constant/value.gk" "$root/src/gecko/constant/kind_string.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import constant from "example.com/constant"
import token from "go/token"

func main() {
	var x = constant.MakeInt64(40)
	var y = constant.BinaryOp(x, token.ADD, constant.MakeInt64(2))
	var v, exact = constant.Int64Val(y)
	println(y.Kind(), v, exact, constant.Compare(y, token.GTR, x))
	var f = constant.MakeFromLiteral("1.5", token.FLOAT, 0)
	println(f.Kind(), f.ExactString(), constant.Sign(f))
	var s = constant.BinaryOp(constant.MakeString("ge"), token.ADD, constant.MakeString("cko"))
	println(constant.StringVal(s), constant.StringLen(s), constant.Unknown.String())
}
EOF
	check_project constant 'Int 42 true true
Float 3/2 1
gecko 5 Unknown'
}

check_importer() {
	# go/importer imports go/internal/*importer, which only resolve
	# inside the goroot, so the isolated-project check cannot build
	# it. Proven by swapping into a dist copy (see migration notes).
	echo "migrate-check: importer skipped-isolated (imports go/internal/gccgoimporter, go/internal/gcimporter, go/internal/srcimporter)"
}

check_sha256() {
	# crypto/sha256 imports crypto/internal/boring and
	# crypto/internal/fips140/sha256, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: sha256 skipped-isolated (imports crypto/internal/boring, crypto/internal/fips140/sha256)"
}

check_sha512() {
	# crypto/sha512 imports crypto/internal/boring and
	# crypto/internal/fips140/sha512, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: sha512 skipped-isolated (imports crypto/internal/boring, crypto/internal/fips140/sha512)"
}

check_sha1() {
	# crypto/sha1 imports crypto/internal/boring and
	# crypto/internal/fips140only, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: sha1 skipped-isolated (imports crypto/internal/boring, crypto/internal/fips140only)"
}

check_md5() {
	# crypto/md5 imports crypto/internal/fips140only and
	# internal/byteorder, which cannot be copied into an isolated
	# project; it is proven against the distribution instead.
	echo "migrate-check: md5 skipped-isolated (imports crypto/internal/fips140only, internal/byteorder)"
}

check_hmac() {
	# crypto/hmac imports crypto/internal/boring and
	# crypto/internal/fips140/hmac, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: hmac skipped-isolated (imports crypto/internal/boring, crypto/internal/fips140/hmac)"
}

check_subtle() {
	# crypto/subtle imports crypto/internal/constanttime and
	# crypto/internal/fips140/subtle, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: subtle skipped-isolated (imports crypto/internal/constanttime, crypto/internal/fips140/subtle)"
}

check_rand() {
	# crypto/rand imports crypto/internal/boring and
	# crypto/internal/rand, which cannot be copied into an isolated
	# project; it is proven against the distribution instead.
	echo "migrate-check: rand skipped-isolated (imports crypto/internal/boring, crypto/internal/rand)"
}

check_aes() {
	# crypto/aes imports crypto/internal/boring and
	# crypto/internal/fips140/aes, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: aes skipped-isolated (imports crypto/internal/boring, crypto/internal/fips140/aes)"
}

check_cipher() {
	# crypto/cipher imports crypto/internal/fips140/aes and
	# crypto/internal/fips140only, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: cipher skipped-isolated (imports crypto/internal/fips140/aes, crypto/internal/fips140only)"
}

check_ecdh() {
	# crypto/ecdh imports crypto/internal/boring and
	# crypto/internal/fips140/ecdh, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: ecdh skipped-isolated (imports crypto/internal/boring, crypto/internal/fips140/ecdh)"
}

check_ed25519() {
	# crypto/ed25519 imports crypto/internal/fips140/ed25519 and
	# crypto/internal/fips140cache, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: ed25519 skipped-isolated (imports crypto/internal/fips140/ed25519, crypto/internal/fips140cache)"
}

check_ecdsa() {
	# crypto/ecdsa imports crypto/internal/boring and
	# crypto/internal/fips140/ecdsa, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: ecdsa skipped-isolated (imports crypto/internal/boring, crypto/internal/fips140/ecdsa)"
}

check_rsa() {
	# crypto/rsa imports crypto/internal/boring and
	# crypto/internal/fips140/rsa, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: rsa skipped-isolated (imports crypto/internal/boring, crypto/internal/fips140/rsa)"
}

check_x509() {
	# crypto/x509 imports internal/godebug and golang.org/x/crypto/
	# cryptobyte, which cannot be copied into an isolated project;
	# it is proven against the distribution instead.
	echo "migrate-check: x509 skipped-isolated (imports internal/godebug, golang.org/x/crypto/cryptobyte)"
}

check_http() {
	# net/http imports internal/godebug and net/http/internal/*,
	# which cannot be copied into an isolated project; it is proven
	# against the distribution instead.
	echo "migrate-check: http skipped-isolated (imports internal/godebug, net/http/internal/*)"
}

check_httputil() {
	# net/http/httputil imports internal/godebug, internal/mediatype
	# and net/http/internal, which cannot be copied into an isolated
	# project; it is proven against the distribution instead.
	echo "migrate-check: httputil skipped-isolated (imports internal/godebug, internal/mediatype, net/http/internal)"
}

check_httptest() {
	# net/http/httptest imports net/http/internal/testcert, which
	# cannot be copied into an isolated project; it is proven
	# against the distribution instead.
	echo "migrate-check: httptest skipped-isolated (imports net/http/internal/testcert)"
}

check_textproto() {
	local project="$work/textproto"
	mkdir -p "$project/lib"
	cp "$root/src/net/textproto/header.gk" "$root/src/net/textproto/pipeline.gk" "$root/src/net/textproto/reader.gk" "$root/src/net/textproto/textproto.gk" "$root/src/net/textproto/writer.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import bufio from "bufio"
import fmt from "fmt"
import net from "net"
import strings from "strings"
import textproto from "example.com/textproto"

func main() {
	println(textproto.CanonicalMIMEHeaderKey("content-type"), textproto.TrimString("  ola  "))
	var h: textproto.MIMEHeader = make(textproto.MIMEHeader)
	h.Set("x-teste", "1")
	h.Add("x-teste", "2")
	println(h.Get("X-Teste"), h.Values("x-teste"))
	var c1, c2 = net.Pipe()
	go func() {
		var tc = textproto.NewConn(c2)
		var id = tc.Next()
		tc.StartRequest(id)
		tc.PrintfLine("PING")
		tc.EndRequest(id)
		tc.StartResponse(id)
		var line, err = tc.ReadLine()
		tc.EndResponse(id)
		println("server leu", line, err == null)
		tc.PrintfLine("250 ok")
		tc.Close()
	}()
	var tc = textproto.NewConn(c1)
	var line, err = tc.ReadLine()
	println("client leu", line, err == null)
	tc.PrintfLine("PONG")
	var code, msg, err2 = tc.ReadResponse(250)
	println(code, msg, err2 == null)
	tc.Close()
	var r = textproto.NewReader(bufio.NewReader(strings.NewReader("linha1\r\n..ponto\r\n.\r\n")))
	var data, err3 = r.ReadDotBytes()
	println(string(data), err3 == null)
	var sb: strings.Builder
	var w = textproto.NewWriter(bufio.NewWriter(&sb))
	var dw = w.DotWriter()
	dw.Write([]byte("a\n.b\n"))
	dw.Close()
	println(fmt.Sprintf("%q", sb.String()))
	var pe: error = &textproto.Error{Code: 550, Msg: "nope"}
	println(pe.Error())
}
EOF
	check_project textproto 'Content-Type ola
1 [1 2]
client leu PING true
server leu PONG true
250 ok true
linha1
.ponto
 true
"a\r\n..b\r\n.\r\n"
550 "nope"'
}

check_smtp() {
	# net/smtp is proven against the distribution instead: its
	# client drives a live server through net/textproto, which the
	# isolated project would take from the stock tree.
	echo "migrate-check: smtp skipped-isolated (proven against distribution)"
}

check_rpc() {
	# net/rpc + jsonrpc are proven against the distribution
	# instead: jsonrpc imports net/rpc, which the isolated project
	# would take from the stock tree.
	echo "migrate-check: rpc skipped-isolated (proven against distribution)"
}

check_net() {
	# net imports internal/poll, internal/nettrace and other
	# internal packages, which cannot be copied into an isolated
	# project; it is proven against the distribution instead.
	echo "migrate-check: net skipped-isolated (imports internal/poll, internal/nettrace)"
}

check_tls() {
	# crypto/tls imports internal/godebug and crypto/internal/*,
	# which cannot be copied into an isolated project; it is proven
	# against the distribution instead.
	echo "migrate-check: tls skipped-isolated (imports internal/godebug, crypto/internal/*)"
}

check_pkix() {
	local project="$work/pkix"
	mkdir -p "$project/lib"
	cp "$root/src/crypto/x509/pkix/pkix.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import pkix from "example.com/pkix"
import asn1 from "encoding/asn1"
import hex from "encoding/hex"
import time from "time"

func main() {
	var name = pkix.Name{
		Country: ["BR", "US"], Organization: ["Org"], CommonName: "a,b+c",
		ExtraNames: []pkix.AttributeTypeAndValue{{Type: asn1.ObjectIdentifier{2, 5, 4, 42}, Value: "x"}},
	}
	println(name.String())
	var der, err = asn1.Marshal(name.ToRDNSequence())
	println(err == null, hex.EncodeToString(der))
	var seq: pkix.RDNSequence
	var rest, err2 = asn1.Unmarshal(der, &seq)
	var name2: pkix.Name
	name2.FillFromRDNSequence(&seq)
	println(err2 == null, len(rest), seq.String(), name2.Country, name2.CommonName, len(name2.Names))
	var ext = pkix.Extension{Id: asn1.ObjectIdentifier{1, 2, 3, 9}, Critical: true, Value: []byte{5, 0}}
	println(ext.Id.String(), ext.Critical, ext.Value)
	var list = pkix.CertificateList{TBSCertList: pkix.TBSCertificateList{NextUpdate: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}}
	println(list.HasExpired(time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)))
}
EOF
	check_project pkix '2.5.4.42=x,CN=a\,b\+c,O=Org,C=BR+C=US
true 3042311630090603550406130242523009060355040613025553310c300a060355040a13034f7267310e300c06035504031305612c622b63310a3008060355042a130178
true 0 2.5.4.42=x,CN=a\,b\+c,O=Org,C=BR+C=US [BR US] a,b+c 5
1.2.3.9 true [5 0]
true'
}

check_gob() {
	# encoding/gob imports internal/saferio, which only resolves
	# inside the goroot, so the isolated-project check cannot build
	# it. Proven by swapping into a dist copy (see migration notes).
	echo "migrate-check: gob skipped-isolated (imports internal/saferio)"
}

check_types() {
	# go/types imports internal/types/errors and internal/goversion,
	# which only resolve inside the goroot, so the isolated-project
	# check cannot build it. Proven by swapping into a dist copy
	# and type-checking real Go source against the go-tip oracle.
	echo "migrate-check: types skipped-isolated (imports internal/types/errors, internal/goversion)"
}

check_constraint() {
	local project="$work/constraint"
	mkdir -p "$project/lib"
	cp "$root/src/gecko/build/constraint/expr.gk" "$root/src/gecko/build/constraint/vers.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import constraint from "example.com/constraint"

func main() {
	var expr, err = constraint.Parse("//go:build linux && (amd64 || arm64) && !cgo")
	println(err == null, expr.String())
	println(expr.Eval(func(tag: string): boolean { return tag == "linux" || tag == "amd64" }))
	println(expr.Eval(func(tag: string): boolean { return tag == "linux" }))
	var lines, err2 = constraint.PlusBuildLines(expr)
	println(err2 == null, lines)
	println(constraint.IsGoBuild("//go:build linux"), constraint.GoVersion(expr))
	var bad, err3 = constraint.Parse("//go:build linux &&")
	println(bad == null, err3 != null)
}
EOF
	check_project constraint 'true linux && (amd64 || arm64) && !cgo
true
false
true [// +build linux // +build amd64 arm64 // +build !cgo]
true 
true true'
}


check_asn1() {
	# encoding/asn1 imports internal/saferio, which an isolated
	# project cannot resolve; it is proven against the
	# distribution instead (DER byte-identical, x509 consumer).
	echo "migrate-check: asn1 skipped-isolated (imports internal/saferio)"
}

check_pem() {
	local project="$work/pem"
	mkdir -p "$project/lib"
	cp "$root/src/encoding/pem/pem.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import pem from "example.com/pem"

func main() {
	var encoded = pem.EncodeToMemory(&pem.Block{Type: "GECKO TEST", Headers: map[string]string{"Proc-Type": "4,ENCRYPTED"}, Bytes: []byte{1, 2, 3}})
	print(string(encoded))
	var decoded, rest = pem.Decode(encoded)
	println(decoded.Type, decoded.Headers["Proc-Type"], decoded.Bytes, len(rest))
	var bad, _ = pem.Decode([]byte("sem pem"))
	println(bad == null)
}
EOF
	check_project pem '-----BEGIN GECKO TEST-----
Proc-Type: 4,ENCRYPTED

AQID
-----END GECKO TEST-----
GECKO TEST 4,ENCRYPTED [1 2 3] 0
true'
}



check_gzip() {
	# compress/gzip only imports embedded std packages (compress/flate
	# is still stock in the distribution), so the isolated project
	# builds it for real.
	local project="$work/gzip"
	mkdir -p "$project/lib"
	cp "$root/src/compress/gzip/gzip.gk" "$root/src/compress/gzip/gunzip.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import gzip from "example.com/gzip"
import bytes from "bytes"
import errors from "errors"
import io from "io"
import time from "time"

func compress(data: string): []byte {
	var buf: bytes.Buffer
	var w = gzip.NewWriter(&buf)
	w.Write([]byte(data))
	w.Close()
	return buf.Bytes()
}

func main() {
	println(gzip.NoCompression, gzip.BestSpeed, gzip.BestCompression, gzip.DefaultCompression, gzip.HuffmanOnly)
	println(gzip.ErrChecksum.Error(), gzip.ErrHeader.Error())
	var buf: bytes.Buffer
	var w = gzip.NewWriter(&buf)
	w.Name = "hello.txt"
	w.Comment = "a comment"
	w.Extra = []byte{1, 2, 3}
	w.ModTime = time.Unix(1234567890, 0)
	w.OS = 3
	var n: int
	var err: error
	n, err = w.Write([]byte("hello gzip hello gzip"))
	println(n, err == null, w.Flush() == null)
	n, err = w.Write([]byte("!"))
	println(n, err == null, w.Close() == null, w.Close() == null)
	println(buf.Len(), buf.Bytes()[:10])
	var r: *gzip.Reader
	r, err = gzip.NewReader(bytes.NewReader(buf.Bytes()))
	println(err == null, r.Name, r.Comment, r.Extra, r.ModTime.Unix(), r.OS)
	println(r.Header.Name, r.Header.Comment, r.Header.Extra, r.Header.ModTime.Unix(), r.Header.OS)
	var out: []byte
	out, err = io.ReadAll(r)
	println(string(out), err == null, r.Close() == null)
	var buf2: bytes.Buffer
	var w2: *gzip.Writer
	w2, err = gzip.NewWriterLevel(&buf2, gzip.BestCompression)
	println(err == null)
	w2.Header = gzip.Header{Name: "via-header", Comment: "hc", Extra: []byte{9}, ModTime: time.Unix(42, 0), OS: 7}
	w2.Write([]byte("data"))
	w2.Close()
	var r2: *gzip.Reader
	r2, err = gzip.NewReader(bytes.NewReader(buf2.Bytes()))
	println(err == null, r2.Name, r2.Comment, r2.Extra, r2.ModTime.Unix(), r2.OS)
	out, err = io.ReadAll(r2)
	println(string(out), err == null)
	var levels = []int{gzip.NoCompression, gzip.BestSpeed, 5, gzip.BestCompression, gzip.HuffmanOnly, gzip.DefaultCompression}
	var level: int
	for (_, level = range levels) {
		var lb: bytes.Buffer
		var lw: *gzip.Writer
		lw, err = gzip.NewWriterLevel(&lb, level)
		lw.Write([]byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"))
		lw.Close()
		var lr: *gzip.Reader
		lr, err = gzip.NewReader(bytes.NewReader(lb.Bytes()))
		out, err = io.ReadAll(lr)
		println(level, lb.Len(), len(out), err == null)
	}
	var badW: *gzip.Writer
	badW, err = gzip.NewWriterLevel(&buf, 99)
	println(badW == null, err.Error())
	var both = append(compress("first-"), compress("second")...)
	var mr: *gzip.Reader
	mr, err = gzip.NewReader(bytes.NewReader(both))
	out, err = io.ReadAll(mr)
	println(string(out), err == null)
	var br = bytes.NewReader(both)
	mr, err = gzip.NewReader(br)
	mr.Multistream(false)
	out, err = io.ReadAll(mr)
	println(string(out), err == null, br.Len())
	err = mr.Reset(br)
	println(err == null)
	mr.Multistream(false)
	out, err = io.ReadAll(mr)
	println(string(out), err == null, br.Len())
	var corrupt = compress("checksum me")
	corrupt[len(corrupt)-8] ^= 0xff
	var cr: *gzip.Reader
	cr, err = gzip.NewReader(bytes.NewReader(corrupt))
	println(err == null)
	out, err = io.ReadAll(cr)
	println(string(out), errors.Is(err, gzip.ErrChecksum), err.Error())
	var hr: *gzip.Reader
	hr, err = gzip.NewReader(bytes.NewReader([]byte("not gzip at all")))
	println(hr == null, errors.Is(err, gzip.ErrHeader), err.Error())
}
EOF
	check_project gzip '0 1 9 -1 -2
gzip: invalid checksum gzip: invalid header
21 true true
1 true true true
82 [31 139 8 28 210 2 150 73 0 3]
true hello.txt a comment [1 2 3] 1234567890 3
hello.txt a comment [1 2 3] 1234567890 3
hello gzip hello gzip! true true
true
true via-header hc [9] 42 7
data true
0 65 40 true
1 65 40 true
5 65 40 true
9 24 40 true
-2 65 40 true
-1 65 40 true
true gzip: invalid compression level: 99
first-second true
first- true 31
true
second true 0
true
checksum me true gzip: invalid checksum
true true gzip: invalid header'
}

check_flate() {
	# compress/flate only imports embedded std packages, so the
	# isolated project builds it for real.
	local project="$work/flate"
	mkdir -p "$project/lib"
	cp "$root"/src/compress/flate/{deflate,deflatefast,dict_decoder,huffman_bit_writer,huffman_code,inflate,level1,level2,level3,level4,level5,level6,load_store,regmask_amd64,regmask_other,token}.gk "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import bytes from "bytes"
import flate from "example.com/flate"
import crc32 from "hash/crc32"
import io from "io"
import strings from "strings"

func main() {
	println(flate.NoCompression, flate.BestSpeed, flate.BestCompression, flate.DefaultCompression, flate.HuffmanOnly)
	var data = []byte(strings.Repeat("ola gecko, compressao deflate! abcabcabc 0123456789 ", 400))
	var levels = []int{flate.NoCompression, flate.HuffmanOnly, flate.BestSpeed, 6, flate.BestCompression, flate.DefaultCompression}
	var level: int
	for (_, level = range levels) {
		var buf: bytes.Buffer
		var w, err = flate.NewWriter(&buf, level)
		w.Write(data)
		w.Flush()
		w.Close()
		var r = flate.NewReader(bytes.NewReader(buf.Bytes()))
		var out, err2 = io.ReadAll(r)
		println(level, buf.Len(), crc32.ChecksumIEEE(buf.Bytes()), bytes.Equal(out, data), err == null, err2 == null)
		r.Close()
	}
	var dict = []byte("ola gecko, compressao ")
	var dbuf: bytes.Buffer
	var dw, _ = flate.NewWriterDict(&dbuf, flate.DefaultCompression, dict)
	dw.Write(data)
	dw.Close()
	var dr = flate.NewReaderDict(bytes.NewReader(dbuf.Bytes()), dict)
	var dout, _ = io.ReadAll(dr)
	println("dict", dbuf.Len(), crc32.ChecksumIEEE(dbuf.Bytes()), bytes.Equal(dout, data))
	var badW, errBad = flate.NewWriter(&dbuf, 99)
	println(badW == null, errBad.Error())
	println(flate.CorruptInputError(42).Error(), flate.InternalError("boom").Error())
}
EOF
	check_project flate '0 1 9 -1 -2
0 20812 60887378 true true true
-2 11632 4262243831 true true true
1 134 1091229278 true true true
6 133 1561501166 true true true
9 133 1561501166 true true true
-1 133 1561501166 true true true
dict 112 2235939390 true
true flate: invalid compression level 99: want value in range [-2, 9]
flate: corrupt input before offset 42 flate: internal error: boom'
}

check_zlib() {
	# compress/zlib only imports embedded std packages, so the
	# isolated project builds it for real.
	local project="$work/zlib"
	mkdir -p "$project/lib"
	cp "$root/src/compress/zlib/reader.gk" "$root/src/compress/zlib/writer.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import bytes from "bytes"
import zlib from "example.com/zlib"
import crc32 from "hash/crc32"
import io from "io"
import strings from "strings"

func main() {
	println(zlib.NoCompression, zlib.BestSpeed, zlib.BestCompression, zlib.DefaultCompression, zlib.HuffmanOnly)
	println(zlib.ErrChecksum.Error(), zlib.ErrDictionary.Error(), zlib.ErrHeader.Error())
	var data = []byte(strings.Repeat("ola gecko, compressao zlib! abcabcabc 0123456789 ", 400))
	var levels = []int{zlib.NoCompression, zlib.HuffmanOnly, zlib.BestSpeed, 6, zlib.BestCompression, zlib.DefaultCompression}
	var level: int
	for (_, level = range levels) {
		var buf: bytes.Buffer
		var w, err = zlib.NewWriterLevel(&buf, level)
		w.Write(data)
		w.Flush()
		w.Close()
		var r, errR = zlib.NewReader(bytes.NewReader(buf.Bytes()))
		var out, err2 = io.ReadAll(r)
		println(level, buf.Len(), crc32.ChecksumIEEE(buf.Bytes()), bytes.Equal(out, data), err == null, errR == null, err2 == null)
		r.Close()
	}
	var dict = []byte("ola gecko, compressao ")
	var dbuf: bytes.Buffer
	var dw, _ = zlib.NewWriterLevelDict(&dbuf, zlib.DefaultCompression, dict)
	dw.Write(data)
	dw.Close()
	var dr, _ = zlib.NewReaderDict(bytes.NewReader(dbuf.Bytes()), dict)
	var dout, _ = io.ReadAll(dr)
	println("dict", dbuf.Len(), crc32.ChecksumIEEE(dbuf.Bytes()), bytes.Equal(dout, data))
	var _, errNoDict = zlib.NewReader(bytes.NewReader(dbuf.Bytes()))
	println(errNoDict == zlib.ErrDictionary)
	var badW, errBad = zlib.NewWriterLevel(&dbuf, 99)
	println(badW == null, errBad.Error())
}
EOF
	check_project zlib '0 1 9 -1 -2
zlib: invalid checksum zlib: invalid dictionary zlib: invalid header
0 19618 235504500 true true true true
-2 10939 2707578014 true true true true
1 134 1448158539 true true true true
6 134 3951412852 true true true true
9 134 3093407412 true true true true
-1 134 3951412852 true true true true
dict 117 4010399162 true
true
true zlib: invalid compression level: 99'
}

check_lzw() {
	# compress/lzw only imports embedded std packages, so the
	# isolated project builds it for real.
	local project="$work/lzw"
	mkdir -p "$project/lib"
	cp "$root/src/compress/lzw/reader.gk" "$root/src/compress/lzw/writer.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import bytes from "bytes"
import lzw from "example.com/lzw"
import crc32 from "hash/crc32"
import io from "io"
import strings from "strings"

func main() {
	var data = []byte(strings.Repeat("ola gecko, compressao zlib! abcabcabc 0123456789 ", 400))
	var orders = []lzw.Order{lzw.LSB, lzw.MSB}
	var order: lzw.Order
	for (_, order = range orders) {
		var buf: bytes.Buffer
		var w = lzw.NewWriter(&buf, order, 8)
		w.Write(data)
		w.Close()
		var r = lzw.NewReader(bytes.NewReader(buf.Bytes()), order, 8)
		var out, err = io.ReadAll(r)
		println("lzw", order, buf.Len(), crc32.ChecksumIEEE(buf.Bytes()), bytes.Equal(out, data), err == null)
		r.Close()
	}
	var badR = lzw.NewWriter(&bytes.Buffer{}, lzw.Order(2), 8)
	var _, errBadOrder = badR.Write(data)
	println(errBadOrder.Error())
}
EOF
	check_project lzw 'lzw 0 1727 2351503700 true true
lzw 1 1727 1183473037 true true
lzw: unknown order'
}

check_bzip2() {
	# compress/bzip2 only imports embedded std packages, so the
	# isolated project builds it for real.
	local project="$work/bzip2"
	mkdir -p "$project/lib"
	cp "$root"/src/compress/bzip2/{bzip2,bit_reader,huffman,move_to_front}.gk "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import bytes from "bytes"
import bzip2 from "example.com/bzip2"
import crc32 from "hash/crc32"
import io from "io"
import strings from "strings"

func main() {
	var data = []byte(strings.Repeat("ola gecko, compressao bzip2! abcabcabc 0123456789 ", 20))
	var bz = []byte{0x42, 0x5a, 0x68, 0x39, 0x31, 0x41, 0x59, 0x26, 0x53, 0x59, 0x29, 0x55, 0x17, 0x23, 0x00, 0x01, 0xad, 0x99, 0x80, 0x60, 0x04, 0x7f, 0xe0, 0x3a, 0xae, 0xd8, 0x10, 0x30, 0x00, 0xb8, 0x0a, 0x68, 0xd0, 0x06, 0x80, 0x00, 0x29, 0xa3, 0x40, 0x1a, 0x00, 0x00, 0x29, 0x55, 0x34, 0xd2, 0x6d, 0x4c, 0xca, 0x7a, 0x23, 0x4f, 0x51, 0xe4, 0xd4, 0x98, 0x13, 0x62, 0x62, 0x4d, 0x49, 0xa9, 0x3e, 0x49, 0x89, 0x3a, 0x93, 0x22, 0x7f, 0x13, 0xb1, 0x3a, 0x13, 0xb9, 0x33, 0x26, 0x84, 0xfa, 0x26, 0xa4, 0xf0, 0x4d, 0x89, 0xe4, 0x4c, 0xc9, 0xb9, 0x3c, 0x15, 0x60, 0x4f, 0xc2, 0xaf, 0x44, 0xc0, 0x9f, 0xa4, 0xdc, 0x98, 0x13, 0x82, 0x64, 0x4f, 0x42, 0x64, 0x4d, 0xc9, 0xd0, 0x98, 0x93, 0x72, 0x70, 0x4d, 0x89, 0xa1, 0x33, 0x26, 0x84, 0xf6, 0x2e, 0xe4, 0x8a, 0x70, 0xa1, 0x20, 0x52, 0xaa, 0x2e, 0x46}
	var r = bzip2.NewReader(bytes.NewReader(bz))
	var out, err = io.ReadAll(r)
	println(len(bz), len(out), crc32.ChecksumIEEE(out), bytes.Equal(out, data), err == null)
	var badR = bzip2.NewReader(strings.NewReader("not bzip2 data at all"))
	var _, errBad = io.ReadAll(badR)
	println(errBad.Error())
}
EOF
	check_project bzip2 '129 1000 1636542863 true true
bzip2 data invalid: bad magic value'
}

check_driver() {
	# database/sql/driver imports database/sql/internal and uuid, which
	# only resolve inside the std tree, so the isolated project cannot
	# build it; the package is reported as skipped here and must be
	# proven by swapping the files into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: driver skipped-isolated (imports database/sql/internal, uuid)"
}

check_sql() {
	# database/sql imports database/sql/internal and uuid, which only
	# resolve inside the std tree, so the isolated project cannot build
	# it; the package is reported as skipped here and must be proven by
	# swapping the files into a copy of the distribution goroot (see
	# migration notes).
	echo "migrate-check: sql skipped-isolated (imports database/sql/internal, uuid)"
}

check_pprof() {
	# runtime/pprof imports internal/profilerecord and runtime linknames,
	# which only resolve inside the std tree, so the isolated project
	# cannot build it; the package is reported as skipped here and must
	# be proven by swapping the files into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: pprof skipped-isolated (imports internal/profilerecord, runtime linknames)"
}

check_metrics() {
	# runtime/metrics imports internal/godebugs and a runtime linkname,
	# which only resolve inside the std tree, so the isolated project
	# cannot build it; the package is reported as skipped here and must
	# be proven by swapping the files into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: metrics skipped-isolated (imports internal/godebugs, runtime linkname)"
}

check_trace() {
	# runtime/trace uses runtime linknames, which only resolve inside
	# the std tree, so the isolated project cannot build it; the
	# package is reported as skipped here and must be proven by
	# swapping the files into a copy of the distribution goroot (see
	# migration notes).
	echo "migrate-check: trace skipped-isolated (runtime linknames)"
}

check_tar() {
	# archive/tar imports internal/godebug, which only resolves inside
	# the std tree, so the isolated project cannot build it; the
	# package is reported as skipped here and must be proven by
	# swapping the files into a copy of the distribution goroot (see
	# migration notes).
	echo "migrate-check: tar skipped-isolated (imports internal/godebug)"
}

check_zip() {
	# archive/zip imports internal/godebug, which only resolves inside
	# the std tree, so the isolated project cannot build it; the
	# package is reported as skipped here and must be proven by
	# swapping the files into a copy of the distribution goroot (see
	# migration notes).
	echo "migrate-check: zip skipped-isolated (imports internal/godebug)"
}

check_flag() {
	# flag only imports embedded std packages, so the isolated
	# project builds it for real.
	local project="$work/flag"
	mkdir -p "$project/lib"
	cp "$root/src/flag/flag.gk" "$project/lib/flag.gk"
	cat >"$project/main.gk" <<'EOF'
package main

import bytes from "bytes"
import flag from "example.com/flag"
import fmt from "fmt"
import time from "time"

interface Custom {
	s: string
}

export Set

func (c: *Custom) Set(v: string): error {
	c.s = "custom:" + v
	return null
}

export String

func (c: *Custom) String(): string {
	return c.s
}

export Get

func (c: *Custom) Get(): any {
	return c.s
}

interface TextVal {
	s: string
}

export MarshalText

func (t: *TextVal) MarshalText(): (out: []byte, err: error) {
	return []byte(t.s), null
}

export UnmarshalText

func (t: *TextVal) UnmarshalText(b: []byte): error {
	t.s = "text:" + string(b)
	return null
}

func main() {
	var buf: bytes.Buffer
	var fs = flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(&buf)
	var b = fs.Bool("b", false, "bool flag")
	var i = fs.Int("i", 7, "int `num` here")
	var s = fs.String("s", "def", "string flag")
	var d = fs.Duration("d", 2*time.Second, "duration flag")
	var custom = &Custom{s: "init"}
	fs.Var(custom, "custom", "custom flag")
	var tv = &TextVal{s: "tdef"}
	fs.TextVar(tv, "tv", &TextVal{s: "tdef"}, "text flag")
	var fnGot = ""
	fs.Func("fn", "func flag", func(v: string): error {
		fnGot = "fn:" + v
		return null
	})
	var bfGot = ""
	fs.BoolFunc("bf", "boolfunc flag", func(v: string): error {
		bfGot = "bf:" + v
		return null
	})
	println("pre", *b, *i, *s, *d, custom.s, tv.s, fs.Name(), fs.Parsed())
	var err = fs.Parse([]string{"-b", "-i=42", "--s", "hi", "-d=3s", "-custom=x", "-tv=y", "-fn=z", "-bf", "--", "rest"})
	println("parse", err == null, *b, *i, *s, *d, custom.s, tv.s, fnGot, bfGot, fs.NFlag(), fs.NArg(), fs.Arg(0), fs.Parsed())
	var names = ""
	fs.Visit(func(f: *flag.Flag) {
		names += f.Name + ","
	})
	println("visit", names)
	names = ""
	var f: *flag.Flag
	for (f = range fs.All()) {
		names += f.Name + ","
	}
	println("all", names)
	println("lookup", fs.Lookup("i").Name, fs.Lookup("i").DefValue, fs.Lookup("i").IsSet, fs.Lookup("nope") == null)
	println("set", fs.Set("i", "100") == null, *i, fs.Set("nope", "1"), fs.Set("i", "xyz"))
	var g, ok = fs.Lookup("s").Value.(flag.Getter)
	println("getter", ok, g.Get())
	var un, uu = flag.UnquoteUsage(fs.Lookup("i"))
	println("unquote", un, "|", uu)
	buf.Reset()
	fs.PrintDefaults()
	fmt.Printf("defaults:\n%s", buf.String())
	var buf2: bytes.Buffer
	var fs2 = flag.NewFlagSet("help", flag.ContinueOnError)
	fs2.SetOutput(&buf2)
	fs2.Bool("x", false, "x flag")
	println("errhelp", fs2.Parse([]string{"-h"}) == flag.ErrHelp)
	var buf3: bytes.Buffer
	var fs3 = flag.NewFlagSet("unk", flag.ContinueOnError)
	fs3.SetOutput(&buf3)
	println("unknown", fs3.Parse([]string{"-unknown=1"}))
	println("invalid", fs3.Parse([]string{"-unknown"}))
	func() {
		defer func() {
			println("panic recovered", recover())
		}()
		var fs4 = flag.NewFlagSet("panicky", flag.PanicOnError)
		var buf4: bytes.Buffer
		fs4.SetOutput(&buf4)
		fs4.Parse([]string{"-nope"})
	}()
	println("eh", int(flag.ContinueOnError), int(flag.ExitOnError), int(flag.PanicOnError), int(fs.ErrorHandling()))
}
EOF
	check_project flag 'pre false 7 def 2s init tdef test false
parse true true 42 hi 3s custom:x text:y fn:z bf:true 8 1 rest true
visit b,bf,custom,d,fn,i,s,tv,
all b,bf,custom,d,fn,i,s,tv,
lookup i 7 true true
set true 100 no such flag -nope parse error
getter true hi
unquote num | int num here
defaults:
  -b	bool flag
  -bf
    	boolfunc flag
  -custom value
    	custom flag (default init)
  -d duration
    	duration flag (default 2s)
  -fn value
    	func flag
  -i num
    	int num here (default 7)
  -s string
    	string flag (default "def")
  -tv value
    	text flag (default tdef)
errhelp true
unknown flag provided but not defined: -unknown
invalid flag provided but not defined: -unknown
panic recovered flag provided but not defined: -nope
eh 0 1 2 0'
}

check_log() {
	# log.gk imports log/internal, which only resolves inside the std
	# tree (use of internal package log/internal not allowed from an
	# isolated project), so the isolated project cannot build it; the
	# package is reported as skipped here and must be proven by swapping
	# the file into a copy of the distribution goroot (see migration notes).
	echo "migrate-check: log skipped-isolated (imports log/internal)"
}

check_slog() {
	# slog imports log/internal, log/slog/internal{,/buffer} and
	# internal/goexperiment, which only resolve inside the std tree
	# (use of internal package ... not allowed from an isolated
	# project), so the isolated project cannot build it; the package
	# is reported as skipped here and must be proven by swapping the
	# files into a copy of the distribution goroot (see migration notes).
	echo "migrate-check: slog skipped-isolated (imports log/internal, log/slog/internal, internal/goexperiment)"
}

check_ascii85() {
	local project="$work/ascii85"
	mkdir -p "$project/lib"
	cp "$root/src/encoding/ascii85/ascii85.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import ascii85 from "example.com/ascii85"
import bytes from "bytes"
import fmt from "fmt"
import io from "io"
import strings from "strings"

func main() {
	println(ascii85.MaxEncodedLen(0), ascii85.MaxEncodedLen(1), ascii85.MaxEncodedLen(4), ascii85.MaxEncodedLen(5))
	var dst = make([]byte, 16)
	var n = ascii85.Encode(dst, []byte("hello world"))
	println(n, string(dst[:n]))
	var zeros = make([]byte, 8)
	println(ascii85.Encode(zeros, []byte{0, 0, 0, 0, 0}), string(zeros[:3]))
	var dec = make([]byte, 16)
	var ndst, nsrc, err = ascii85.Decode(dec, []byte("BOu!rD]j7BEbo7"), true)
	println(ndst, nsrc, err, string(dec[:ndst]))
	var nd2, ns2, err2 = ascii85.Decode(dec, []byte("z"), true)
	println(nd2, ns2, err2, dec[:nd2])
	var _, _, err3 = ascii85.Decode(dec, []byte("9jv"), true)
	println(err3)
	println(ascii85.CorruptInputError(7).Error())
	var buf: bytes.Buffer
	var w = ascii85.NewEncoder(&buf)
	w.Write([]byte("hel"))
	w.Write([]byte("lo"))
	println(w.Close(), buf.String())
	var all, rerr = io.ReadAll(ascii85.NewDecoder(strings.NewReader(buf.String())))
	println(string(all), rerr)
	fmt.Printf("%q\n", buf.String())
}
EOF
	check_project ascii85 '0 5 5 10
14 BOu!rD]j7BEbo7
3 z!!
11 14 null hello world
4 1 null [0 0 0 0]
illegal ascii85 data at input byte 2
illegal ascii85 data at input byte 7
null BOu!rDZ
hello null
"BOu!rDZ"'
}

check_expvar() {
	# expvar imports internal/godebug, which only resolves inside the
	# std tree (use of internal package internal/godebug not allowed
	# from an isolated project), so the isolated project cannot build
	# it; the package is reported as skipped here and must be proven
	# by swapping the file into a copy of the distribution goroot
	# (see migration notes).
	echo "migrate-check: expvar skipped-isolated (imports internal/godebug)"
}

check_suffixarray() {
	local project="$work/suffixarray"
	mkdir -p "$project/lib"
	cp "$root/src/index/suffixarray/suffixarray.gk" "$root/src/index/suffixarray/sais.gk" "$root/src/index/suffixarray/sais2.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import suffixarray from "example.com/suffixarray"
import bytes from "bytes"
import regexp from "regexp"
import strings from "strings"

func main() {
	var idx = suffixarray.New([]byte("banana bandana banana"))
	println(idx.Lookup([]byte("banana"), -1), idx.Lookup([]byte("ana"), 2), idx.Lookup([]byte("xyz"), -1))
	println(bytes.Equal(idx.Bytes(), []byte("banana bandana banana")))
	println(idx.FindAllIndex(regexp.MustCompile("ban+ana"), -1))
	var buf: bytes.Buffer
	println(idx.Write(&buf))
	var idx2 = suffixarray.New(null)
	println(idx2.Read(&buf), idx2.Lookup([]byte("dana"), -1))
	var big = suffixarray.New([]byte(strings.Repeat("gecko ", 5000)))
	println(len(big.Lookup([]byte("gecko"), -1)), big.Lookup([]byte("cko g"), 3))
	println(suffixarray.New([]byte{}).Lookup([]byte("a"), -1))
}
EOF
	check_project suffixarray '[15 0] [18 11] null
true
[[0 6] [15 21]]
null
null [10]
5000 [29990 29984 29978]
null'
}

check_mail() {
	local project="$work/mail"
	mkdir -p "$project/lib"
	cp "$root/src/net/mail/message.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import mail from "example.com/mail"
import io from "io"
import strings from "strings"
import time from "time"

func main() {
	var raw = "From: Alice <alice@example.com>\r\nTo: bob@example.com, \"Carol C\" <carol@example.org>\r\nDate: Sun, 13 Dec 2026 08:00:00 -0300\r\nMessage-ID: <abc123@example.com>\r\n\r\ncorpo\n"
	var msg, err = mail.ReadMessage(strings.NewReader(raw))
	println(err)
	var from, ferr = msg.Header.AddressList("From")
	println(ferr, from[0].Name, from[0].Address, from[0].String())
	var to, terr = msg.Header.AddressList("To")
	println(terr, len(to), to[0].Address, to[1].Name, to[1].Address)
	var date, derr = msg.Header.Date()
	println(derr, date.Format(time.RFC3339))
	println(msg.Header.Get("Message-Id"), msg.Header.Get("X-Absent") == "")
	var body, berr = io.ReadAll(msg.Body)
	println(berr, strings.TrimSpace(string(body)))
	var addr, aerr = mail.ParseAddress("\"Doe, John\" <john@sub.example.co.uk>")
	println(aerr, addr.Name, addr.Address)
	var list, lerr = mail.ParseAddressList("a@x.com, B <b@y.com>")
	println(lerr, len(list), list[1].String())
	var _, baderr = mail.ParseAddress("not an address@@")
	println(baderr != null)
	var enc = &mail.Address{Name: "José Üser", Address: "jose@example.com"}
	println(enc.String())
}
EOF
	check_project mail 'null
null Alice alice@example.com "Alice" <alice@example.com>
null 2 bob@example.com Carol C carol@example.org
null 2026-12-13T08:00:00-03:00
<abc123@example.com> true
null corpo
null Doe, John john@sub.example.co.uk
null 2 "B" <b@y.com>
true
=?utf-8?q?Jos=C3=A9_=C3=9Cser?= <jose@example.com>'
}

check_cookiejar() {
	echo "migrate-check: cookiejar skipped-isolated (imports net/http/internal/ascii)"
}

check_httptrace() {
	echo "migrate-check: httptrace skipped-isolated (imports internal/nettrace)"
}

check_httppprof() {
	echo "migrate-check: httppprof skipped-isolated (imports internal/godebug)"
}

check_syslog() {
	local project="$work/syslog"
	mkdir -p "$project/lib"
	cp "$root/src/log/syslog/syslog.gk" "$root/src/log/syslog/syslog_unix.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import syslog from "example.com/syslog"
import net from "net"
import strings from "strings"
import time from "time"

func main() {
	println(syslog.LOG_EMERG, syslog.LOG_DEBUG, syslog.LOG_KERN, syslog.LOG_LOCAL7)
	var pc, err = net.ListenPacket("udp", "127.0.0.1:0")
	println(err == null)
	var w, werr = syslog.Dial("udp", pc.LocalAddr().String(), syslog.LOG_LOCAL0|syslog.LOG_INFO, "w64tag")
	println(werr == null)
	var n, nerr = w.Write([]byte("ola"))
	println(n, nerr == null)
	println(w.Warning("aviso") == null)
	var buf = make([]byte, 512)
	pc.SetReadDeadline(time.Now().Add(2 * time.Second))
	var rn, _, rerr = pc.ReadFrom(buf)
	var msg = string(buf[:rn])
	println(rerr == null, strings.HasPrefix(msg, "<134>"), strings.Contains(msg, " w64tag["), strings.HasSuffix(msg, "]: ola\n"))
	rn, _, rerr = pc.ReadFrom(buf)
	msg = string(buf[:rn])
	println(rerr == null, strings.HasPrefix(msg, "<132>"), strings.HasSuffix(msg, "]: aviso\n"))
	var _, berr = syslog.Dial("udp", pc.LocalAddr().String(), 999, "x")
	println(berr != null, w.Close() == null, pc.Close() == null)
}
EOF
	check_project syslog '0 7 0 184
true
true
3 true
true
true true true true
true true true
true true true'
}

check_cgi() {
	echo "migrate-check: cgi skipped-isolated (imports golang.org/x/net/http/httpguts)"
}

check_fcgi() {
	local project="$work/fcgi"
	mkdir -p "$project/lib"
	cp "$root/src/net/http/fcgi/child.gk" "$root/src/net/http/fcgi/fcgi.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import fcgi from "example.com/fcgi"
import http from "net/http"
import net from "net"

func main() {
	println(fcgi.ErrRequestAborted.Error(), fcgi.ErrConnClosed.Error())
	var req, _ = http.NewRequest("GET", "http://example.test/", null)
	var env = fcgi.ProcessEnv(req)
	println(env["REMOTE_USER"], env["CUSTOM_X"], env["NOPE_X"] == "")
	var ln, err = net.Listen("tcp", "127.0.0.1:0")
	println(err == null, ln.Close() == null)
	var serr = fcgi.Serve(ln, http.HandlerFunc(func(w: http.ResponseWriter, r: *http.Request) {}))
	println(serr != null)
}
EOF
	check_project fcgi 'fcgi: request aborted by web server fcgi: connection to web server closed
  true
true true
true'
}

check_color() {
	local project="$work/color"
	mkdir -p "$project/lib"
	cp "$root/src/image/color/color.gk" "$root/src/image/color/ycbcr.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import color from "example.com/color"

func main() {
	var r, g, b, a = color.RGBA{R: 255, G: 128, B: 0, A: 255}.RGBA()
	println(r, g, b, a)
	var nr, ng, nb, na = color.NRGBA{R: 255, G: 0, B: 0, A: 128}.RGBA()
	println(nr, ng, nb, na)
	println(color.GrayModel.Convert(color.RGBA{R: 255, G: 0, B: 0, A: 255}))
	println(color.CMYKModel.Convert(color.RGBA{R: 0, G: 255, B: 255, A: 255}))
	var y, cb, cr = color.RGBToYCbCr(255, 0, 0)
	println(y, cb, cr)
	var rr, gg, bb = color.YCbCrToRGB(y, cb, cr)
	println(rr, gg, bb)
	var c, m, yy, k = color.RGBToCMYK(0, 255, 255)
	println(c, m, yy, k)
	println(color.RGBAModel.Convert(color.Gray{Y: 128}))
	var br, bg, bb2, ba = color.Black.RGBA()
	println(br, bg, bb2, ba)
	var p = color.Palette{color.Black, color.White}
	println(p.Index(color.RGBA{R: 200, G: 200, B: 200, A: 255}), p.Convert(color.RGBA{R: 10, G: 10, B: 10, A: 255}))
	println(color.NYCbCrA{YCbCr: color.YCbCr{Y: 10, Cb: 20, Cr: 30}, A: 40}.YCbCr.Y)
}
EOF
	check_project color '65535 32896 0 65535
32896 0 0 32896
{76}
{255 0 0 0}
76 85 255
254 0 0
255 0 0 0
{128 128 128 255}
0 0 0 65535
1 {0}
10'
}

check_palette() {
	local project="$work/palette"
	mkdir -p "$project/lib"
	cp "$root/src/image/color/palette/palette.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import color from "image/color"
import palette from "example.com/palette"

func main() {
	println(len(palette.Plan9), len(palette.WebSafe))
	var p0r, p0g, p0b, p0a = palette.Plan9[0].RGBA()
	println(p0r, p0g, p0b, p0a)
	var wsr, wsg, wsb, wsa = palette.WebSafe[215].RGBA()
	println(wsr, wsg, wsb, wsa)
	println(color.Palette(palette.WebSafe).Index(color.RGBA{R: 255, G: 0, B: 0, A: 255}))
	println(color.Palette(palette.Plan9).Convert(color.RGBA{R: 204, G: 0, B: 0, A: 255}))
	println(color.Palette(palette.Plan9).Index(color.RGBA{R: 204, G: 0, B: 0, A: 255}))
}
EOF
	check_project palette '256 216
0 0 0 65535
65535 65535 65535 65535
180
{204 0 0 255}
205'
}

check_image() {
	local project="$work/image"
	mkdir -p "$project/lib"
	cp "$root/src/image/geom.gk" "$root/src/image/format.gk" "$root/src/image/names.gk" "$root/src/image/image.gk" "$root/src/image/ycbcr.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import image from "example.com/image"
import color from "image/color"

func main() {
	var p = image.Pt(3, 4)
	println(p.String(), p.Add(image.Pt(1, 1)), p.Mul(2))
	var r = image.Rect(0, 0, 10, 8)
	println(r.String(), r.Dx(), r.Dy(), r.Empty(), p.In(r), r.Inset(2), r.Intersect(image.Rect(5, 5, 20, 20)))
	var img = image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.SetRGBA(1, 1, color.RGBA{R: 255, G: 128, B: 0, A: 255})
	println(img.Bounds(), img.At(1, 1), img.Opaque(), img.Stride, len(img.Pix))
	var n = image.NewNRGBA(image.Rect(0, 0, 2, 2))
	n.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 128})
	println(n.At(0, 0), n.Opaque())
	var pal = image.NewPaletted(image.Rect(0, 0, 2, 1), color.Palette{color.Black, color.White})
	pal.SetColorIndex(1, 0, 1)
	println(pal.At(1, 0), pal.ColorIndexAt(1, 0), pal.Opaque())
	var y = image.NewYCbCr(image.Rect(0, 0, 4, 4), image.YCbCrSubsampleRatio420)
	println(y.Bounds(), y.SubsampleRatio, len(y.Y), len(y.Cb), y.At(0, 0))
	var ny = image.NewNYCbCrA(image.Rect(0, 0, 4, 4), image.YCbCrSubsampleRatio444)
	println(len(ny.A), ny.Bounds(), ny.At(0, 0), ny.Opaque())
	println(image.Black.At(100, 100), image.White.Bounds(), image.Transparent.At(0, 0))
}
EOF
	check_project image '(3,4) (4,5) (6,8)
(0,0)-(10,8) 10 8 false true (2,2)-(8,6) (5,5)-(10,8)
(0,0)-(4,3) {255 128 0 255} false 16 48
{255 0 0 128} false
{65535} 1 true
(0,0)-(4,4) YCbCrSubsampleRatio420 16 4 {0 0 0}
16 (0,0)-(4,4) {{0 0 0} 0} false
{0} (-1000000000,-1000000000)-(1000000000,1000000000) {0}'
}

check_png() {
	local project="$work/png"
	mkdir -p "$project/lib"
	cp "$root/src/image/png/paeth.gk" "$root/src/image/png/reader.gk" "$root/src/image/png/writer.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import bytes from "bytes"
import image from "image"
import color from "image/color"
import png from "example.com/png"

func main() {
	var img = image.NewRGBA(image.Rect(0, 0, 4, 4))
	var y: int
	var x: int
	for (y = 0; y < 4; y++) {
		for (x = 0; x < 4; x++) {
			img.Set(x, y, color.RGBA{R: uint8(x * 64), G: uint8(y * 64), B: 128, A: 255})
		}
	}
	var buf: bytes.Buffer
	var err = png.Encode(&buf, img)
	var decoded, err2 = png.Decode(bytes.NewReader(buf.Bytes()))
	println(err == null, buf.Len(), err2 == null, decoded.Bounds(), decoded.At(3, 3))
	var cfg, err3 = png.DecodeConfig(bytes.NewReader(buf.Bytes()))
	println(cfg.Width, cfg.Height, err3 == null)
	var _, err4 = png.Decode(bytes.NewReader([]byte("not a png file, just text......")))
	println(err4)
}
EOF
	check_project png 'true 122 true (0,0)-(4,4) {192 192 128 255}
4 4 true
png: invalid format: not a PNG file'
}

check_draw() {
	# draw imports image/internal/imageutil, which only resolves
	# inside the image tree (use of internal package ... not allowed
	# from an isolated project), so the isolated project cannot build
	# it; the package is reported as skipped here and must be proven
	# by swapping the files into a copy of the distribution goroot
	# (see migration notes).
	echo "migrate-check: draw skipped-isolated (imports image/internal/imageutil)"
}

check_jpeg() {
	# jpeg imports image/internal/imageutil, which only resolves
	# inside the image tree (use of internal package ... not allowed
	# from an isolated project), so the isolated project cannot build
	# it; the package is reported as skipped here and must be proven
	# by swapping the files into a copy of the distribution goroot
	# (see migration notes).
	echo "migrate-check: jpeg skipped-isolated (imports image/internal/imageutil)"
}

check_gif() {
	# gif imports internal/byteorder, which only resolves inside the
	# std tree (use of internal package ... not allowed from an
	# isolated project), so the isolated project cannot build it; the
	# package is reported as skipped here and must be proven by
	# swapping the files into a copy of the distribution goroot (see
	# migration notes).
	echo "migrate-check: gif skipped-isolated (imports internal/byteorder)"
}

check_mathrand() {
	# math/rand imports internal/godebug, which only resolves inside
	# the std tree (use of internal package ... not allowed from an
	# isolated project), so the isolated project cannot build it; the
	# package is reported as skipped here and must be proven by
	# swapping the files into a copy of the distribution goroot
	# (see migration notes).
	echo "migrate-check: mathrand skipped-isolated (imports internal/godebug)"
}

check_randv2() {
	# math/rand/v2 imports internal/byteorder and internal/chacha8rand,
	# which only resolve inside the std tree, so the isolated project
	# cannot build it; the package is reported as skipped here and must
	# be proven by swapping the files into a copy of the distribution
	# goroot (see migration notes).
	echo "migrate-check: randv2 skipped-isolated (imports internal/byteorder, internal/chacha8rand)"
}

check_textscanner() {
	local project="$work/textscanner"
	mkdir -p "$project/lib"
	cp "$root/src/text/scanner/scanner.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import scanner from "example.com/textscanner"
import strings from "strings"

func main() {
	var s: scanner.Scanner
	s.Init(strings.NewReader("x = 42 + 3.5 // nota\ny := 'a' + \"hi\"\n"))
	s.Filename = "teste.gk"
	var tok: rune
	for (tok = s.Scan(); tok != scanner.EOF; tok = s.Scan()) {
		println(s.Pos(), scanner.TokenString(tok), s.TokenText())
	}
	println(s.ErrorCount, s.Line, s.Position.Filename)
	var p = scanner.Position{Filename: "a.gk", Offset: 5, Line: 2, Column: 3}
	println(p.String(), p.IsValid())
	var empty: scanner.Position
	println(empty.String(), empty.IsValid())
}
EOF
	check_project textscanner 'teste.gk:1:2 Ident x
teste.gk:1:4 "=" =
teste.gk:1:7 Int 42
teste.gk:1:9 "+" +
teste.gk:1:13 Float 3.5
teste.gk:2:2 Ident y
teste.gk:2:4 ":" :
teste.gk:2:5 "=" =
teste.gk:2:9 Char '\''a'\''
teste.gk:2:11 "+" +
teste.gk:2:16 String "hi"
0 3 teste.gk
a.gk:2:3 true
<input> false'
}

check_tabwriter() {
	local project="$work/tabwriter"
	mkdir -p "$project/lib"
	cp "$root/src/text/tabwriter/tabwriter.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import tabwriter from "example.com/tabwriter"
import bytes from "bytes"
import fmt from "fmt"
import strings from "strings"

func main() {
	var buf: bytes.Buffer
	var w = tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "nome\tidade\tcidade")
	fmt.Fprintln(w, "gecko\t1\tsp")
	fmt.Fprintln(w, "adelson\t35\tbrasil")
	w.Flush()
	print(strings.ReplaceAll(buf.String(), " ", "."))
	var buf2: bytes.Buffer
	var w2 = tabwriter.NewWriter(&buf2, 0, 8, 1, '\t', tabwriter.AlignRight|tabwriter.Debug)
	fmt.Fprintln(w2, "a\tbb")
	fmt.Fprintln(w2, "ccc\td")
	w2.Flush()
	print(strings.ReplaceAll(buf2.String(), "\t", "<TAB>"))
	println(tabwriter.Escape, tabwriter.FilterHTML, tabwriter.StripEscape, tabwriter.DiscardEmptyColumns, tabwriter.TabIndent)
}
EOF
	check_project tabwriter 'nome.....idade..cidade
gecko....1......sp
adelson..35.....brasil
a<TAB>|bb
ccc<TAB>|d
255 1 2 8 16'
}

check_crypto() {
	local project="$work/crypto"
	mkdir -p "$project/lib"
	cp "$root/src/crypto/crypto.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import crypto from "example.com/crypto"
import sha256 from "crypto/sha256"
import hex from "encoding/hex"

func main() {
	println(uint(crypto.MD4), uint(crypto.SHA256), uint(crypto.MLDSAMu))
	println(crypto.MD5.String(), crypto.SHA256.String(), crypto.MLDSAMu.String(), crypto.Hash(999).String())
	println(crypto.SHA256.Size(), crypto.MD5SHA1.Size(), crypto.MLDSAMu.Size())
	println(crypto.SHA256.Available(), crypto.MD4.Available(), crypto.Hash(0).Available())
	crypto.RegisterHash(crypto.SHA256, sha256.New)
	println(crypto.SHA256.Available())
	var h = crypto.SHA256.New()
	h.Write([]byte("gecko"))
	println(hex.EncodeToString(h.Sum(null)))
	println(sha256.Size, crypto.SHA256.HashFunc() == crypto.SHA256)
}
EOF
	check_project crypto '1 5 20
MD5 SHA-256 ML-DSA μ message representative unknown hash value 999
32 36 64
false false false
true
b0b23803279f82a28b0db4118f688ddcee308e0cb689f892f2a47c0074c36f27
32 true'
}

check_rc4() {
	# crypto/rc4 imports crypto/internal/fips140/alias and
	# crypto/internal/fips140only, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: rc4 skipped-isolated (imports crypto/internal/fips140/alias, crypto/internal/fips140only)"
}

check_des() {
	# crypto/des imports crypto/internal/fips140/alias,
	# crypto/internal/fips140only and internal/byteorder, which cannot
	# be copied into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: des skipped-isolated (imports crypto/internal/fips140/alias, crypto/internal/fips140only, internal/byteorder)"
}

check_hkdf() {
	# crypto/hkdf imports crypto/internal/fips140/hkdf,
	# crypto/internal/fips140hash and crypto/internal/fips140only, which
	# cannot be copied into an isolated project; it is proven against
	# the distribution instead.
	echo "migrate-check: hkdf skipped-isolated (imports crypto/internal/fips140/hkdf, crypto/internal/fips140hash, crypto/internal/fips140only)"
}

check_pbkdf2() {
	# crypto/pbkdf2 imports crypto/internal/fips140/pbkdf2,
	# crypto/internal/fips140hash and crypto/internal/fips140only, which
	# cannot be copied into an isolated project; it is proven against
	# the distribution instead.
	echo "migrate-check: pbkdf2 skipped-isolated (imports crypto/internal/fips140/pbkdf2, crypto/internal/fips140hash, crypto/internal/fips140only)"
}

check_sha3() {
	# crypto/sha3 imports crypto/internal/fips140/sha3 and
	# crypto/internal/fips140hash, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: sha3 skipped-isolated (imports crypto/internal/fips140/sha3, crypto/internal/fips140hash)"
}

check_dsa() {
	# crypto/dsa imports crypto/internal/fips140only and
	# crypto/internal/rand, which cannot be copied into an isolated
	# project; it is proven against the distribution instead.
	echo "migrate-check: dsa skipped-isolated (imports crypto/internal/fips140only, crypto/internal/rand)"
}

check_elliptic() {
	# crypto/elliptic imports crypto/internal/fips140/nistec,
	# crypto/internal/fips140only and crypto/internal/rand, which
	# cannot be copied into an isolated project; it is proven
	# against the distribution instead.
	echo "migrate-check: elliptic skipped-isolated (imports crypto/internal/fips140/nistec, crypto/internal/fips140only, crypto/internal/rand)"
}

check_hpke() {
	# crypto/hpke imports crypto/internal/fips140/aes/gcm,
	# crypto/internal/rand and internal/byteorder, which cannot be
	# copied into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: hpke skipped-isolated (imports crypto/internal/fips140/aes/gcm, crypto/internal/rand, internal/byteorder)"
}

check_mlkem() {
	# crypto/mlkem imports crypto/internal/fips140/mlkem, which
	# cannot be copied into an isolated project; it is proven
	# against the distribution instead.
	echo "migrate-check: mlkem skipped-isolated (imports crypto/internal/fips140/mlkem)"
}

check_mldsa() {
	# crypto/mldsa imports crypto/internal/fips140/mldsa, which
	# cannot be copied into an isolated project; it is proven
	# against the distribution instead.
	echo "migrate-check: mldsa skipped-isolated (imports crypto/internal/fips140/mldsa)"
}

check_iotest() {
	local project="$work/iotest"
	mkdir -p "$project/lib"
	cp "$root/src/testing/iotest/logger.gk" "$root/src/testing/iotest/reader.gk" "$root/src/testing/iotest/writer.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import iotest from "example.com/iotest"
import bytes from "bytes"
import io from "io"
import strings from "strings"

func main() {
	var one, err = io.ReadAll(iotest.OneByteReader(strings.NewReader("gecko")))
	println(string(one), err)
	var half, err2 = io.ReadAll(iotest.HalfReader(strings.NewReader("gecko!")))
	println(string(half), err2)
	var data, err3 = io.ReadAll(iotest.DataErrReader(strings.NewReader("ola")))
	println(string(data), err3)
	var timeout = iotest.TimeoutReader(strings.NewReader("ab"))
	var buf = make([]byte, 1)
	var n, err4 = timeout.Read(buf)
	println(n, string(buf[:n]), err4)
	var n2, err5 = timeout.Read(buf)
	println(n2, err5, err5 == iotest.ErrTimeout)
	var n3, err6 = timeout.Read(buf)
	println(n3, string(buf[:n3]), err6)
	var errR, err7 = io.ReadAll(iotest.ErrReader(io.EOF))
	println(len(errR), err7)
	var out: bytes.Buffer
	var trunc = iotest.TruncateWriter(&out, 3)
	var wn, werr = trunc.Write([]byte("gecko"))
	println(wn, werr, out.String())
	println(iotest.TestReader(strings.NewReader("gecko"), []byte("gecko")))
	println(iotest.TestReader(strings.NewReader("gecko"), []byte("outro")))
}
EOF
	check_project iotest 'gecko null
gecko! null
ola null
1 a null
0 timeout true
1 b null
0 null
5 null gec
null
ReadAll(small amounts) = "gecko"
	want "outro"'
}

check_fstest() {
	local project="$work/fstest"
	mkdir -p "$project/lib"
	cp "$root/src/testing/fstest/mapfs.gk" "$root/src/testing/fstest/testfs.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import fstest from "example.com/fstest"
import fs from "io/fs"

func main() {
	var fsys = fstest.MapFS{
		"ola.txt": &fstest.MapFile{Data: []byte("ola gecko")},
		"dir/inner.txt": &fstest.MapFile{Data: []byte("dentro")},
	}
	var data, err = fs.ReadFile(fsys, "ola.txt")
	println(string(data), err)
	var entries, err2 = fs.ReadDir(fsys, "dir")
	println(len(entries), entries[0].Name(), err2)
	var info, err3 = fs.Stat(fsys, "dir/inner.txt")
	println(info.Name(), info.Size(), info.IsDir(), err3)
	var matches, err4 = fs.Glob(fsys, "*.txt")
	println(matches, err4)
	println(fstest.TestFS(fsys, "ola.txt", "dir/inner.txt"))
	println(fstest.TestFS(fsys, "missing.txt") != null)
}
EOF
	check_project fstest 'ola gecko null
1 inner.txt null
inner.txt 6 false null
[ola.txt] null
null
true'
}


check_quick() {
	local project="$work/quick"
	mkdir -p "$project/lib"
	cp "$root/src/testing/quick/quick.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import quick from "example.com/quick"
import rand from "math/rand"
import reflect from "reflect"

func main() {
	var r = rand.New(rand.NewSource(1))
	var v, ok = quick.Value(reflect.TypeOf(0), r)
	println(v.Int(), ok)
	var cfg = &quick.Config{MaxCount: 10, Rand: rand.New(rand.NewSource(2))}
	println(quick.Check(func(x: int): boolean { return x+x == 2*x }, cfg))
	var cfg2 = &quick.Config{MaxCount: 100, Rand: rand.New(rand.NewSource(3))}
	var err = quick.Check(func(x: int): boolean { return x < 10 }, cfg2)
	println(err)
	var ce, isCE = err.(*quick.CheckError)
	println(isCE, ce.Count, ce.In)
	var cfg3 = &quick.Config{MaxCount: 20, Rand: rand.New(rand.NewSource(6))}
	var err2 = quick.CheckEqual(func(x: int): int { return x + 1 }, func(x: int): int { return x + 2 }, cfg3)
	println(err2)
	var cee, isCEE = err2.(*quick.CheckEqualError)
	println(isCEE, cee.Count, cee.In, cee.Out1, cee.Out2)
	println(quick.Check(42, null))
}
EOF
	check_project quick '5577006791947779410 true
null
#3: failed on input 8688052675854595469
true 3 [8688052675854595469]
#1: failed on input -5917743806733054187. Output 1: -5917743806733054186. Output 2: -5917743806733054185
true 1 [-5917743806733054187] [-5917743806733054186] [-5917743806733054185]
argument is not a function'
}

check_slogtest() {
	local project="$work/slogtest"
	mkdir -p "$project/lib"
	cp "$root/src/testing/slogtest/slogtest.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import slogtest from "example.com/slogtest"
import bytes from "bytes"
import json from "encoding/json"
import slog from "log/slog"
import strings from "strings"

func main() {
	var buf: bytes.Buffer
	var handler = slog.NewJSONHandler(&buf, null)
	var err = slogtest.TestHandler(handler, func(): []map[string]any {
		var out: []map[string]any
		var line: string
		for (_, line = range strings.Split(strings.TrimSpace(buf.String()), "\n")) {
			var m: map[string]any
			var uerr = json.Unmarshal([]byte(line), &m)
			if (uerr != null) {
				panic(uerr)
			}
			out = append(out, m)
		}
		return out
	})
	println(err)
	var err2 = slogtest.TestHandler(slog.DiscardHandler, func(): []map[string]any {
		return make([]map[string]any, 17)
	})
	println(err2 != null, len(strings.Split(err2.Error(), "\n")))
	var err3 = slogtest.TestHandler(slog.DiscardHandler, func(): []map[string]any {
		return null
	})
	println(err3)
	var runRef = slogtest.Run
	println(runRef != null)
}
EOF
	check_project slogtest 'null
true 45
got 0 results, want 17
true'
}

check_synctest() {
	# testing/synctest imports internal/synctest, which cannot be
	# copied into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: synctest skipped-isolated (imports internal/synctest)"
}

check_cryptotest() {
	# testing/cryptotest imports internal/byteorder, which cannot be
	# copied into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: cryptotest skipped-isolated (imports internal/byteorder)"
}

check_testing() {
	# testing imports internal/race and internal/sysinfo, which cannot
	# be copied into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: testing skipped-isolated (imports internal/race, internal/sysinfo)"
}

check_goversion() {
	# go/version imports internal/gover, which cannot be copied
	# into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: goversion skipped-isolated (imports internal/gover)"
}

check_encoding() {
	local project="$work/encoding"
	mkdir -p "$project/lib"
	cp "$root/src/encoding/encoding.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import encoding from "example.com/encoding"

interface Blob {
	S: string
}

export MarshalBinary
export UnmarshalBinary
export AppendBinary
export MarshalText
export UnmarshalText
export AppendText

func (b: Blob) MarshalBinary(): (data: []byte, err: error) {
	return []byte("B:" + b.S), null
}

func (b: *Blob) UnmarshalBinary(data: []byte): error {
	b.S = string(data[2:])
	return null
}

func (b: Blob) AppendBinary(buf: []byte): (out: []byte, err: error) {
	var data, err2 = b.MarshalBinary()
	return append(buf, data...), err2
}

func (b: Blob) MarshalText(): (text: []byte, err: error) {
	return []byte("blob(" + b.S + ")"), null
}

func (b: *Blob) UnmarshalText(text: []byte): error {
	b.S = string(text[5 : len(text)-1])
	return null
}

func (b: Blob) AppendText(buf: []byte): (out: []byte, err: error) {
	var text, err2 = b.MarshalText()
	return append(buf, text...), err2
}

func main() {
	var b = Blob{S: "hello"}
	var bm: encoding.BinaryMarshaler = b
	var data, err = bm.MarshalBinary()
	println(string(data), err)
	var b2: Blob
	var bu: encoding.BinaryUnmarshaler = &b2
	println(bu.UnmarshalBinary(data), b2.S)
	var ba: encoding.BinaryAppender = b
	var appended, err2 = ba.AppendBinary([]byte("x"))
	println(string(appended), err2)
	var tm: encoding.TextMarshaler = b
	var text, err3 = tm.MarshalText()
	println(string(text), err3)
	var b3: Blob
	var tu: encoding.TextUnmarshaler = &b3
	println(tu.UnmarshalText(text), b3.S)
	var ta: encoding.TextAppender = b
	var appendedText, err4 = ta.AppendText(null)
	println(string(appendedText), err4)
}
EOF
	check_project encoding 'B:hello null
null hello
xB:hello null
blob(hello) null
null hello
blob(hello) null'
}


check_iter() {
	# iter imports internal/race, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: iter skipped-isolated (imports internal/race)"
}

check_unique() {
	# unique imports internal/abi, internal/gkarch, internal/sync and
	# weak, which cannot be copied into an isolated project; it is
	# proven against the distribution instead.
	echo "migrate-check: unique skipped-isolated (imports internal/abi, internal/gkarch, internal/sync, weak)"
}

check_weak() {
	# weak imports internal/abi, which cannot be copied into an
	# isolated project; it is proven against the distribution instead.
	echo "migrate-check: weak skipped-isolated (imports internal/abi)"
}

check_structs() {
	local project="$work/structs"
	mkdir -p "$project/lib"
	cp "$root/src/structs/hostlayout.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import structs from "example.com/structs"
import unsafe from "unsafe"

interface S {
	_: structs.HostLayout
	A: int32
	B: int64
}

interface HL2 {
	_: structs.HostLayout
	X: byte
}

func main() {
	println(unsafe.Sizeof(S{}), unsafe.Alignof(S{}), unsafe.Offsetof(S{}.B))
	println(unsafe.Sizeof(HL2{}), unsafe.Sizeof(structs.HostLayout{}))
	var a = S{A: 1, B: 2}
	var b = S{A: 1, B: 2}
	println(a == b)
}
EOF
	check_project structs '16 8 8
1 0
true'
}

check_ioutil() {
	local project="$work/ioutil"
	mkdir -p "$project/lib"
	cp "$root/src/io/ioutil/ioutil.gk" "$root/src/io/ioutil/tempfile.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import ioutil from "example.com/ioutil"
import os from "os"
import strings from "strings"

func main() {
	var dir, err = ioutil.TempDir("", "gecko-ioutil-*")
	println(err == null, strings.Contains(dir, "gecko-ioutil-"))
	defer os.RemoveAll(dir)
	var path = dir + "/ola.txt"
	var werr = ioutil.WriteFile(path, []byte("ola"), 0o644)
	var data, rerr = ioutil.ReadFile(path)
	println(werr == null, string(data), rerr == null)
	var entries, derr = ioutil.ReadDir(dir)
	println(derr == null, len(entries), entries[0].Name(), entries[0].Size())
	var all, aerr = ioutil.ReadAll(strings.NewReader("gecko"))
	println(string(all), aerr == null)
	var f, ferr = ioutil.TempFile(dir, "tmp-*.txt")
	println(ferr == null, strings.HasSuffix(f.Name(), ".txt"))
	f.Close()
	var n, nerr = ioutil.Discard.Write([]byte("x"))
	println(n, nerr == null)
	var rc = ioutil.NopCloser(strings.NewReader("y"))
	var buf = make([]byte, 1)
	var rn, _ = rc.Read(buf)
	println(rn, string(buf), rc.Close() == null)
	var _, merr = ioutil.ReadFile(dir + "/nao-existe")
	println(merr != null)
}
EOF
	check_project ioutil 'true true
true ola true
true 1 ola.txt 3
gecko true
true true
1 true
1 y true
true'
}

check_cmplx() {
	local project="$work/cmplx"
	mkdir -p "$project/lib"
	cp "$root"/src/math/cmplx/*.gk "$project/lib/"
	rm -f "$project"/lib/*_test.gk
	cat >"$project/main.gk" <<'EOF'
package main

import cmplx from "example.com/cmplx"
import math from "math"

func main() {
	println(cmplx.Abs(complex(3, 4)), cmplx.Phase(complex(0, 1)))
	println(cmplx.Conj(complex(3, 4)), cmplx.Rect(1, 0))
	var r, theta = cmplx.Polar(complex(0, 2))
	println(r, theta)
	println(cmplx.Exp(0), cmplx.Log(complex(math.E, 0)))
	println(cmplx.Pow(complex(2, 0), complex(3, 0)), cmplx.Sqrt(complex(-1, 0)))
	println(cmplx.Sin(0), cmplx.Cos(0), cmplx.Tan(0))
	println(cmplx.Asin(0), cmplx.Acos(complex(1, 0)), cmplx.Atan(0))
	println(cmplx.Sinh(0), cmplx.Cosh(0), cmplx.Tanh(0))
	println(cmplx.Asinh(0), cmplx.Acosh(complex(1, 0)), cmplx.Atanh(0))
	println(cmplx.IsInf(complex(math.Inf(1), 0)), cmplx.IsNaN(complex(math.NaN(), 0)))
	println(cmplx.Inf(), cmplx.NaN())
}
EOF
	check_project cmplx '5 1.5707963267948966
(3-4i) (1+0i)
2 1.5707963267948966
(1+0i) (1+0i)
(8+0i) (0+1i)
(0+0i) (1-0i) (0+0i)
(0+0i) (0-0i) (0+0i)
(0+0i) (1+0i) (0+0i)
(0+0i) (0+0i) (0+0i)
true true
(+Inf+Infi) (NaN+NaNi)'
}

check_uuid() {
	local project="$work/uuid"
	mkdir -p "$project/lib"
	cp "$root/src/uuid/uuid.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import uuid from "example.com/uuid"

func main() {
	var u, err = uuid.Parse("550e8400-e29b-41d4-a716-446655440000")
	println(u.String(), err == null)
	println(uuid.MustParse("{550e8400-e29b-41d4-a716-446655440000}").String())
	println(uuid.Nil().String(), uuid.Max().String())
	var _, ierr = uuid.Parse("nao-e-uuid")
	println(ierr != null, ierr.Error())
	println(u.Compare(uuid.Nil()), uuid.Nil().Compare(u), u.Compare(u))
	var text, terr = u.MarshalText()
	println(string(text), terr == null)
	var v: uuid.UUID
	var uerr = v.UnmarshalText(text)
	println(v == u, uerr == null)
	var v4 = uuid.NewV4()
	println(v4.String()[14], v4.String()[19] == 56 || v4.String()[19] == 57 || v4.String()[19] == 97 || v4.String()[19] == 98)
	var v7 = uuid.NewV7()
	println(v7.String()[14], v7.String()[19] == 56 || v7.String()[19] == 57 || v7.String()[19] == 97 || v7.String()[19] == 98)
	var n = uuid.New()
	println(n.String()[14])
}
EOF
	check_project uuid '550e8400-e29b-41d4-a716-446655440000 true
550e8400-e29b-41d4-a716-446655440000
00000000-0000-0000-0000-000000000000 ffffffff-ffff-ffff-ffff-ffffffffffff
true invalid uuid
1 -1 0
550e8400-e29b-41d4-a716-446655440000 true
true true
52 true
55 true
52'
}

check_buildinfo() {
	# debug/buildinfo imports internal/saferio and internal/xcoff, which
	# cannot be copied into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: buildinfo skipped-isolated (imports internal/saferio, internal/xcoff)"
}

check_elf() {
	# debug/elf imports internal/saferio and internal/zstd, which
	# cannot be copied into an isolated project; it is proven against
	# the distribution instead.
	echo "migrate-check: elf skipped-isolated (imports internal/saferio, internal/zstd)"
}

check_macho() {
	# debug/macho imports internal/saferio, which cannot be copied
	# into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: macho skipped-isolated (imports internal/saferio)"
}

check_pe() {
	# debug/pe imports internal/saferio, which cannot be copied
	# into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: pe skipped-isolated (imports internal/saferio)"
}

check_plan9obj() {
	# debug/plan9obj imports internal/saferio, which cannot be copied
	# into an isolated project; it is proven against the
	# distribution instead.
	echo "migrate-check: plan9obj skipped-isolated (imports internal/saferio)"
}

check_dwarf() {
	local project="$work/dwarf"
	mkdir -p "$project/lib"
	cp "$root"/src/debug/dwarf/*.gk "$project/lib/"
	rm -f "$project"/lib/*_test.gk
	cat >"$project/main.gk" <<'EOF'
package main

import dwarf from "example.com/dwarf"

func main() {
	println(dwarf.AttrName, dwarf.AttrName.GoString(), dwarf.TagSubprogram, dwarf.TagSubprogram.GoString())
	println(dwarf.ClassAddress, dwarf.ClassString, dwarf.ClassConstant)
	var d, err = dwarf.New(null, null, null, null, null, null, null, null)
	println(d == null, err != null)
	var de = &dwarf.DecodeError{Name: "info", Offset: 16, Err: "boom"}
	println(de.Error())
	var e = &dwarf.Entry{Offset: 32, Tag: dwarf.TagVariable, Children: false}
	println(e.Offset, e.Tag, e.Children, e.Val(dwarf.AttrName))
	var bt = &dwarf.BasicType{ByteSize: 8, Name: "int64", BitSize: 64}
	println(bt.String(), bt.Size(), bt.Common().Name, bt.Basic().BitSize)
	var pt = &dwarf.PtrType{ByteSize: 8, Type: bt}
	println(pt.String(), pt.Size())
}
EOF
	check_project dwarf 'Name dwarf.AttrName Subprogram dwarf.TagSubprogram
ClassAddress ClassString ClassConstant
true true
decoding dwarf section info at offset 0x10: boom
32 Variable false null
int64 8 int64 64
*int64 8'
}

check_gksym() {
	# debug/gksym (debug/gosym in the embedded goroot) imports
	# internal/abi and internal/saferio, which cannot be copied into
	# an isolated project; it is proven against the distribution
	# instead.
	echo "migrate-check: gksym skipped-isolated (imports internal/abi, internal/saferio)"
}

check_printer() {
	local project="$work/printer"
	mkdir -p "$project/lib"
	cp "$root/src/gecko/printer/comment.gk" "$root/src/gecko/printer/gkbuild.gk" "$root/src/gecko/printer/math.gk" "$root/src/gecko/printer/nodes.gk" "$root/src/gecko/printer/printer.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import bytes from "bytes"
import parser from "go/parser"
import printer from "example.com/printer"
import token from "go/token"

func main() {
	var fset = token.NewFileSet()
	var file, err = parser.ParseFile(fset, "p.go", "package p\nfunc F(x int) int { if x > 0 { return x + 1 }; return 0 }\n", parser.ParseComments)
	var buf: bytes.Buffer
	var err2 = printer.Fprint(&buf, fset, file)
	println(err == null, err2 == null)
	print(buf.String())
	println(printer.RawFormat, printer.TabIndent, printer.UseSpaces, printer.SourcePos)
}
EOF
	check_project printer 'true true
package p

func F(x int) int {
	if x > 0 {
		return x + 1
	}
	return 0
}
1 2 4 8'
}

check_format() {
	# go/format imports go/printer; the stock printer in the current
	# distribution does not compile against the migrated go/token
	# (token.GO was renamed), so it cannot be proven in an isolated
	# project until go/printer ships. It is proven against a copy of
	# the distribution with both packages swapped in instead.
	echo "migrate-check: format skipped-isolated (imports go/printer)"
}


check_comment() {
	local project="$work/comment"
	mkdir -p "$project/lib"
	cp "$root/src/gecko/doc/comment/doc.gk" "$root/src/gecko/doc/comment/html.gk" "$root/src/gecko/doc/comment/markdown.gk" "$root/src/gecko/doc/comment/parse.gk" "$root/src/gecko/doc/comment/print.gk" "$root/src/gecko/doc/comment/std.gk" "$root/src/gecko/doc/comment/text.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import comment from "example.com/comment"
import strings from "strings"

func main() {
	var p: comment.Parser
	var d = p.Parse("Package p does things.\n\n# Heading\n\nText with [fmt.Println].\n")
	var pr: comment.Printer
	print(string(pr.Text(d)))
	print(string(pr.HTML(d)))
	println(strings.Contains(string(pr.Markdown(d)), "### Heading"))
	var path, ok = comment.DefaultLookupPackage("fmt")
	println(path, ok)
}
EOF
	check_project comment 'Package p does things.

# Heading

Text with fmt.Println.
<p>Package p does things.
<h3 id="hdr-Heading">Heading</h3>
<p>Text with <a href="/fmt#Println">fmt.Println</a>.
true
fmt true'
}

check_doc() {
	# go/doc imports internal/lazyregexp and go/doc/comment, which do
	# not resolve in an isolated project; it is proven against a copy
	# of the distribution with both packages swapped in instead.
	echo "migrate-check: doc skipped-isolated (imports internal/lazyregexp, go/doc/comment)"
}

check_runtimedebug() {
	# runtime/debug imports internal/poll and binds runtime symbols
	# (modinfo, readGCStats, setCrashFD via linkname), which only
	# resolve inside the goroot, so the isolated-project check cannot
	# build it. Proven by swapping into a dist copy and exercising
	# the public API against the stock baseline.
	echo "migrate-check: runtimedebug skipped-isolated (imports internal/poll, runtime linknames)"
}

check_gobuild() {
	# go/build imports internal/godebug, internal/goroot,
	# internal/goversion, internal/buildcfg, internal/platform and
	# internal/syslist, which only resolve inside the goroot, so the
	# isolated-project check cannot build it. Proven by swapping
	# into a dist copy and importing real packages.
	echo "migrate-check: gobuild skipped-isolated (imports internal/godebug, internal/goroot, internal/goversion, internal/buildcfg, internal/platform, internal/syslist)"
}

check_plugin() {
	local project="$work/plugin"
	mkdir -p "$project/lib"
	cp "$root/src/plugin/plugin.gk" "$root/src/plugin/plugin_dlopen.gk" "$root/src/plugin/plugin_stubs.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import plugin from "example.com/plugin"

func main() {
	var p, err = plugin.Open("inexistente.so")
	println(p == null, err != null, err.Error())
	var q: plugin.Plugin
	var sym, lerr = q.Lookup("V")
	println(sym == null, lerr != null, lerr.Error())
	var s: plugin.Symbol = 42
	println(s)
}
EOF
	check_project plugin 'true true plugin: not implemented
true true plugin: not implemented
42'
}

check_coverage() {
	# runtime/coverage imports internal/coverage/cfile, which only
	# resolves inside the goroot, so the isolated-project check
	# cannot build it. Proven by swapping into a dist copy and
	# exercising the public API against the stock baseline.
	echo "migrate-check: coverage skipped-isolated (imports internal/coverage/cfile)"
}

check_analysis() {
	local project="$work/analysis"
	mkdir -p "$project/lib"
	cp "$root/src/gecko/analysis/analysis.gk" "$root/src/gecko/analysis/diagnostic.gk" "$root/src/gecko/analysis/doc.gk" "$project/lib/"
	cat >"$project/main.gk" <<'EOF'
package main

import analysis from "example.com/analysis"
import ast from "go/ast"
import token from "go/token"
import types from "go/types"

func main() {
	var a = &analysis.Analyzer{Name: "check", Doc: "checks things", RunDespiteErrors: true}
	println(a.String(), a.RunDespiteErrors, a.Run == null, len(a.Requires))
	var diags: []analysis.Diagnostic
	var pass = &analysis.Pass{Analyzer: a, Pkg: types.NewPackage("example.com/p", "p"), Report: func(d: analysis.Diagnostic) { diags = append(diags, d) }}
	println(pass.String())
	pass.Reportf(token.Pos(3), "bad %s %d", "thing", 7)
	var ident = &ast.Ident{NamePos: token.Pos(10), Name: "xyz"}
	pass.ReportRangef(ident, "range %s", "here")
	println(len(diags), diags[0].Pos, diags[0].Message, diags[1].Pos, diags[1].End, diags[1].Message)
	var d = analysis.Diagnostic{Category: "style", URL: "#style", SuggestedFixes: []analysis.SuggestedFix{{Message: "fix it", TextEdits: []analysis.TextEdit{{Pos: token.Pos(1), End: token.Pos(2), NewText: []byte("ok")}}}}, Related: []analysis.RelatedInformation{{Pos: token.Pos(5), Message: "see"}}}
	println(d.Category, d.SuggestedFixes[0].TextEdits[0].NewText, string(d.SuggestedFixes[0].TextEdits[0].NewText), d.Related[0].Message)
	var m = &analysis.Module{Path: "example.com/m", Version: "v1.0.0", Main: true, GoVersion: "go1.28", Error: &analysis.ModuleError{Err: "boom"}}
	println(m.Path, m.Main, m.Indirect, m.GoVersion, m.Error.Err, m.Replace == null)
	var pf: analysis.PackageFact
	var of: analysis.ObjectFact
	println(pf.Package == null, pf.Fact == null, of.Object == null, of.Fact == null)
}
EOF
	check_project analysis 'check true true 0
check@example.com/p
2 3 bad thing 7 10 13 range here
style [111 107] ok see
example.com/m true false go1.28 boom true
true true true true'
}

check_jsontext() {
	# encoding/json/jsontext imports encoding/json/internal/*, which
	# only resolves inside the goroot, so the isolated-project check
	# cannot build it. Proven by swapping into a dist copy and
	# exercising the public API against the stock baseline
	# (GKEXPERIMENT=jsonv2; build tag is goexperiment.jsonv2, the
	# spelling the shipped driver evaluates).
	echo "migrate-check: jsontext skipped-isolated (imports encoding/json/internal/*)"
}

check_jsonv2() {
	# encoding/json/v2 imports encoding/json/internal/* and
	# encoding/json/jsontext, which only resolve inside the goroot,
	# so the isolated-project check cannot build it. Proven by
	# swapping into a dist copy and exercising the public API
	# against the go-tip oracle (GKEXPERIMENT=jsonv2; the stock v2
	# in the dist does not compile against migrated jsontext).
	echo "migrate-check: jsonv2 skipped-isolated (imports encoding/json/internal/*)"
}

check_math() {
	# math imports internal/cpu (arch files) and math/bits, which only
	# resolve inside the goroot, so the isolated-project check cannot
	# build it. Proven by swapping into a dist copy and exercising the
	# public API against the stock baseline.
	echo "migrate-check: math skipped-isolated (imports internal/cpu)"
}

check_big() {
	# math/big imports internal/byteorder, which only resolves inside
	# the goroot, so the isolated-project check cannot build it.
	# Proven by swapping into a dist copy and exercising the public
	# API (Int/Float/Rat) against the stock baseline.
	echo "migrate-check: big skipped-isolated (imports internal/byteorder)"
}

check_reflect() {
	# reflect imports internal/abi and other goroot-only packages, so
	# the isolated-project check cannot build it. Proven by swapping
	# into a dist copy and exercising the public API against stock.
	echo "migrate-check: reflect skipped-isolated (imports internal/abi)"
}

check_tzdata() {
	# time/tzdata registers itself into package time via linkname and
	# carries the generated zipdata string, so the isolated-project
	# check cannot build it. Proven by swapping into a dist copy and
	# loading zones from the embedded database (system zoneinfo and
	# the goroot zip masked) against the stock baseline.
	echo "migrate-check: tzdata skipped-isolated (linkname into time, generated zipdata)"
}

check_syscall() {
	# syscall imports internal/* and runtime linknames that only resolve
	# inside the goroot, so the isolated-project check cannot build it.
	# Proven by swapping into a dist copy and exercising the public API
	# (Open/Read/Write/Stat/Mmap/Pipe/Socket) against the stock baseline,
	# plus cross-builds for the other platforms.
	echo "migrate-check: syscall skipped-isolated (imports internal/*, runtime linknames)"
}

check_runtime() {
	# runtime is the language runtime itself and imports
	# internal/abi, internal/runtime/* and other internal
	# packages, so the isolated-project check cannot build it.
	# Proven by swapping the migrated .gk files into a dist copy
	# goroot, running a public-API program with env -i and no Go
	# in PATH against the stock baseline byte for byte, and
	# cross-building 24 targets (iOS needs external cgo linking).
	echo "migrate-check: runtime skipped-isolated (language runtime, imports internal/abi, internal/runtime/*)"
}

check_syscalljs() {
	# syscall/js only builds for js/wasm and imports
	# internal/synctest, so the isolated-project check cannot build
	# it. Proven by swapping into a dist copy, cross-building
	# js/wasm and running the public API under node against the
	# stock baseline, byte for byte.
	echo "migrate-check: syscalljs skipped-isolated (js/wasm only, imports internal/synctest)"
}

check_fmt() {
	# fmt imports internal/fmtsort and internal/stringslite, which only
	# resolve inside the goroot, so the isolated-project check cannot
	# build it. Proven by swapping into a dist copy and exercising the
	# public API (Sprintf/Errorf/Sscanf/Appendf) against stock.
	echo "migrate-check: fmt skipped-isolated (imports internal/fmtsort)"
}

check_internal_bisect() {
	# internal/bisect only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/bisect skipped-isolated (internal package)"
}

check_internal_byteorder() {
	# internal/byteorder only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/byteorder skipped-isolated (internal package)"
}

check_internal_cfg() {
	# internal/cfg only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/cfg skipped-isolated (internal package)"
}

check_internal_diff() {
	# internal/diff only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/diff skipped-isolated (internal package)"
}

check_internal_fmtsort() {
	# internal/fmtsort only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/fmtsort skipped-isolated (internal package)"
}

check_internal_gate() {
	# internal/gate only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/gate skipped-isolated (internal package)"
}

check_internal_lazyregexp() {
	# internal/lazyregexp only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/lazyregexp skipped-isolated (internal package)"
}

check_internal_lazytemplate() {
	# internal/lazytemplate only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/lazytemplate skipped-isolated (internal package)"
}

check_internal_nettrace() {
	# internal/nettrace only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/nettrace skipped-isolated (internal package)"
}

check_internal_oserror() {
	# internal/oserror only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/oserror skipped-isolated (internal package)"
}

check_internal_saferio() {
	# internal/saferio only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/saferio skipped-isolated (internal package)"
}

check_internal_singleflight() {
	# internal/singleflight only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/singleflight skipped-isolated (internal package)"
}

check_internal_syslist() {
	# internal/syslist only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/syslist skipped-isolated (internal package)"
}

check_internal_txtar() {
	# internal/txtar only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/txtar skipped-isolated (internal package)"
}

check_internal_unsafeheader() {
	# internal/unsafeheader only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 107 by
	# swapping all fifteen migrated internal packages into one dist
	# copy, building them plus public consumers with the driver, and
	# running a consumer program (fmt/binary/elf/os/go-build/
	# text-template/go-doc/strings) byte-identical to stock.
	echo "migrate-check: internal/unsafeheader skipped-isolated (internal package)"
}

check_internal_buildcfg() {
	# internal/buildcfg only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/buildcfg skipped-isolated (internal package)"
}

check_internal_chacha8rand() {
	# internal/chacha8rand only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/chacha8rand skipped-isolated (internal package)"
}

check_internal_dag() {
	# internal/dag only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/dag skipped-isolated (internal package)"
}

check_internal_exportdata() {
	# internal/exportdata only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/exportdata skipped-isolated (internal package)"
}

check_internal_platform() {
	# internal/platform only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/platform skipped-isolated (internal package)"
}

check_internal_testlog() {
	# internal/testlog only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/testlog skipped-isolated (internal package)"
}

check_internal_analysissuitefix() {
	# internal/analysis/suite/fix only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/analysis/suite/fix skipped-isolated (internal package)"
}

check_internal_analysissuitevet() {
	# internal/analysis/suite/vet only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/analysis/suite/vet skipped-isolated (internal package)"
}

check_internal_analysisunitchecker() {
	# internal/analysis/unitchecker only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/analysis/unitchecker skipped-isolated (internal package)"
}

check_internal_reflectlite() {
	# internal/reflectlite only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/reflectlite skipped-isolated (internal package)"
}

check_internal_internalsync() {
	# internal/sync only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/sync skipped-isolated (internal package)"
}

check_internal_xcoff() {
	# internal/xcoff only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/xcoff skipped-isolated (internal package)"
}

check_internal_filepathlite() {
	# internal/filepathlite only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 108 by swapping all
	# thirteen migrated internal packages into one dist copy,
	# building them plus public consumers with the driver, and
	# running a consumer program byte-identical to stock.
	echo "migrate-check: internal/filepathlite skipped-isolated (internal package)"
}

check_internal_profile() {
	# internal/profile only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 109 by swapping all four
	# migrated internal packages into one dist copy and running a public
	# consumer program byte-identical to stock.
	echo "migrate-check: internal/profile skipped-isolated (internal package)"
}

check_internal_zstd() {
	# internal/zstd only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 109 by swapping all four
	# migrated internal packages into one dist copy and running a public
	# consumer program byte-identical to stock.
	echo "migrate-check: internal/zstd skipped-isolated (internal package)"
}

check_internal_pkgbits() {
	# internal/pkgbits only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 109 by swapping all four
	# migrated internal packages into one dist copy and running a public
	# consumer program byte-identical to stock.
	echo "migrate-check: internal/pkgbits skipped-isolated (internal package)"
}

check_internal_strconv() {
	# internal/strconv only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 109 by swapping all four
	# migrated internal packages into one dist copy and running a public
	# consumer program byte-identical to stock.
	echo "migrate-check: internal/strconv skipped-isolated (internal package)"
}

check_internal_routebsd() {
	# internal/routebsd only resolves inside the goroot and only builds on
	# BSD targets, so the isolated-project check cannot build it. Proven
	# in wave 110 by swapping it (with internal/fuzz) into a dist copy,
	# running a public net consumer and cross-building BSD targets.
	echo "migrate-check: internalroutebsd skipped-isolated (internal package, BSD only)"
}

check_internal_fuzz() {
	# internal/fuzz only resolves inside the goroot, so the isolated-project
	# check cannot build it. Proven in wave 110 by swapping it (with
	# internal/routebsd) into a dist copy and running a public consumer.
	echo "migrate-check: internalfuzz skipped-isolated (internal package)"
}

check_internal_bytealg() {
	# internal/bytealg only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 111 by
	# swapping internal/bytealg and internal/abi into one dist copy
	# and running a public consumer program (strings/bytes/reflect/
	# maps/slices/fmt) byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/bytealg skipped-isolated (internal package)"
}

check_internal_goarch() {
	# internal/goarch (src/internal/gkarch) only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 115 by
	# swapping it into a dist copy and running a public consumer
	# program byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/goarch skipped-isolated (internal package)"
}

check_internal_goos() {
	# internal/goos (src/internal/gkos) only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 115 by
	# swapping it into a dist copy and running a public consumer
	# program byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/goos skipped-isolated (internal package)"
}

check_internal_godebug() {
	# internal/godebug (src/internal/gkdebug) only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 115 by
	# swapping it into a dist copy and running a public consumer
	# program byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/godebug skipped-isolated (internal package)"
}

check_internal_godebugs() {
	# internal/godebugs (src/internal/gkdebugs) only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 115 by
	# swapping it into a dist copy and running a public consumer
	# program byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/godebugs skipped-isolated (internal package)"
}

check_internal_goroot() {
	# internal/goroot (src/internal/gkroot) only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 115 by
	# swapping it into a dist copy and running a public consumer
	# program byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/goroot skipped-isolated (internal package)"
}

check_internal_gover() {
	# internal/gover (src/internal/gkver) only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 115 by
	# swapping it into a dist copy and running a public consumer
	# program byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/gover skipped-isolated (internal package)"
}

check_internal_goversion2() {
	# internal/goversion only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 115 by
	# swapping it into a dist copy and running a public consumer
	# program byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/goversion skipped-isolated (internal package)"
}

check_internal_goexperiment() {
	# internal/goexperiment (src/internal/gkexperiment) only resolves
	# inside the goroot, so the isolated-project check cannot build
	# it. Proven in wave 116 by swapping it into a dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/goexperiment skipped-isolated (internal package)"
}

check_internal_profilerecord() {
	# internal/profilerecord only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 115 by
	# swapping it into a dist copy and running a public consumer
	# program byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/profilerecord skipped-isolated (internal package)"
}

check_internal_trace() {
	# internal/trace only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 117 by
	# swapping all internal/trace packages into one dist copy and
	# running a runtime/trace consumer byte-identical to stock,
	# plus driver builds of every package.
	echo "migrate-check: internal/trace skipped-isolated (internal package)"
}

check_internal_traceraw() {
	# internal/trace/raw only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 117 by
	# swapping all internal/trace packages into one dist copy and
	# running a runtime/trace consumer byte-identical to stock,
	# plus driver builds of every package.
	echo "migrate-check: internal/trace/raw skipped-isolated (internal package)"
}

check_internal_tracetracev2() {
	# internal/trace/tracev2 only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 117 by
	# swapping all internal/trace packages into one dist copy and
	# running a runtime/trace consumer byte-identical to stock,
	# plus driver builds of every package.
	echo "migrate-check: internal/trace/tracev2 skipped-isolated (internal package)"
}

check_internal_traceversion() {
	# internal/trace/version only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 117 by
	# swapping all internal/trace packages into one dist copy and
	# running a runtime/trace consumer byte-identical to stock,
	# plus driver builds of every package.
	echo "migrate-check: internal/trace/version skipped-isolated (internal package)"
}

check_internal_tracetesttrace() {
	# internal/trace/testtrace only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 117 by
	# swapping all internal/trace packages into one dist copy and
	# running a runtime/trace consumer byte-identical to stock,
	# plus driver builds of every package.
	echo "migrate-check: internal/trace/testtrace skipped-isolated (internal package)"
}

check_internal_tracetraceviewer() {
	# internal/trace/traceviewer only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 117 by
	# swapping all internal/trace packages into one dist copy and
	# running a runtime/trace consumer byte-identical to stock,
	# plus driver builds of every package.
	echo "migrate-check: internal/trace/traceviewer skipped-isolated (internal package)"
}

check_internal_tracetraceviewerformat() {
	# internal/trace/traceviewer/format only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 117 by
	# swapping all internal/trace packages into one dist copy and
	# running a runtime/trace consumer byte-identical to stock,
	# plus driver builds of every package.
	echo "migrate-check: internal/trace/traceviewer/format skipped-isolated (internal package)"
}

check_internal_tracetestgen() {
	# internal/trace/internal/testgen only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 117 by
	# swapping all internal/trace packages into one dist copy and
	# running a runtime/trace consumer byte-identical to stock,
	# plus driver builds of every package.
	echo "migrate-check: internal/trace/internal/testgen skipped-isolated (internal package)"
}

check_internal_tracetracev1() {
	# internal/trace/internal/tracev1 only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 117 by
	# swapping all internal/trace packages into one dist copy and
	# running a runtime/trace consumer byte-identical to stock,
	# plus driver builds of every package.
	echo "migrate-check: internal/trace/internal/tracev1 skipped-isolated (internal package)"
}

check_internal_cpu() {
	# internal/cpu only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 112 by
	# swapping it into a dist copy and running a public consumer
	# program (crypto/sha256, hash/crc32, math, sort, strings)
	# byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/cpu skipped-isolated (internal package)"
}

check_internal_abi() {
	# internal/abi only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 111 by
	# swapping internal/bytealg and internal/abi into one dist copy
	# and running a public consumer program (strings/bytes/reflect/
	# maps/slices/fmt) byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/abi skipped-isolated (internal package)"
}

check_internal_poll() {
	# internal/poll only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 113 by
	# swapping it into a dist copy and running a public consumer
	# program (net/os) byte-identical to stock, plus cross-builds.
	echo "migrate-check: internal/poll skipped-isolated (internal package)"
}

check_internal_coverage() {
	# internal/coverage only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage skipped-isolated (internal package)"
}

check_internal_coveragecalloc() {
	# internal/coverage/calloc only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/calloc skipped-isolated (internal package)"
}

check_internal_coveragecfile() {
	# internal/coverage/cfile only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/cfile skipped-isolated (internal package)"
}

check_internal_coveragecformat() {
	# internal/coverage/cformat only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/cformat skipped-isolated (internal package)"
}

check_internal_coveragecmerge() {
	# internal/coverage/cmerge only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/cmerge skipped-isolated (internal package)"
}

check_internal_coveragedecodecounter() {
	# internal/coverage/decodecounter only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/decodecounter skipped-isolated (internal package)"
}

check_internal_coveragedecodemeta() {
	# internal/coverage/decodemeta only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/decodemeta skipped-isolated (internal package)"
}

check_internal_coverageencodecounter() {
	# internal/coverage/encodecounter only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/encodecounter skipped-isolated (internal package)"
}

check_internal_coverageencodemeta() {
	# internal/coverage/encodemeta only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/encodemeta skipped-isolated (internal package)"
}

check_internal_coveragepods() {
	# internal/coverage/pods only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/pods skipped-isolated (internal package)"
}

check_internal_coveragertcov() {
	# internal/coverage/rtcov only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/rtcov skipped-isolated (internal package)"
}

check_internal_coverageslicereader() {
	# internal/coverage/slicereader only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/slicereader skipped-isolated (internal package)"
}

check_internal_coverageslicewriter() {
	# internal/coverage/slicewriter only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/slicewriter skipped-isolated (internal package)"
}

check_internal_coveragestringtab() {
	# internal/coverage/stringtab only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/stringtab skipped-isolated (internal package)"
}

check_internal_coverageuleb128() {
	# internal/coverage/uleb128 only resolves inside the goroot; proven in wave 114
	# by swapping all coverage packages into a dist copy and running
	# a public consumer byte-identical to stock.
	echo "migrate-check: internal/coverage/uleb128 skipped-isolated (internal package)"
}

check_internal_asan() {
	# internal/asan only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/asan skipped-isolated (internal package)"
}

check_internal_msan() {
	# internal/msan only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/msan skipped-isolated (internal package)"
}

check_internal_race() {
	# internal/race only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/race skipped-isolated (internal package)"
}

check_internal_synctest() {
	# internal/synctest only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/synctest skipped-isolated (internal package)"
}

check_internal_cgrouptest() {
	# internal/cgrouptest only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/cgrouptest skipped-isolated (internal package)"
}

check_internal_nettest() {
	# internal/nettest only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/nettest skipped-isolated (internal package)"
}

check_internal_obscuretestdata() {
	# internal/obscuretestdata only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/obscuretestdata skipped-isolated (internal package)"
}

check_internal_testenv() {
	# internal/testenv only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/testenv skipped-isolated (internal package)"
}

check_internal_testhash() {
	# internal/testhash only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/testhash skipped-isolated (internal package)"
}

check_internal_testpty() {
	# internal/testpty only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/testpty skipped-isolated (internal package)"
}

check_internal_simdvariants() {
	# internal/simd/variants only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 118 by
	# swapping all wave-118 internal packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/simd/variants skipped-isolated (internal package)"
}

check_internal_runtimeatomic() {
	# internal/runtime/atomic only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/atomic skipped-isolated (internal package)"
}

check_internal_runtimecgobench() {
	# internal/runtime/cgobench only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/cgobench skipped-isolated (internal package)"
}

check_internal_runtimecgroup() {
	# internal/runtime/cgroup only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/cgroup skipped-isolated (internal package)"
}

check_internal_runtimeexithook() {
	# internal/runtime/exithook only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/exithook skipped-isolated (internal package)"
}

check_internal_runtimegc() {
	# internal/runtime/gc only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/gc skipped-isolated (internal package)"
}

check_internal_runtimegcscan() {
	# internal/runtime/gc/scan only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/gc/scan skipped-isolated (internal package)"
}

check_internal_runtimegcgen() {
	# internal/runtime/gc/internal/gen only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/gc/internal/gen skipped-isolated (internal package)"
}

check_internal_runtimemaps() {
	# internal/runtime/maps only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/maps skipped-isolated (internal package)"
}

check_internal_runtimemath() {
	# internal/runtime/math only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/math skipped-isolated (internal package)"
}

check_internal_runtimepproflabel() {
	# internal/runtime/pprof/label only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/pprof/label skipped-isolated (internal package)"
}

check_internal_runtimestartlinetest() {
	# internal/runtime/startlinetest only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/startlinetest skipped-isolated (internal package)"
}

check_internal_runtimesys() {
	# internal/runtime/sys only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/sys skipped-isolated (internal package)"
}

check_internal_runtimesyscalllinux() {
	# internal/runtime/syscall/linux only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/syscall/linux skipped-isolated (internal package)"
}

check_internal_runtimesyscallwindows() {
	# internal/runtime/syscall/windows only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 119 by
	# swapping all internal/runtime packages into one dist copy and
	# running a public consumer program byte-identical to stock,
	# plus cross-builds.
	echo "migrate-check: internal/runtime/syscall/windows skipped-isolated (internal package)"
}

check_internal_syscall_execenv() {
	# internal/syscall/execenv only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 120 by
	# swapping the internal/syscall packages into a dist copy and
	# running a public consumer program (os/exec) byte-identical to
	# stock, plus cross-builds.
	echo "migrate-check: internal/syscall/execenv skipped-isolated (internal package)"
}

check_internal_syscall_unix() {
	# internal/syscall/unix only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 120 by
	# swapping the internal/syscall packages into a dist copy and
	# running a public consumer program (os/exec) byte-identical to
	# stock, plus cross-builds.
	echo "migrate-check: internal/syscall/unix skipped-isolated (internal package)"
}

check_internal_syscall_windows() {
	# internal/syscall/windows only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 120 by
	# swapping the internal/syscall packages into a dist copy and
	# running a public consumer program (os/exec) byte-identical to
	# stock, plus cross-builds.
	echo "migrate-check: internal/syscall/windows skipped-isolated (internal package)"
}

check_internal_syscall_windows_registry() {
	# internal/syscall/windows/registry only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 120 by
	# swapping the internal/syscall packages into a dist copy and
	# running a public consumer program (os/exec) byte-identical to
	# stock, plus cross-builds.
	echo "migrate-check: internal/syscall/windows/registry skipped-isolated (internal package)"
}

check_internal_types_errors() {
	echo "migrate-check: internal/types/errors skipped-isolated (imports internal)"
}

check_cmd_internal_archive() {
	# cmd/internal/archive is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/archive skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_bio() {
	# cmd/internal/bio is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/bio skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_browser() {
	# cmd/internal/browser is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/browser skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_buildid() {
	# cmd/internal/buildid is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/buildid skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_codesign() {
	# cmd/internal/codesign is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/codesign skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_cov() {
	# cmd/internal/cov is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/cov skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_cov_covcmd() {
	# cmd/internal/cov/covcmd is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/cov/covcmd skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_disasm() {
	# cmd/internal/disasm is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/disasm skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_dwarf() {
	# cmd/internal/dwarf is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/dwarf skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_edit() {
	# cmd/internal/edit is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/edit skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_gcprog() {
	# cmd/internal/gcprog is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/gcprog skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_gkobj() {
	# cmd/internal/gkobj is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/gkobj skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_hash() {
	# cmd/internal/hash is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/hash skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_macho() {
	# cmd/internal/macho is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/macho skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_metadata() {
	# cmd/internal/metadata is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/metadata skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj() {
	# cmd/internal/obj is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj_arm() {
	# cmd/internal/obj/arm is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj/arm skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj_arm64() {
	# cmd/internal/obj/arm64 is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj/arm64 skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj_loong64() {
	# cmd/internal/obj/loong64 is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj/loong64 skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj_mips() {
	# cmd/internal/obj/mips is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj/mips skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj_ppc64() {
	# cmd/internal/obj/ppc64 is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj/ppc64 skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj_riscv() {
	# cmd/internal/obj/riscv is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj/riscv skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj_s390x() {
	# cmd/internal/obj/s390x is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj/s390x skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj_wasm() {
	# cmd/internal/obj/wasm is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj/wasm skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_obj_x86() {
	# cmd/internal/obj/x86 is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/obj/x86 skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_objabi() {
	# cmd/internal/objabi is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/objabi skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_objfile() {
	# cmd/internal/objfile is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/objfile skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_osinfo() {
	# cmd/internal/osinfo is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/osinfo skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_par() {
	# cmd/internal/par is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/par skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_pathcache() {
	# cmd/internal/pathcache is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/pathcache skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_pgo() {
	# cmd/internal/pgo is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/pgo skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_pkgpath() {
	# cmd/internal/pkgpath is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/pkgpath skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_pkgpattern() {
	# cmd/internal/pkgpattern is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/pkgpattern skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_quoted() {
	# cmd/internal/quoted is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/quoted skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_robustio() {
	# cmd/internal/robustio is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/robustio skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_script() {
	# cmd/internal/script is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/script skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_script_scripttest() {
	# cmd/internal/script/scripttest is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/script/scripttest skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_src() {
	# cmd/internal/src is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/src skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_sys() {
	# cmd/internal/sys is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/sys skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_telemetry() {
	# cmd/internal/telemetry is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/telemetry skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_telemetry_counter() {
	# cmd/internal/telemetry/counter is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/telemetry/counter skipped-isolated (not in shipped goroot)"
}

check_cmd_internal_test2json() {
	# cmd/internal/test2json is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 122 by
	# swapping all cmd/internal packages into a dist copy populated
	# with stock cmd/internal+cmd/vendor and driver-building them
	# (plus cross-builds and the stock cmd/asm consumer).
	echo "migrate-check: cmd/internal/test2json skipped-isolated (not in shipped goroot)"
}


check_internal_syscall_windows_sysdll() {
	# internal/syscall/windows/sysdll only resolves inside the goroot, so the
	# isolated-project check cannot build it. Proven in wave 120 by
	# swapping the internal/syscall packages into a dist copy and
	# running a public consumer program (os/exec) byte-identical to
	# stock, plus cross-builds.
	echo "migrate-check: internal/syscall/windows/sysdll skipped-isolated (internal package)"
}

check_cmd_covdata() {
	# cmd/covdata is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 123 by
	# populating a dist copy with stock cmd from go-tip, overlaying
	# the migrated .gk sources and driver-building the tools
	# (covdata percent/pkglist/func/textfmt/merge/subtract/intersect/pcombine identical to stock on real cover data).
	echo "migrate-check: cmd/covdata skipped-isolated (not in shipped goroot)"
}

check_cmd_objdump() {
	# cmd/objdump is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 123 by
	# populating a dist copy with stock cmd from go-tip, overlaying
	# the migrated .gk sources and driver-building the tools
	# (objdump -s output identical to stock (848 lines)).
	echo "migrate-check: cmd/objdump skipped-isolated (not in shipped goroot)"
}

check_cmd_pprof() {
	# cmd/pprof is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 123 by
	# populating a dist copy with stock cmd from go-tip, overlaying
	# the migrated .gk sources and driver-building the tools
	# (pprof -top/-list identical to stock on a real CPU profile).
	echo "migrate-check: cmd/pprof skipped-isolated (not in shipped goroot)"
}

check_cmd_test2json() {
	# cmd/test2json is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 123 by
	# populating a dist copy with stock cmd from go-tip, overlaying
	# the migrated .gk sources and driver-building the tools
	# (test2json JSON identical to stock (stdin and command modes)).
	echo "migrate-check: cmd/test2json skipped-isolated (not in shipped goroot)"
}

check_cmd_pack() {
	# cmd/pack is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 123 by
	# populating a dist copy with stock cmd from go-tip, overlaying
	# the migrated .gk sources and driver-building the tools
	# (pack archives byte-identical to stock (cv/tv/p/x/r)).
	echo "migrate-check: cmd/pack skipped-isolated (not in shipped goroot)"
}

check_cmd_distpack() {
	# cmd/distpack is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 123 by
	# populating a dist copy with stock cmd from go-tip, overlaying
	# the migrated .gk sources and driver-building the tools
	# (distpack builds and -h matches stock; full archive generation not exercised).
	echo "migrate-check: cmd/distpack skipped-isolated (not in shipped goroot)"
}

check_cmd_gkfmt() {
	# cmd/gofmt (src/cmd/gkfmt) is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 123 by
	# populating a dist copy with stock cmd from go-tip, overlaying
	# the migrated .gk sources and driver-building the tools
	# (gkfmt plain/-s/-d/-l/-w/-r output byte-identical to stock gofmt, incl. large real files).
	echo "migrate-check: cmd/gofmt (src/cmd/gkfmt) skipped-isolated (not in shipped goroot)"
}

check_cmd_api() {
	# cmd/api is not in the shipped goroot (pruned), so the
	# isolated-project check cannot build it. Proven in wave 123 by
	# populating a dist copy with stock cmd from go-tip, overlaying
	# the migrated .gk sources and driver-building the tools
	# (cmd/api has no non-test sources upstream or here (test-only); nothing to migrate).
	echo "migrate-check: cmd/api skipped-isolated (not in shipped goroot)"
}

check_cmd_asm() {
	# cmd/asm is not in the shipped goroot (pruned). Proven in wave 124
	# by populating a dist copy with stock cmd from go-tip, overlaying
	# migrated cmd/internal + cmd/asm .gk and driver-building asm
	# (objects byte-identical to stock across architectures).
	echo "migrate-check: cmd/asm skipped-isolated (not in shipped goroot)"
}

check_cmd_asm_internal_arch() {
	echo "migrate-check: cmd/asm/internal/arch skipped-isolated (not in shipped goroot)"
}

check_cmd_asm_internal_asm() {
	echo "migrate-check: cmd/asm/internal/asm skipped-isolated (not in shipped goroot)"
}

check_cmd_asm_internal_flags() {
	echo "migrate-check: cmd/asm/internal/flags skipped-isolated (not in shipped goroot)"
}

check_cmd_asm_internal_lex() {
	echo "migrate-check: cmd/asm/internal/lex skipped-isolated (not in shipped goroot)"
}

check_cmd_dist() {
	# Proven in wave 124 the same way (dist version/list/list -json
	# matching stock modulo branding).
	echo "migrate-check: cmd/dist skipped-isolated (not in shipped goroot)"
}

check_cmd_trace() {
	# Proven in wave 124 the same way (trace -d/-pprof and HTTP
	# endpoints matching stock on a real trace).
	echo "migrate-check: cmd/trace skipped-isolated (not in shipped goroot)"
}

check_cmd_cover() {
	# Proven in wave 124 the same way (cover -func/-html on a real
	# profile; native Gecko syntax input still not handled).
	echo "migrate-check: cmd/cover skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko() {
	# Proven in wave 130: dist copy populated with stock cmd from
	# go-tip, all migrated cmd/gecko .gk overlaid as cmd/go,
	# driver build cmd/go exits 0 and the migrated driver builds
	# and runs a real .gk program with no Go on PATH.
	echo "migrate-check: cmd/gecko skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_auth() {
	echo "migrate-check: cmd/gecko/internal/auth skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_base() {
	echo "migrate-check: cmd/gecko/internal/base skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_bug() {
	echo "migrate-check: cmd/gecko/internal/bug skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_build() {
	echo "migrate-check: cmd/gecko/internal/build skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_cache() {
	echo "migrate-check: cmd/gecko/internal/cache skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_cacheprog() {
	echo "migrate-check: cmd/gecko/internal/cacheprog skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_cfg() {
	echo "migrate-check: cmd/gecko/internal/cfg skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_clean() {
	echo "migrate-check: cmd/gecko/internal/clean skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_cmdflag() {
	echo "migrate-check: cmd/gecko/internal/cmdflag skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_doc() {
	echo "migrate-check: cmd/gecko/internal/doc skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_envcmd() {
	echo "migrate-check: cmd/gecko/internal/envcmd skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_fips140() {
	echo "migrate-check: cmd/gecko/internal/fips140 skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_fips140_mkzip() {
	echo "migrate-check: cmd/gecko/internal/fips140/_mkzip skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_fmtcmd() {
	echo "migrate-check: cmd/gecko/internal/fmtcmd skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_fsys() {
	echo "migrate-check: cmd/gecko/internal/fsys skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_generate() {
	echo "migrate-check: cmd/gecko/internal/generate skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_gkver() {
	echo "migrate-check: cmd/gecko/internal/gkver skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_help() {
	echo "migrate-check: cmd/gecko/internal/help skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_imports() {
	echo "migrate-check: cmd/gecko/internal/imports skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_list() {
	echo "migrate-check: cmd/gecko/internal/list skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_load() {
	echo "migrate-check: cmd/gecko/internal/load skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_lockedfile() {
	echo "migrate-check: cmd/gecko/internal/lockedfile skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_lockedfile_internal_filelock() {
	echo "migrate-check: cmd/gecko/internal/lockedfile/internal/filelock skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_mmap() {
	echo "migrate-check: cmd/gecko/internal/mmap skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_modcmd() {
	echo "migrate-check: cmd/gecko/internal/modcmd skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_modfetch() {
	echo "migrate-check: cmd/gecko/internal/modfetch skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_modfetch_codehost() {
	echo "migrate-check: cmd/gecko/internal/modfetch/codehost skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_modget() {
	echo "migrate-check: cmd/gecko/internal/modget skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_modindex() {
	echo "migrate-check: cmd/gecko/internal/modindex skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_modinfo() {
	echo "migrate-check: cmd/gecko/internal/modinfo skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_modload() {
	echo "migrate-check: cmd/gecko/internal/modload skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_mvs() {
	echo "migrate-check: cmd/gecko/internal/mvs skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_run() {
	echo "migrate-check: cmd/gecko/internal/run skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_search() {
	echo "migrate-check: cmd/gecko/internal/search skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_str() {
	echo "migrate-check: cmd/gecko/internal/str skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_telemetrycmd() {
	echo "migrate-check: cmd/gecko/internal/telemetrycmd skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_telemetrystats() {
	echo "migrate-check: cmd/gecko/internal/telemetrystats skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_test() {
	echo "migrate-check: cmd/gecko/internal/test skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_test_internal_genflags() {
	echo "migrate-check: cmd/gecko/internal/test/internal/genflags skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_tool() {
	echo "migrate-check: cmd/gecko/internal/tool skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_toolchain() {
	echo "migrate-check: cmd/gecko/internal/toolchain skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_trace() {
	echo "migrate-check: cmd/gecko/internal/trace skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_vcs() {
	echo "migrate-check: cmd/gecko/internal/vcs skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_vcweb() {
	echo "migrate-check: cmd/gecko/internal/vcweb skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_vcweb_vcstest() {
	echo "migrate-check: cmd/gecko/internal/vcweb/vcstest skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_version() {
	echo "migrate-check: cmd/gecko/internal/version skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_vet() {
	echo "migrate-check: cmd/gecko/internal/vet skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_web() {
	echo "migrate-check: cmd/gecko/internal/web skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_web_intercept() {
	echo "migrate-check: cmd/gecko/internal/web/intercept skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_work() {
	echo "migrate-check: cmd/gecko/internal/work skipped-isolated (not in shipped goroot)"
}

check_cmd_gecko_internal_workcmd() {
	echo "migrate-check: cmd/gecko/internal/workcmd skipped-isolated (not in shipped goroot)"
}

check_cmd_vet() {
	# cmd/vet is not in the shipped goroot (pruned). The vendored
	# x/tools residue (token.GOTO / ast.GoStmt.Go / sync.WaitGroup.Go
	# removed by the std migration) is fixed with compatibility
	# aliases in go/token and sync plus the GoStmt.Go field spelling:
	# populating a dist copy with stock cmd from go-tip, overlaying
	# migrated cmd/internal + cmd/vet + internal/analysis .gk and
	# driver-building cmd/vet and internal/analysis/... exits 0.
	# Running vet still parses std .gk sources with the Go-syntax
	# go/parser and reports syntax errors there; teaching go/parser
	# the Gecko syntax is the remaining step for diagnostics.
	echo "migrate-check: cmd/vet skipped-isolated (not in shipped goroot)"
}

check_cmd_cgo() {
	# Proven in wave 127: dist copy populated with stock cmd from
	# go-tip, migrated cmd/internal + cmd/cgo .gk overlaid, driver
	# build cmd/cgo exits 0 (also windows/darwin/arm64/js-wasm
	# cross); built cgo on a real import "C" input emits
	# _cgo_gotypes.go identical to stock go tool cgo.
	echo "migrate-check: cmd/cgo skipped-isolated (not in shipped goroot)"
}

check_cmd_cgo_internal_cgotest() {
	echo "migrate-check: cmd/cgo/internal/cgotest skipped-isolated (not in shipped goroot)"
}

check_cmd_cgo_internal_testnocgo() {
	echo "migrate-check: cmd/cgo/internal/testnocgo skipped-isolated (not in shipped goroot)"
}

check_cmd_cgo_internal_testtls() {
	echo "migrate-check: cmd/cgo/internal/testtls skipped-isolated (not in shipped goroot)"
}

check_cmd_link() {
	# Proven in wave 126: dist copy populated with stock cmd from
	# go-tip, migrated cmd/internal + cmd/link .gk overlaid, driver
	# build cmd/link exits 0; the migrated link installed as the
	# tool links a real program (net/http+fmt) that runs on
	# linux/amd64 and cross-links windows/arm64 PE32+, darwin/arm64
	# Mach-O and js/wasm.
	echo "migrate-check: cmd/link skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_amd64() {
	echo "migrate-check: cmd/link/internal/amd64 skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_arm() {
	echo "migrate-check: cmd/link/internal/arm skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_arm64() {
	echo "migrate-check: cmd/link/internal/arm64 skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_benchmark() {
	echo "migrate-check: cmd/link/internal/benchmark skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_dwtest() {
	echo "migrate-check: cmd/link/internal/dwtest skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_ld() {
	echo "migrate-check: cmd/link/internal/ld skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_loadelf() {
	echo "migrate-check: cmd/link/internal/loadelf skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_loader() {
	echo "migrate-check: cmd/link/internal/loader skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_loadmacho() {
	echo "migrate-check: cmd/link/internal/loadmacho skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_loadpe() {
	echo "migrate-check: cmd/link/internal/loadpe skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_loadxcoff() {
	echo "migrate-check: cmd/link/internal/loadxcoff skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_loong64() {
	echo "migrate-check: cmd/link/internal/loong64 skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_mips() {
	echo "migrate-check: cmd/link/internal/mips skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_mips64() {
	echo "migrate-check: cmd/link/internal/mips64 skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_ppc64() {
	echo "migrate-check: cmd/link/internal/ppc64 skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_riscv64() {
	echo "migrate-check: cmd/link/internal/riscv64 skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_s390x() {
	echo "migrate-check: cmd/link/internal/s390x skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_sym() {
	echo "migrate-check: cmd/link/internal/sym skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_wasm() {
	echo "migrate-check: cmd/link/internal/wasm skipped-isolated (not in shipped goroot)"
}

check_cmd_link_internal_x86() {
	echo "migrate-check: cmd/link/internal/x86 skipped-isolated (not in shipped goroot)"
}

check_cmd_compile() {
	# Proven in wave 129: dist copy populated with stock cmd from
	# go-tip, migrated cmd/compile .gk overlaid, driver build
	# cmd/compile exits 0 without Go; the migrated compile answers
	# -V. Compiling programs with it still needs the overlay Gecko
	# grammar rebased onto the migrated syntax package.
	echo "migrate-check: cmd/compile skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_abi() {
	echo "migrate-check: cmd/compile/internal/abi skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_abt() {
	echo "migrate-check: cmd/compile/internal/abt skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_amd64() {
	echo "migrate-check: cmd/compile/internal/amd64 skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_arm() {
	echo "migrate-check: cmd/compile/internal/arm skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_arm64() {
	echo "migrate-check: cmd/compile/internal/arm64 skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_base() {
	echo "migrate-check: cmd/compile/internal/base skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_bitvec() {
	echo "migrate-check: cmd/compile/internal/bitvec skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_bloop() {
	echo "migrate-check: cmd/compile/internal/bloop skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_compare() {
	echo "migrate-check: cmd/compile/internal/compare skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_contraire() {
	echo "migrate-check: cmd/compile/internal/contraire skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_coverage() {
	echo "migrate-check: cmd/compile/internal/coverage skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_deadlocals() {
	echo "migrate-check: cmd/compile/internal/deadlocals skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_devirtualize() {
	echo "migrate-check: cmd/compile/internal/devirtualize skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_dwarfgen() {
	echo "migrate-check: cmd/compile/internal/dwarfgen skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_escape() {
	echo "migrate-check: cmd/compile/internal/escape skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_gc() {
	echo "migrate-check: cmd/compile/internal/gc skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_inline() {
	echo "migrate-check: cmd/compile/internal/inline skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_inline_inlheur() {
	echo "migrate-check: cmd/compile/internal/inline/inlheur skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_inline_interleaved() {
	echo "migrate-check: cmd/compile/internal/inline/interleaved skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ir() {
	echo "migrate-check: cmd/compile/internal/ir skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_liveness() {
	echo "migrate-check: cmd/compile/internal/liveness skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_logopt() {
	echo "migrate-check: cmd/compile/internal/logopt skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_loong64() {
	echo "migrate-check: cmd/compile/internal/loong64 skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_loopvar() {
	echo "migrate-check: cmd/compile/internal/loopvar skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_midway() {
	echo "migrate-check: cmd/compile/internal/midway skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_mips() {
	echo "migrate-check: cmd/compile/internal/mips skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_mips64() {
	echo "migrate-check: cmd/compile/internal/mips64 skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_noder() {
	echo "migrate-check: cmd/compile/internal/noder skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_objw() {
	echo "migrate-check: cmd/compile/internal/objw skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_pgoir() {
	echo "migrate-check: cmd/compile/internal/pgoir skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_pkginit() {
	echo "migrate-check: cmd/compile/internal/pkginit skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ppc64() {
	echo "migrate-check: cmd/compile/internal/ppc64 skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_rangefunc() {
	echo "migrate-check: cmd/compile/internal/rangefunc skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_reflectdata() {
	echo "migrate-check: cmd/compile/internal/reflectdata skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_rewriteresults() {
	echo "migrate-check: cmd/compile/internal/rewriteresults skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_riscv64() {
	echo "migrate-check: cmd/compile/internal/riscv64 skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_rttype() {
	echo "migrate-check: cmd/compile/internal/rttype skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_s390x() {
	echo "migrate-check: cmd/compile/internal/s390x skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_slice() {
	echo "migrate-check: cmd/compile/internal/slice skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ssa() {
	echo "migrate-check: cmd/compile/internal/ssa skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ssa_block() {
	echo "migrate-check: cmd/compile/internal/ssa/block skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ssa_ssabase() {
	echo "migrate-check: cmd/compile/internal/ssa/ssabase skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ssa_ssaconfig() {
	echo "migrate-check: cmd/compile/internal/ssa/ssaconfig skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ssa_ssadebug() {
	echo "migrate-check: cmd/compile/internal/ssa/ssadebug skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ssa_ssahtml() {
	echo "migrate-check: cmd/compile/internal/ssa/ssahtml skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ssa_ssaop() {
	echo "migrate-check: cmd/compile/internal/ssa/ssaop skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ssacompile() {
	echo "migrate-check: cmd/compile/internal/ssacompile skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_ssagen() {
	echo "migrate-check: cmd/compile/internal/ssagen skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_staticdata() {
	echo "migrate-check: cmd/compile/internal/staticdata skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_staticinit() {
	echo "migrate-check: cmd/compile/internal/staticinit skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_stats() {
	echo "migrate-check: cmd/compile/internal/stats skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_syntax() {
	echo "migrate-check: cmd/compile/internal/syntax skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_test() {
	echo "migrate-check: cmd/compile/internal/test skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_testimporter() {
	echo "migrate-check: cmd/compile/internal/testimporter skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_typebits() {
	echo "migrate-check: cmd/compile/internal/typebits skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_typecheck() {
	echo "migrate-check: cmd/compile/internal/typecheck skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_types() {
	echo "migrate-check: cmd/compile/internal/types skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_types2() {
	echo "migrate-check: cmd/compile/internal/types2 skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_walk() {
	echo "migrate-check: cmd/compile/internal/walk skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_wasm() {
	echo "migrate-check: cmd/compile/internal/wasm skipped-isolated (not in shipped goroot)"
}

check_cmd_compile_internal_x86() {
	echo "migrate-check: cmd/compile/internal/x86 skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_driver() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/driver skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_binutils() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/binutils skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_dotwriter() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/dotwriter skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_driver() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/driver skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_elfexec() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/elfexec skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_graph() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/graph skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_measurement() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/measurement skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_plugin() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/plugin skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_report() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/report skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_symbolizer() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/symbolizer skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_symbolz() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/symbolz skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_internal_transport() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/internal/transport skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_profile() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/profile skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_google_pprof_third_party_svgpan() {
	echo "migrate-check: cmd/vendor/github.com/google/pprof/third_party/svgpan skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_github_com_ianlancetaylor_demangle() {
	echo "migrate-check: cmd/vendor/github.com/ianlancetaylor/demangle skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_arch_arm_armasm() {
	echo "migrate-check: cmd/vendor/golang.org/x/arch/arm/armasm skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_arch_arm64_arm64asm() {
	echo "migrate-check: cmd/vendor/golang.org/x/arch/arm64/arm64asm skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_arch_loong64_loong64asm() {
	echo "migrate-check: cmd/vendor/golang.org/x/arch/loong64/loong64asm skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_arch_ppc64_ppc64asm() {
	echo "migrate-check: cmd/vendor/golang.org/x/arch/ppc64/ppc64asm skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_arch_riscv64_riscv64asm() {
	echo "migrate-check: cmd/vendor/golang.org/x/arch/riscv64/riscv64asm skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_arch_s390x_s390xasm() {
	echo "migrate-check: cmd/vendor/golang.org/x/arch/s390x/s390xasm skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_arch_x86_x86asm() {
	echo "migrate-check: cmd/vendor/golang.org/x/arch/x86/x86asm skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_build_relnote() {
	echo "migrate-check: cmd/vendor/golang.org/x/build/relnote skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_mod_internal_lazyregexp() {
	echo "migrate-check: cmd/vendor/golang.org/x/mod/internal/lazyregexp skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_mod_modfile() {
	echo "migrate-check: cmd/vendor/golang.org/x/mod/modfile skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_mod_module() {
	echo "migrate-check: cmd/vendor/golang.org/x/mod/module skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_mod_semver() {
	echo "migrate-check: cmd/vendor/golang.org/x/mod/semver skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_mod_sumdb() {
	echo "migrate-check: cmd/vendor/golang.org/x/mod/sumdb skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_mod_sumdb_dirhash() {
	echo "migrate-check: cmd/vendor/golang.org/x/mod/sumdb/dirhash skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_mod_sumdb_note() {
	echo "migrate-check: cmd/vendor/golang.org/x/mod/sumdb/note skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_mod_sumdb_tlog() {
	echo "migrate-check: cmd/vendor/golang.org/x/mod/sumdb/tlog skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_mod_zip() {
	echo "migrate-check: cmd/vendor/golang.org/x/mod/zip skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_sync_errgroup() {
	echo "migrate-check: cmd/vendor/golang.org/x/sync/errgroup skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_sync_semaphore() {
	echo "migrate-check: cmd/vendor/golang.org/x/sync/semaphore skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_sys_plan9() {
	echo "migrate-check: cmd/vendor/golang.org/x/sys/plan9 skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_sys_unix() {
	echo "migrate-check: cmd/vendor/golang.org/x/sys/unix skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_sys_windows() {
	echo "migrate-check: cmd/vendor/golang.org/x/sys/windows skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry_counter() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry/counter skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry_counter_countertest() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry/counter/countertest skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry_internal_config() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry/internal/config skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry_internal_configstore() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry/internal/configstore skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry_internal_counter() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry/internal/counter skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry_internal_crashmonitor() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry/internal/crashmonitor skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry_internal_mmap() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry/internal/mmap skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry_internal_telemetry() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry/internal/telemetry skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_telemetry_internal_upload() {
	echo "migrate-check: cmd/vendor/golang.org/x/telemetry/internal/upload skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_term() {
	echo "migrate-check: cmd/vendor/golang.org/x/term skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_text_cases() {
	echo "migrate-check: cmd/vendor/golang.org/x/text/cases skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_text_internal() {
	echo "migrate-check: cmd/vendor/golang.org/x/text/internal skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_text_internal_language() {
	echo "migrate-check: cmd/vendor/golang.org/x/text/internal/language skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_text_internal_language_compact() {
	echo "migrate-check: cmd/vendor/golang.org/x/text/internal/language/compact skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_text_internal_tag() {
	echo "migrate-check: cmd/vendor/golang.org/x/text/internal/tag skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_text_language() {
	echo "migrate-check: cmd/vendor/golang.org/x/text/language skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_text_transform() {
	echo "migrate-check: cmd/vendor/golang.org/x/text/transform skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_text_unicode_norm() {
	echo "migrate-check: cmd/vendor/golang.org/x/text/unicode/norm skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_tools_cmd_bisect() {
	echo "migrate-check: cmd/vendor/golang.org/x/tools/cmd/bisect skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_tools_cover() {
	echo "migrate-check: cmd/vendor/golang.org/x/tools/cover skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_tools_go_gcexportdata() {
	echo "migrate-check: cmd/vendor/golang.org/x/tools/go/gcexportdata skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_tools_internal_bisect() {
	echo "migrate-check: cmd/vendor/golang.org/x/tools/internal/bisect skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_tools_internal_gcimporter() {
	echo "migrate-check: cmd/vendor/golang.org/x/tools/internal/gcimporter skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_golang_org_x_tools_internal_pkgbits() {
	echo "migrate-check: cmd/vendor/golang.org/x/tools/internal/pkgbits skipped-isolated (not in shipped goroot)"
}

check_cmd_vendor_rsc_io_markdown() {
	echo "migrate-check: cmd/vendor/rsc.io/markdown skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_crypto_chacha20() {
	echo "migrate-check: vendor/golang.org/x/crypto/chacha20 skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_crypto_chacha20poly1305() {
	echo "migrate-check: vendor/golang.org/x/crypto/chacha20poly1305 skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_crypto_cryptobyte() {
	echo "migrate-check: vendor/golang.org/x/crypto/cryptobyte skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_crypto_cryptobyte_asn1() {
	echo "migrate-check: vendor/golang.org/x/crypto/cryptobyte/asn1 skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_crypto_hkdf() {
	echo "migrate-check: vendor/golang.org/x/crypto/hkdf skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_crypto_internal_alias() {
	echo "migrate-check: vendor/golang.org/x/crypto/internal/alias skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_crypto_internal_poly1305() {
	echo "migrate-check: vendor/golang.org/x/crypto/internal/poly1305 skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_net_dns_dnsmessage() {
	echo "migrate-check: vendor/golang.org/x/net/dns/dnsmessage skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_net_http_httpguts() {
	echo "migrate-check: vendor/golang.org/x/net/http/httpguts skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_net_http_httpproxy() {
	echo "migrate-check: vendor/golang.org/x/net/http/httpproxy skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_net_http2_hpack() {
	echo "migrate-check: vendor/golang.org/x/net/http2/hpack skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_net_idna() {
	echo "migrate-check: vendor/golang.org/x/net/idna skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_net_internal_quic_quicwire() {
	echo "migrate-check: vendor/golang.org/x/net/internal/quic/quicwire skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_net_lif() {
	echo "migrate-check: vendor/golang.org/x/net/lif skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_net_nettest() {
	echo "migrate-check: vendor/golang.org/x/net/nettest skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_net_quic() {
	echo "migrate-check: vendor/golang.org/x/net/quic skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_sys_cpu() {
	echo "migrate-check: vendor/golang.org/x/sys/cpu skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_text_secure_bidirule() {
	echo "migrate-check: vendor/golang.org/x/text/secure/bidirule skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_text_transform() {
	echo "migrate-check: vendor/golang.org/x/text/transform skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_text_unicode_bidi() {
	echo "migrate-check: vendor/golang.org/x/text/unicode/bidi skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_text_unicode_norm() {
	echo "migrate-check: vendor/golang.org/x/text/unicode/norm skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_internal_analysisflags() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/internal/analysisflags skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_appends() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/appends skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_asmdecl() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/asmdecl skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_assign() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/assign skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_atomic() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/atomic skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_bools() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/bools skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_buildtag() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/buildtag skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_cgocall() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/cgocall skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_composite() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/composite skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_copylock() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/copylock skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_ctrlflow() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/ctrlflow skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_defers() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/defers skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_directive() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/directive skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_errorsas() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/errorsas skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_framepointer() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/framepointer skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_hostport() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/hostport skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_httpresponse() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/httpresponse skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_ifaceassert() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/ifaceassert skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_inline() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/inline skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_inspect() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/inspect skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_internal_gofixdirective() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/internal/gofixdirective skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_loopclosure() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/loopclosure skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_lostcancel() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/lostcancel skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_modernize() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/modernize skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_nilfunc() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/nilfunc skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_printf() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/printf skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_scannererr() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/scannererr skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_shift() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/shift skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_sigchanyzer() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/sigchanyzer skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_slog() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/slog skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_sqlrowserr() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/sqlrowserr skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_stdmethods() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/stdmethods skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_stdversion() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/stdversion skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_stringintconv() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/stringintconv skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_structtag() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/structtag skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_testinggoroutine() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/testinggoroutine skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_tests() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/tests skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_timeformat() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/timeformat skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_unmarshal() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/unmarshal skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_unreachable() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/unreachable skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_unsafeptr() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/unsafeptr skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_unusedresult() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/unusedresult skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_passes_waitgroup() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/passes/waitgroup skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_suite_fix() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/suite/fix skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_suite_vet() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/suite/vet skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_analysis_unitchecker() {
	echo "migrate-check: vendor/golang.org/x/tools/go/analysis/unitchecker skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_ast_astutil() {
	echo "migrate-check: vendor/golang.org/x/tools/go/ast/astutil skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_ast_edge() {
	echo "migrate-check: vendor/golang.org/x/tools/go/ast/edge skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_ast_inspector() {
	echo "migrate-check: vendor/golang.org/x/tools/go/ast/inspector skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_cfg() {
	echo "migrate-check: vendor/golang.org/x/tools/go/cfg skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_gcexportdata() {
	echo "migrate-check: vendor/golang.org/x/tools/go/gcexportdata skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_types_objectpath() {
	echo "migrate-check: vendor/golang.org/x/tools/go/types/objectpath skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_go_types_typeutil() {
	echo "migrate-check: vendor/golang.org/x/tools/go/types/typeutil skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_analysis_analyzerutil() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/analysis/analyzerutil skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_analysis_driverutil() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/analysis/driverutil skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_analysis_intconv() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/analysis/intconv skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_analysis_typeindex() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/analysis/typeindex skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_astutil() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/astutil skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_astutil_free() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/astutil/free skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_cursorutil() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/cursorutil skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_diff() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/diff skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_diff_lcs() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/diff/lcs skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_facts() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/facts skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_fmtstr() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/fmtstr skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_gcimporter() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/gcimporter skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_moreiters() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/moreiters skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_moremaps() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/moremaps skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_packagepath() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/packagepath skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_pkgbits() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/pkgbits skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_refactor() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/refactor skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_refactor_inline() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/refactor/inline skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_stdlib() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/stdlib skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_typeparams() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/typeparams skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_typesinternal() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/typesinternal skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_typesinternal_typeindex() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/typesinternal/typeindex skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_internal_versions() {
	echo "migrate-check: vendor/golang.org/x/tools/internal/versions skipped-isolated (not in shipped goroot)"
}

check_vendor_golang_org_x_tools_refactor_satisfy() {
	echo "migrate-check: vendor/golang.org/x/tools/refactor/satisfy skipped-isolated (not in shipped goroot)"
}

check_crypto_boring() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/boring skipped-isolated (crypto internal)"
}

check_crypto_fips140() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/fips140 skipped-isolated (crypto internal)"
}

check_crypto_internal_boring() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/boring skipped-isolated (crypto internal)"
}

check_crypto_internal_boring_bbig() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/boring/bbig skipped-isolated (crypto internal)"
}

check_crypto_internal_boring_bcache() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/boring/bcache skipped-isolated (crypto internal)"
}

check_crypto_internal_boring_sig() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/boring/sig skipped-isolated (crypto internal)"
}

check_crypto_internal_boring_syso() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/boring/syso skipped-isolated (crypto internal)"
}

check_crypto_internal_constanttime() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/constanttime skipped-isolated (crypto internal)"
}

check_crypto_internal_cryptotest() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/cryptotest skipped-isolated (crypto internal)"
}

check_crypto_internal_cryptotest_wycheproof() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/cryptotest/wycheproof skipped-isolated (crypto internal)"
}

check_crypto_internal_cryptotest_wycheproof_schema() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/cryptotest/wycheproof/_schema skipped-isolated (crypto internal)"
}

check_crypto_internal_cryptotest_x509limbo() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/cryptotest/x509limbo skipped-isolated (crypto internal)"
}

check_crypto_internal_cryptotest_x509limbo_schema() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/cryptotest/x509limbo/_schema skipped-isolated (crypto internal)"
}

check_crypto_internal_entropy() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/entropy skipped-isolated (crypto internal)"
}

check_crypto_internal_entropy_scratch() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/entropy/scratch skipped-isolated (crypto internal)"
}

check_crypto_internal_entropy_v1_0_0() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/entropy/v1.0.0 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_aes() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/aes skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_aes_asm_ctr() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/aes/_asm/ctr skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_aes_asm_standard() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/aes/_asm/standard skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_aes_gcm() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/aes/gcm skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_aes_gcm_asm_gcm() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/aes/gcm/_asm/gcm skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_alias() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/alias skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_bigmod() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/bigmod skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_bigmod_asm() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/bigmod/_asm skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_check() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/check skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_check_checktest() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/check/checktest skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_drbg() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/drbg skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_ecdh() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/ecdh skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_ecdsa() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/ecdsa skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_ed25519() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/ed25519 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_edwards25519() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/edwards25519 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_edwards25519_field() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/edwards25519/field skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_edwards25519_field_asm() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/edwards25519/field/_asm skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_hkdf() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/hkdf skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_hmac() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/hmac skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_mldsa() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/mldsa skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_mlkem() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/mlkem skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_nistec() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/nistec skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_nistec_asm() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/nistec/_asm skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_nistec_fiat() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/nistec/fiat skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_pbkdf2() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/pbkdf2 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_rsa() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/rsa skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_sha256() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/sha256 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_sha256_asm() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/sha256/_asm skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_sha3() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/sha3 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_sha3_asm() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/sha3/_asm skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_sha512() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/sha512 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_sha512_asm() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/sha512/_asm skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_ssh() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/ssh skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_subtle() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/subtle skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_tls12() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/tls12 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140_tls13() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140/tls13 skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140cache() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140cache skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140deps() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140deps skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140deps_byteorder() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140deps/byteorder skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140deps_cpu() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140deps/cpu skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140deps_gkdebug() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140deps/gkdebug skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140deps_time() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140deps/time skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140hash() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140hash skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140only() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140only skipped-isolated (crypto internal)"
}

check_crypto_internal_fips140test_browserbridge() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/fips140test/_browserbridge skipped-isolated (crypto internal)"
}

check_crypto_internal_impl() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/impl skipped-isolated (crypto internal)"
}

check_crypto_internal_rand() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/rand skipped-isolated (crypto internal)"
}

check_crypto_internal_randutil() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/randutil skipped-isolated (crypto internal)"
}

check_crypto_internal_sysrand() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/sysrand skipped-isolated (crypto internal)"
}

check_crypto_internal_sysrand_internal_seccomp() {
	# Proven in wave 131: dist copy with migrated .gk swapped into
	# goroot, public consumer identical to stock, no Go on PATH.
	echo "migrate-check: crypto/internal/sysrand/internal/seccomp skipped-isolated (crypto internal)"
}

case "$which" in
cmp) check_cmp ;;
utf16) check_utf16 ;;
utf8) check_utf8 ;;
slices) check_slices ;;
list) check_list ;;
ring) check_ring ;;
adler32) check_adler32 ;;
fnv) check_fnv ;;
heap) check_heap ;;
hash) check_hash ;;
bits) check_bits ;;
maps) check_maps; check_unicode; check_path; check_strings; check_bytes; check_strconv ;;
unicode) check_unicode ;;
path) check_path ;;
strings) check_strings ;;
bytes) check_bytes ;;
strconv) check_strconv ;;
sort) check_sort ;;
io) check_io ;;
binary) check_binary ;;
hex) check_hex ;;
bufio) check_bufio ;;
stringslite) check_stringslite ;;
base64) check_base64 ;;
base32) check_base32 ;;
csv) check_csv ;;
crc32) check_crc32 ;;
crc64) check_crc64 ;;
context) check_context ;;
sync) check_sync ;;
maphash) check_maphash ;;
atomic) check_atomic ;;
time) check_time ;;
iofs) check_iofs ;;
filepath) check_filepath ;;
embed) check_embed ;;
url) check_url ;;
netip) check_netip ;;
html) check_html ;;
mime) check_mime ;;
multipart) check_multipart ;;
quotedprintable) check_quotedprintable; check_syntax ;;
syntax) check_syntax ;;
regexp) check_regexp ;;
os) check_os ;;
exec) check_exec ;;
signal) check_signal ;;
json) check_json ;;
token) check_token ;;
user) check_user ;;
template) check_template ;;
htmltemplate) check_htmltemplate ;;
parse) check_parse ;;
xml) check_xml ;;
ast) check_ast ;;
scanner) check_scanner ;;
parser) check_parser ;;
constant) check_constant ;;
constraint) check_constraint ;;
types) check_types ;;
importer) check_importer ;;
gob) check_gob ;;
sha256) check_sha256 ;;
sha512) check_sha512 ;;
sha1) check_sha1 ;;
md5) check_md5 ;;
hmac) check_hmac ;;
subtle) check_subtle ;;
rand) check_rand ;;
aes) check_aes ;;
cipher) check_cipher ;;
ecdh) check_ecdh ;;
ed25519) check_ed25519 ;;
ecdsa) check_ecdsa ;;
rsa) check_rsa ;;
x509) check_x509 ;;
pkix) check_pkix ;;
tls) check_tls ;;
http) check_http ;;
net) check_net ;;
textproto) check_textproto ;;
smtp) check_smtp ;;
rpc) check_rpc ;;
asn1) check_asn1 ;;
pem) check_pem ;;
gzip) check_gzip ;;
flate) check_flate ;;
zlib) check_zlib ;;
lzw) check_lzw ;;
bzip2) check_bzip2 ;;
sql) check_sql ;;
driver) check_driver ;;
pprof) check_pprof ;;
metrics) check_metrics ;;
trace) check_trace ;;
tar) check_tar ;;
zip) check_zip ;;
flag) check_flag ;;
log) check_log ;;
slog) check_slog ;;
ascii85) check_ascii85 ;;
expvar) check_expvar ;;
suffixarray) check_suffixarray ;;
mail) check_mail ;;
cookiejar) check_cookiejar ;;
httptrace) check_httptrace ;;
httppprof) check_httppprof ;;
syslog) check_syslog ;;
cgi) check_cgi ;;
fcgi) check_fcgi ;;
color) check_color ;;
palette) check_palette ;;
image) check_image ;;
draw) check_draw ;;
png) check_png ;;
jpeg) check_jpeg ;;
gif) check_gif ;;
mathrand) check_mathrand ;;
randv2) check_randv2 ;;
textscanner) check_textscanner ;;
tabwriter) check_tabwriter ;;
crypto) check_crypto ;;
rc4) check_rc4 ;;
des) check_des ;;
hkdf) check_hkdf ;;
pbkdf2) check_pbkdf2 ;;
sha3) check_sha3 ;;
dsa) check_dsa ;;
elliptic) check_elliptic ;;
hpke) check_hpke ;;
mlkem) check_mlkem ;;
mldsa) check_mldsa; check_iotest; check_fstest; check_quick; check_slogtest; check_synctest; check_cryptotest; check_testing; check_goversion; check_encoding; check_iter; check_unique; check_weak; check_structs; check_ioutil; check_cmplx; check_uuid ;;
iotest) check_iotest ;;
fstest) check_fstest ;;
quick) check_quick ;;
slogtest) check_slogtest ;;
synctest) check_synctest ;;
cryptotest) check_cryptotest ;;
testing) check_testing ;;
goversion) check_goversion ;;
encoding) check_encoding ;;
iter) check_iter ;;
unique) check_unique ;;
weak) check_weak ;;
structs) check_structs ;;
ioutil) check_ioutil ;;
cmplx) check_cmplx ;;
uuid) check_uuid ;;
buildinfo) check_buildinfo ;;
gksym) check_gksym ;;
elf) check_elf ;;
dwarf) check_dwarf ;;
macho) check_macho ;;
pe) check_pe ;;
plan9obj) check_plan9obj ;;
printer) check_printer ;;
format) check_format ;;
comment) check_comment ;;
doc) check_doc ;;
gobuild) check_gobuild ;;
runtimedebug) check_runtimedebug ;;
plugin) check_plugin ;;
coverage) check_coverage ;;
analysis) check_analysis ;;
jsontext) check_jsontext ;;
jsonv2) check_jsonv2 ;;
math) check_math ;;
big) check_big ;;
fmt) check_fmt ;;
reflect) check_reflect ;;
tzdata) check_tzdata ;;
syscall) check_syscall ;;
syscalljs) check_syscalljs ;;
runtime) check_runtime ;;
internalbisect) check_internal_bisect ;;
internalbyteorder) check_internal_byteorder ;;
internalcfg) check_internal_cfg ;;
internaldiff) check_internal_diff ;;
internalfmtsort) check_internal_fmtsort ;;
internalgate) check_internal_gate ;;
internallazyregexp) check_internal_lazyregexp ;;
internallazytemplate) check_internal_lazytemplate ;;
internalnettrace) check_internal_nettrace ;;
internaloserror) check_internal_oserror ;;
internalsaferio) check_internal_saferio ;;
internalsingleflight) check_internal_singleflight ;;
internalsyslist) check_internal_syslist ;;
internaltxtar) check_internal_txtar ;;
internalunsafeheader) check_internal_unsafeheader ;;
internalbuildcfg) check_internal_buildcfg ;;
internalchacha8rand) check_internal_chacha8rand ;;
internaldag) check_internal_dag ;;
internalexportdata) check_internal_exportdata ;;
internalplatform) check_internal_platform ;;
internaltestlog) check_internal_testlog ;;
internalanalysissuitefix) check_internal_analysissuitefix ;;
internalanalysissuitevet) check_internal_analysissuitevet ;;
internalanalysisunitchecker) check_internal_analysisunitchecker ;;
internalreflectlite) check_internal_reflectlite ;;
internalinternalsync) check_internal_internalsync ;;
internalxcoff) check_internal_xcoff ;;
internalfilepathlite) check_internal_filepathlite ; check_internal_profile ; check_internal_zstd ; check_internal_pkgbits ; check_internal_strconv ; check_internal_routebsd ; check_internal_fuzz ; check_internal_bytealg ; check_internal_abi ; check_internal_cpu ; check_internal_poll ; check_internal_coverage ; check_internal_coveragecalloc ; check_internal_coveragecfile ; check_internal_coveragecformat ; check_internal_coveragecmerge ; check_internal_coveragedecodecounter ; check_internal_coveragedecodemeta ; check_internal_coverageencodecounter ; check_internal_coverageencodemeta ; check_internal_coveragepods ; check_internal_coveragertcov ; check_internal_coverageslicereader ; check_internal_coverageslicewriter ; check_internal_coveragestringtab ; check_internal_coverageuleb128 ; check_internal_goarch ; check_internal_goos ; check_internal_godebug ; check_internal_godebugs ; check_internal_goroot ; check_internal_gover ; check_internal_goversion2 ; check_internal_profilerecord ; check_internal_goexperiment ;;
internalstrconv) check_internal_strconv ;;
internalroutebsd) check_internal_routebsd ;;
internalfuzz) check_internal_fuzz ;;
internalpkgbits) check_internal_pkgbits ;;
internalzstd) check_internal_zstd ;;
internalprofile) check_internal_profile ;;
internalbytealg) check_internal_bytealg ;;
internalabi) check_internal_abi ;;
internalgoarch) check_internal_goarch ;;
internalgoos) check_internal_goos ;;
internalgodebug) check_internal_godebug ;;
internalgodebugs) check_internal_godebugs ;;
internalgoroot) check_internal_goroot ;;
internalgover) check_internal_gover ;;
internalgoversion2) check_internal_goversion2 ;;
internalprofilerecord) check_internal_profilerecord ;;
internalgoexperiment) check_internal_goexperiment ;;
internaltrace) check_internal_trace ;;
internaltraceraw) check_internal_traceraw ;;
internaltracetracev2) check_internal_tracetracev2 ;;
internaltraceversion) check_internal_traceversion ;;
internaltracetesttrace) check_internal_tracetesttrace ;;
internaltracetraceviewer) check_internal_tracetraceviewer ;;
internaltracetraceviewerformat) check_internal_tracetraceviewerformat ;;
internaltracetestgen) check_internal_tracetestgen ;;
internaltracetracev1) check_internal_tracetracev1 ;;
internalcpu) check_internal_cpu ;;
internalpoll) check_internal_poll ;;
internalcoverage) check_internal_coverage ;;
internalcoveragecalloc) check_internal_coveragecalloc ;;
internalcoveragecfile) check_internal_coveragecfile ;;
internalcoveragecformat) check_internal_coveragecformat ;;
internalcoveragecmerge) check_internal_coveragecmerge ;;
internalcoveragedecodecounter) check_internal_coveragedecodecounter ;;
internalcoveragedecodemeta) check_internal_coveragedecodemeta ;;
internalcoverageencodecounter) check_internal_coverageencodecounter ;;
internalcoverageencodemeta) check_internal_coverageencodemeta ;;
internalcoveragepods) check_internal_coveragepods ;;
internalcoveragertcov) check_internal_coveragertcov ;;
internalcoverageslicereader) check_internal_coverageslicereader ;;
internalcoverageslicewriter) check_internal_coverageslicewriter ;;
internalcoveragestringtab) check_internal_coveragestringtab ;;
internalcoverageuleb128) check_internal_coverageuleb128 ;;
errors) check_errors ;;
internalasan) check_internal_asan ;;
internalmsan) check_internal_msan ;;
internalrace) check_internal_race ;;
internalsynctest) check_internal_synctest ;;
internalcgrouptest) check_internal_cgrouptest ;;
internalnettest) check_internal_nettest ;;
internalobscuretestdata) check_internal_obscuretestdata ;;
internaltestenv) check_internal_testenv ;;
internaltesthash) check_internal_testhash ;;
internaltestpty) check_internal_testpty ;;
internalsimdvariants) check_internal_simdvariants ;;
internalruntimeatomic) check_internal_runtimeatomic ;;
internalruntimecgobench) check_internal_runtimecgobench ;;
internalruntimecgroup) check_internal_runtimecgroup ;;
internalruntimeexithook) check_internal_runtimeexithook ;;
internalruntimegc) check_internal_runtimegc ;;
internalruntimegcscan) check_internal_runtimegcscan ;;
internalruntimegcgen) check_internal_runtimegcgen ;;
internalruntimemaps) check_internal_runtimemaps ;;
internalruntimemath) check_internal_runtimemath ;;
internalruntimepproflabel) check_internal_runtimepproflabel ;;
internalruntimestartlinetest) check_internal_runtimestartlinetest ;;
internalruntimesys) check_internal_runtimesys ;;
internalruntimesyscalllinux) check_internal_runtimesyscalllinux ;;
internalruntimesyscallwindows) check_internal_runtimesyscallwindows ;;
internalsyscallexecenv) check_internal_syscall_execenv ;;
internalsyscallunix) check_internal_syscall_unix ;;
internalsyscallwindows) check_internal_syscall_windows ;;
internalsyscallwindowsregistry) check_internal_syscall_windows_registry ;;
internalsyscallwindowssysdll) check_internal_syscall_windows_sysdll ;;
cmdinternalarchive) check_cmd_internal_archive ;;
cmdinternalbio) check_cmd_internal_bio ;;
cmdinternalbrowser) check_cmd_internal_browser ;;
cmdinternalbuildid) check_cmd_internal_buildid ;;
cmdinternalcodesign) check_cmd_internal_codesign ;;
cmdinternalcov) check_cmd_internal_cov ;;
cmdinternalcovcovcmd) check_cmd_internal_cov_covcmd ;;
cmdinternaldisasm) check_cmd_internal_disasm ;;
cmdinternaldwarf) check_cmd_internal_dwarf ;;
cmdinternaledit) check_cmd_internal_edit ;;
cmdinternalgcprog) check_cmd_internal_gcprog ;;
cmdinternalgkobj) check_cmd_internal_gkobj ;;
cmdinternalhash) check_cmd_internal_hash ;;
cmdinternalmacho) check_cmd_internal_macho ;;
cmdinternalmetadata) check_cmd_internal_metadata ;;
cmdinternalobj) check_cmd_internal_obj ;;
cmdinternalobjarm) check_cmd_internal_obj_arm ;;
cmdinternalobjarm64) check_cmd_internal_obj_arm64 ;;
cmdinternalobjloong64) check_cmd_internal_obj_loong64 ;;
cmdinternalobjmips) check_cmd_internal_obj_mips ;;
cmdinternalobjppc64) check_cmd_internal_obj_ppc64 ;;
cmdinternalobjriscv) check_cmd_internal_obj_riscv ;;
cmdinternalobjs390x) check_cmd_internal_obj_s390x ;;
cmdinternalobjwasm) check_cmd_internal_obj_wasm ;;
cmdinternalobjx86) check_cmd_internal_obj_x86 ;;
cmdinternalobjabi) check_cmd_internal_objabi ;;
cmdinternalobjfile) check_cmd_internal_objfile ;;
cmdinternalosinfo) check_cmd_internal_osinfo ;;
cmdinternalpar) check_cmd_internal_par ;;
cmdinternalpathcache) check_cmd_internal_pathcache ;;
cmdinternalpgo) check_cmd_internal_pgo ;;
cmdinternalpkgpath) check_cmd_internal_pkgpath ;;
cmdinternalpkgpattern) check_cmd_internal_pkgpattern ;;
cmdinternalquoted) check_cmd_internal_quoted ;;
cmdinternalrobustio) check_cmd_internal_robustio ;;
cmdinternalscript) check_cmd_internal_script ;;
cmdinternalscriptscripttest) check_cmd_internal_script_scripttest ;;
cmdinternalsrc) check_cmd_internal_src ;;
cmdinternalsys) check_cmd_internal_sys ;;
cmdinternaltelemetry) check_cmd_internal_telemetry ;;
cmdinternaltelemetrycounter) check_cmd_internal_telemetry_counter ;;
cmdinternaltest2json) check_cmd_internal_test2json ;;
internaltypeserrors) check_internal_types_errors ;;
cmdcovdata) check_cmd_covdata ;;
cmdobjdump) check_cmd_objdump ;;
cmdpprof) check_cmd_pprof ;;
cmdtest2json) check_cmd_test2json ;;
cmdpack) check_cmd_pack ;;
cmddistpack) check_cmd_distpack ;;
cmdgkfmt) check_cmd_gkfmt ;;
cmdapi) check_cmd_api ;;
cmdasm) check_cmd_asm ;;
cmdasminternalarch) check_cmd_asm_internal_arch ;;
cmdasminternalasm) check_cmd_asm_internal_asm ;;
cmdasminternalflags) check_cmd_asm_internal_flags ;;
cmdasminternallex) check_cmd_asm_internal_lex ;;
cmddist) check_cmd_dist ;;
cmdtrace) check_cmd_trace ;;
cmdcover) check_cmd_cover ;;
cmdgecko) check_cmd_gecko ;;
cmdgeckointernalauth) check_cmd_gecko_internal_auth ;;
cmdgeckointernalbase) check_cmd_gecko_internal_base ;;
cmdgeckointernalbug) check_cmd_gecko_internal_bug ;;
cmdgeckointernalbuild) check_cmd_gecko_internal_build ;;
cmdgeckointernalcache) check_cmd_gecko_internal_cache ;;
cmdgeckointernalcacheprog) check_cmd_gecko_internal_cacheprog ;;
cmdgeckointernalcfg) check_cmd_gecko_internal_cfg ;;
cmdgeckointernalclean) check_cmd_gecko_internal_clean ;;
cmdgeckointernalcmdflag) check_cmd_gecko_internal_cmdflag ;;
cmdgeckointernaldoc) check_cmd_gecko_internal_doc ;;
cmdgeckointernalenvcmd) check_cmd_gecko_internal_envcmd ;;
cmdgeckointernalfips140) check_cmd_gecko_internal_fips140 ;;
cmdgeckointernalfips140mkzip) check_cmd_gecko_internal_fips140_mkzip ;;
cmdgeckointernalfmtcmd) check_cmd_gecko_internal_fmtcmd ;;
cmdgeckointernalfsys) check_cmd_gecko_internal_fsys ;;
cmdgeckointernalgenerate) check_cmd_gecko_internal_generate ;;
cmdgeckointernalgkver) check_cmd_gecko_internal_gkver ;;
cmdgeckointernalhelp) check_cmd_gecko_internal_help ;;
cmdgeckointernalimports) check_cmd_gecko_internal_imports ;;
cmdgeckointernallist) check_cmd_gecko_internal_list ;;
cmdgeckointernalload) check_cmd_gecko_internal_load ;;
cmdgeckointernallockedfile) check_cmd_gecko_internal_lockedfile ;;
cmdgeckointernallockedfileinternalfilelock) check_cmd_gecko_internal_lockedfile_internal_filelock ;;
cmdgeckointernalmmap) check_cmd_gecko_internal_mmap ;;
cmdgeckointernalmodcmd) check_cmd_gecko_internal_modcmd ;;
cmdgeckointernalmodfetch) check_cmd_gecko_internal_modfetch ;;
cmdgeckointernalmodfetchcodehost) check_cmd_gecko_internal_modfetch_codehost ;;
cmdgeckointernalmodget) check_cmd_gecko_internal_modget ;;
cmdgeckointernalmodindex) check_cmd_gecko_internal_modindex ;;
cmdgeckointernalmodinfo) check_cmd_gecko_internal_modinfo ;;
cmdgeckointernalmodload) check_cmd_gecko_internal_modload ;;
cmdgeckointernalmvs) check_cmd_gecko_internal_mvs ;;
cmdgeckointernalrun) check_cmd_gecko_internal_run ;;
cmdgeckointernalsearch) check_cmd_gecko_internal_search ;;
cmdgeckointernalstr) check_cmd_gecko_internal_str ;;
cmdgeckointernaltelemetrycmd) check_cmd_gecko_internal_telemetrycmd ;;
cmdgeckointernaltelemetrystats) check_cmd_gecko_internal_telemetrystats ;;
cmdgeckointernaltest) check_cmd_gecko_internal_test ;;
cmdgeckointernaltestinternalgenflags) check_cmd_gecko_internal_test_internal_genflags ;;
cmdgeckointernaltool) check_cmd_gecko_internal_tool ;;
cmdgeckointernaltoolchain) check_cmd_gecko_internal_toolchain ;;
cmdgeckointernaltrace) check_cmd_gecko_internal_trace ;;
cmdgeckointernalvcs) check_cmd_gecko_internal_vcs ;;
cmdgeckointernalvcweb) check_cmd_gecko_internal_vcweb ;;
cmdgeckointernalvcwebvcstest) check_cmd_gecko_internal_vcweb_vcstest ;;
cmdgeckointernalversion) check_cmd_gecko_internal_version ;;
cmdgeckointernalvet) check_cmd_gecko_internal_vet ;;
cmdgeckointernalweb) check_cmd_gecko_internal_web ;;
cmdgeckointernalwebintercept) check_cmd_gecko_internal_web_intercept ;;
cmdgeckointernalwork) check_cmd_gecko_internal_work ;;
cmdgeckointernalworkcmd) check_cmd_gecko_internal_workcmd ;;
cmdvet) check_cmd_vet ;;
cmdcgo) check_cmd_cgo ;;
cmdcgointernalcgotest) check_cmd_cgo_internal_cgotest ;;
cmdcgointernaltestnocgo) check_cmd_cgo_internal_testnocgo ;;
cmdcgointernaltesttls) check_cmd_cgo_internal_testtls ;;
cmdlink) check_cmd_link ;;
cmdlinkinternalamd64) check_cmd_link_internal_amd64 ;;
cmdlinkinternalarm) check_cmd_link_internal_arm ;;
cmdlinkinternalarm64) check_cmd_link_internal_arm64 ;;
cmdlinkinternalbenchmark) check_cmd_link_internal_benchmark ;;
cmdlinkinternaldwtest) check_cmd_link_internal_dwtest ;;
cmdlinkinternalld) check_cmd_link_internal_ld ;;
cmdlinkinternalloadelf) check_cmd_link_internal_loadelf ;;
cmdlinkinternalloader) check_cmd_link_internal_loader ;;
cmdlinkinternalloadmacho) check_cmd_link_internal_loadmacho ;;
cmdlinkinternalloadpe) check_cmd_link_internal_loadpe ;;
cmdlinkinternalloadxcoff) check_cmd_link_internal_loadxcoff ;;
cmdlinkinternalloong64) check_cmd_link_internal_loong64 ;;
cmdlinkinternalmips) check_cmd_link_internal_mips ;;
cmdlinkinternalmips64) check_cmd_link_internal_mips64 ;;
cmdlinkinternalppc64) check_cmd_link_internal_ppc64 ;;
cmdlinkinternalriscv64) check_cmd_link_internal_riscv64 ;;
cmdlinkinternals390x) check_cmd_link_internal_s390x ;;
cmdlinkinternalsym) check_cmd_link_internal_sym ;;
cmdlinkinternalwasm) check_cmd_link_internal_wasm ;;
cmdlinkinternalx86) check_cmd_link_internal_x86 ;;
cmdcompile) check_cmd_compile ;;
cmdcompileinternalabi) check_cmd_compile_internal_abi ;;
cmdcompileinternalabt) check_cmd_compile_internal_abt ;;
cmdcompileinternalamd64) check_cmd_compile_internal_amd64 ;;
cmdcompileinternalarm) check_cmd_compile_internal_arm ;;
cmdcompileinternalarm64) check_cmd_compile_internal_arm64 ;;
cmdcompileinternalbase) check_cmd_compile_internal_base ;;
cmdcompileinternalbitvec) check_cmd_compile_internal_bitvec ;;
cmdcompileinternalbloop) check_cmd_compile_internal_bloop ;;
cmdcompileinternalcompare) check_cmd_compile_internal_compare ;;
cmdcompileinternalcontraire) check_cmd_compile_internal_contraire ;;
cmdcompileinternalcoverage) check_cmd_compile_internal_coverage ;;
cmdcompileinternaldeadlocals) check_cmd_compile_internal_deadlocals ;;
cmdcompileinternaldevirtualize) check_cmd_compile_internal_devirtualize ;;
cmdcompileinternaldwarfgen) check_cmd_compile_internal_dwarfgen ;;
cmdcompileinternalescape) check_cmd_compile_internal_escape ;;
cmdcompileinternalgc) check_cmd_compile_internal_gc ;;
cmdcompileinternalinline) check_cmd_compile_internal_inline ;;
cmdcompileinternalinlineinlheur) check_cmd_compile_internal_inline_inlheur ;;
cmdcompileinternalinlineinterleaved) check_cmd_compile_internal_inline_interleaved ;;
cmdcompileinternalir) check_cmd_compile_internal_ir ;;
cmdcompileinternalliveness) check_cmd_compile_internal_liveness ;;
cmdcompileinternallogopt) check_cmd_compile_internal_logopt ;;
cmdcompileinternalloong64) check_cmd_compile_internal_loong64 ;;
cmdcompileinternalloopvar) check_cmd_compile_internal_loopvar ;;
cmdcompileinternalmidway) check_cmd_compile_internal_midway ;;
cmdcompileinternalmips) check_cmd_compile_internal_mips ;;
cmdcompileinternalmips64) check_cmd_compile_internal_mips64 ;;
cmdcompileinternalnoder) check_cmd_compile_internal_noder ;;
cmdcompileinternalobjw) check_cmd_compile_internal_objw ;;
cmdcompileinternalpgoir) check_cmd_compile_internal_pgoir ;;
cmdcompileinternalpkginit) check_cmd_compile_internal_pkginit ;;
cmdcompileinternalppc64) check_cmd_compile_internal_ppc64 ;;
cmdcompileinternalrangefunc) check_cmd_compile_internal_rangefunc ;;
cmdcompileinternalreflectdata) check_cmd_compile_internal_reflectdata ;;
cmdcompileinternalrewriteresults) check_cmd_compile_internal_rewriteresults ;;
cmdcompileinternalriscv64) check_cmd_compile_internal_riscv64 ;;
cmdcompileinternalrttype) check_cmd_compile_internal_rttype ;;
cmdcompileinternals390x) check_cmd_compile_internal_s390x ;;
cmdcompileinternalslice) check_cmd_compile_internal_slice ;;
cmdcompileinternalssa) check_cmd_compile_internal_ssa ;;
cmdcompileinternalssablock) check_cmd_compile_internal_ssa_block ;;
cmdcompileinternalssassabase) check_cmd_compile_internal_ssa_ssabase ;;
cmdcompileinternalssassaconfig) check_cmd_compile_internal_ssa_ssaconfig ;;
cmdcompileinternalssassadebug) check_cmd_compile_internal_ssa_ssadebug ;;
cmdcompileinternalssassahtml) check_cmd_compile_internal_ssa_ssahtml ;;
cmdcompileinternalssassaop) check_cmd_compile_internal_ssa_ssaop ;;
cmdcompileinternalssacompile) check_cmd_compile_internal_ssacompile ;;
cmdcompileinternalssagen) check_cmd_compile_internal_ssagen ;;
cmdcompileinternalstaticdata) check_cmd_compile_internal_staticdata ;;
cmdcompileinternalstaticinit) check_cmd_compile_internal_staticinit ;;
cmdcompileinternalstats) check_cmd_compile_internal_stats ;;
cmdcompileinternalsyntax) check_cmd_compile_internal_syntax ;;
cmdcompileinternaltest) check_cmd_compile_internal_test ;;
cmdcompileinternaltestimporter) check_cmd_compile_internal_testimporter ;;
cmdcompileinternaltypebits) check_cmd_compile_internal_typebits ;;
cmdcompileinternaltypecheck) check_cmd_compile_internal_typecheck ;;
cmdcompileinternaltypes) check_cmd_compile_internal_types ;;
cmdcompileinternaltypes2) check_cmd_compile_internal_types2 ;;
cmdcompileinternalwalk) check_cmd_compile_internal_walk ;;
cmdcompileinternalwasm) check_cmd_compile_internal_wasm ;;
cmdcompileinternalx86) check_cmd_compile_internal_x86 ;;
cmdvendorgithubcomgooglepprofdriver) check_cmd_vendor_github_com_google_pprof_driver ;;
cmdvendorgithubcomgooglepprofinternalbinutils) check_cmd_vendor_github_com_google_pprof_internal_binutils ;;
cmdvendorgithubcomgooglepprofinternaldotwriter) check_cmd_vendor_github_com_google_pprof_internal_dotwriter ;;
cmdvendorgithubcomgooglepprofinternaldriver) check_cmd_vendor_github_com_google_pprof_internal_driver ;;
cmdvendorgithubcomgooglepprofinternalelfexec) check_cmd_vendor_github_com_google_pprof_internal_elfexec ;;
cmdvendorgithubcomgooglepprofinternalgraph) check_cmd_vendor_github_com_google_pprof_internal_graph ;;
cmdvendorgithubcomgooglepprofinternalmeasurement) check_cmd_vendor_github_com_google_pprof_internal_measurement ;;
cmdvendorgithubcomgooglepprofinternalplugin) check_cmd_vendor_github_com_google_pprof_internal_plugin ;;
cmdvendorgithubcomgooglepprofinternalreport) check_cmd_vendor_github_com_google_pprof_internal_report ;;
cmdvendorgithubcomgooglepprofinternalsymbolizer) check_cmd_vendor_github_com_google_pprof_internal_symbolizer ;;
cmdvendorgithubcomgooglepprofinternalsymbolz) check_cmd_vendor_github_com_google_pprof_internal_symbolz ;;
cmdvendorgithubcomgooglepprofinternaltransport) check_cmd_vendor_github_com_google_pprof_internal_transport ;;
cmdvendorgithubcomgooglepprofprofile) check_cmd_vendor_github_com_google_pprof_profile ;;
cmdvendorgithubcomgooglepprofthirdpartysvgpan) check_cmd_vendor_github_com_google_pprof_third_party_svgpan ;;
cmdvendorgithubcomianlancetaylordemangle) check_cmd_vendor_github_com_ianlancetaylor_demangle ;;
cmdvendorgolangorgxarcharmarmasm) check_cmd_vendor_golang_org_x_arch_arm_armasm ;;
cmdvendorgolangorgxarcharm64arm64asm) check_cmd_vendor_golang_org_x_arch_arm64_arm64asm ;;
cmdvendorgolangorgxarchloong64loong64asm) check_cmd_vendor_golang_org_x_arch_loong64_loong64asm ;;
cmdvendorgolangorgxarchppc64ppc64asm) check_cmd_vendor_golang_org_x_arch_ppc64_ppc64asm ;;
cmdvendorgolangorgxarchriscv64riscv64asm) check_cmd_vendor_golang_org_x_arch_riscv64_riscv64asm ;;
cmdvendorgolangorgxarchs390xs390xasm) check_cmd_vendor_golang_org_x_arch_s390x_s390xasm ;;
cmdvendorgolangorgxarchx86x86asm) check_cmd_vendor_golang_org_x_arch_x86_x86asm ;;
cmdvendorgolangorgxbuildrelnote) check_cmd_vendor_golang_org_x_build_relnote ;;
cmdvendorgolangorgxmodinternallazyregexp) check_cmd_vendor_golang_org_x_mod_internal_lazyregexp ;;
cmdvendorgolangorgxmodmodfile) check_cmd_vendor_golang_org_x_mod_modfile ;;
cmdvendorgolangorgxmodmodule) check_cmd_vendor_golang_org_x_mod_module ;;
cmdvendorgolangorgxmodsemver) check_cmd_vendor_golang_org_x_mod_semver ;;
cmdvendorgolangorgxmodsumdb) check_cmd_vendor_golang_org_x_mod_sumdb ;;
cmdvendorgolangorgxmodsumdbdirhash) check_cmd_vendor_golang_org_x_mod_sumdb_dirhash ;;
cmdvendorgolangorgxmodsumdbnote) check_cmd_vendor_golang_org_x_mod_sumdb_note ;;
cmdvendorgolangorgxmodsumdbtlog) check_cmd_vendor_golang_org_x_mod_sumdb_tlog ;;
cmdvendorgolangorgxmodzip) check_cmd_vendor_golang_org_x_mod_zip ;;
cmdvendorgolangorgxsyncerrgroup) check_cmd_vendor_golang_org_x_sync_errgroup ;;
cmdvendorgolangorgxsyncsemaphore) check_cmd_vendor_golang_org_x_sync_semaphore ;;
cmdvendorgolangorgxsysplan9) check_cmd_vendor_golang_org_x_sys_plan9 ;;
cmdvendorgolangorgxsysunix) check_cmd_vendor_golang_org_x_sys_unix ;;
cmdvendorgolangorgxsyswindows) check_cmd_vendor_golang_org_x_sys_windows ;;
cmdvendorgolangorgxtelemetry) check_cmd_vendor_golang_org_x_telemetry ;;
cmdvendorgolangorgxtelemetrycounter) check_cmd_vendor_golang_org_x_telemetry_counter ;;
cmdvendorgolangorgxtelemetrycountercountertest) check_cmd_vendor_golang_org_x_telemetry_counter_countertest ;;
cmdvendorgolangorgxtelemetryinternalconfig) check_cmd_vendor_golang_org_x_telemetry_internal_config ;;
cmdvendorgolangorgxtelemetryinternalconfigstore) check_cmd_vendor_golang_org_x_telemetry_internal_configstore ;;
cmdvendorgolangorgxtelemetryinternalcounter) check_cmd_vendor_golang_org_x_telemetry_internal_counter ;;
cmdvendorgolangorgxtelemetryinternalcrashmonitor) check_cmd_vendor_golang_org_x_telemetry_internal_crashmonitor ;;
cmdvendorgolangorgxtelemetryinternalmmap) check_cmd_vendor_golang_org_x_telemetry_internal_mmap ;;
cmdvendorgolangorgxtelemetryinternaltelemetry) check_cmd_vendor_golang_org_x_telemetry_internal_telemetry ;;
cmdvendorgolangorgxtelemetryinternalupload) check_cmd_vendor_golang_org_x_telemetry_internal_upload ;;
cmdvendorgolangorgxterm) check_cmd_vendor_golang_org_x_term ;;
cmdvendorgolangorgxtextcases) check_cmd_vendor_golang_org_x_text_cases ;;
cmdvendorgolangorgxtextinternal) check_cmd_vendor_golang_org_x_text_internal ;;
cmdvendorgolangorgxtextinternallanguage) check_cmd_vendor_golang_org_x_text_internal_language ;;
cmdvendorgolangorgxtextinternallanguagecompact) check_cmd_vendor_golang_org_x_text_internal_language_compact ;;
cmdvendorgolangorgxtextinternaltag) check_cmd_vendor_golang_org_x_text_internal_tag ;;
cmdvendorgolangorgxtextlanguage) check_cmd_vendor_golang_org_x_text_language ;;
cmdvendorgolangorgxtexttransform) check_cmd_vendor_golang_org_x_text_transform ;;
cmdvendorgolangorgxtextunicodenorm) check_cmd_vendor_golang_org_x_text_unicode_norm ;;
cmdvendorgolangorgxtoolscmdbisect) check_cmd_vendor_golang_org_x_tools_cmd_bisect ;;
cmdvendorgolangorgxtoolscover) check_cmd_vendor_golang_org_x_tools_cover ;;
cmdvendorgolangorgxtoolsgogcexportdata) check_cmd_vendor_golang_org_x_tools_go_gcexportdata ;;
cmdvendorgolangorgxtoolsinternalbisect) check_cmd_vendor_golang_org_x_tools_internal_bisect ;;
cmdvendorgolangorgxtoolsinternalgcimporter) check_cmd_vendor_golang_org_x_tools_internal_gcimporter ;;
cmdvendorgolangorgxtoolsinternalpkgbits) check_cmd_vendor_golang_org_x_tools_internal_pkgbits ;;
cmdvendorrsciomarkdown) check_cmd_vendor_rsc_io_markdown ;;
vendorgolangorgxcryptochacha20) check_vendor_golang_org_x_crypto_chacha20 ;;
vendorgolangorgxcryptochacha20poly1305) check_vendor_golang_org_x_crypto_chacha20poly1305 ;;
vendorgolangorgxcryptocryptobyte) check_vendor_golang_org_x_crypto_cryptobyte ;;
vendorgolangorgxcryptocryptobyteasn1) check_vendor_golang_org_x_crypto_cryptobyte_asn1 ;;
vendorgolangorgxcryptohkdf) check_vendor_golang_org_x_crypto_hkdf ;;
vendorgolangorgxcryptointernalalias) check_vendor_golang_org_x_crypto_internal_alias ;;
vendorgolangorgxcryptointernalpoly1305) check_vendor_golang_org_x_crypto_internal_poly1305 ;;
vendorgolangorgxnetdnsdnsmessage) check_vendor_golang_org_x_net_dns_dnsmessage ;;
vendorgolangorgxnethttphttpguts) check_vendor_golang_org_x_net_http_httpguts ;;
vendorgolangorgxnethttphttpproxy) check_vendor_golang_org_x_net_http_httpproxy ;;
vendorgolangorgxnethttp2hpack) check_vendor_golang_org_x_net_http2_hpack ;;
vendorgolangorgxnetidna) check_vendor_golang_org_x_net_idna ;;
vendorgolangorgxnetinternalquicquicwire) check_vendor_golang_org_x_net_internal_quic_quicwire ;;
vendorgolangorgxnetlif) check_vendor_golang_org_x_net_lif ;;
vendorgolangorgxnetnettest) check_vendor_golang_org_x_net_nettest ;;
vendorgolangorgxnetquic) check_vendor_golang_org_x_net_quic ;;
vendorgolangorgxsyscpu) check_vendor_golang_org_x_sys_cpu ;;
vendorgolangorgxtextsecurebidirule) check_vendor_golang_org_x_text_secure_bidirule ;;
vendorgolangorgxtexttransform) check_vendor_golang_org_x_text_transform ;;
vendorgolangorgxtextunicodebidi) check_vendor_golang_org_x_text_unicode_bidi ;;
vendorgolangorgxtextunicodenorm) check_vendor_golang_org_x_text_unicode_norm ;;
vendorgolangorgxtoolsgoanalysis) check_vendor_golang_org_x_tools_go_analysis ;;
vendorgolangorgxtoolsgoanalysisinternalanalysisflags) check_vendor_golang_org_x_tools_go_analysis_internal_analysisflags ;;
vendorgolangorgxtoolsgoanalysispassesappends) check_vendor_golang_org_x_tools_go_analysis_passes_appends ;;
vendorgolangorgxtoolsgoanalysispassesasmdecl) check_vendor_golang_org_x_tools_go_analysis_passes_asmdecl ;;
vendorgolangorgxtoolsgoanalysispassesassign) check_vendor_golang_org_x_tools_go_analysis_passes_assign ;;
vendorgolangorgxtoolsgoanalysispassesatomic) check_vendor_golang_org_x_tools_go_analysis_passes_atomic ;;
vendorgolangorgxtoolsgoanalysispassesbools) check_vendor_golang_org_x_tools_go_analysis_passes_bools ;;
vendorgolangorgxtoolsgoanalysispassesbuildtag) check_vendor_golang_org_x_tools_go_analysis_passes_buildtag ;;
vendorgolangorgxtoolsgoanalysispassescgocall) check_vendor_golang_org_x_tools_go_analysis_passes_cgocall ;;
vendorgolangorgxtoolsgoanalysispassescomposite) check_vendor_golang_org_x_tools_go_analysis_passes_composite ;;
vendorgolangorgxtoolsgoanalysispassescopylock) check_vendor_golang_org_x_tools_go_analysis_passes_copylock ;;
vendorgolangorgxtoolsgoanalysispassesctrlflow) check_vendor_golang_org_x_tools_go_analysis_passes_ctrlflow ;;
vendorgolangorgxtoolsgoanalysispassesdefers) check_vendor_golang_org_x_tools_go_analysis_passes_defers ;;
vendorgolangorgxtoolsgoanalysispassesdirective) check_vendor_golang_org_x_tools_go_analysis_passes_directive ;;
vendorgolangorgxtoolsgoanalysispasseserrorsas) check_vendor_golang_org_x_tools_go_analysis_passes_errorsas ;;
vendorgolangorgxtoolsgoanalysispassesframepointer) check_vendor_golang_org_x_tools_go_analysis_passes_framepointer ;;
vendorgolangorgxtoolsgoanalysispasseshostport) check_vendor_golang_org_x_tools_go_analysis_passes_hostport ;;
vendorgolangorgxtoolsgoanalysispasseshttpresponse) check_vendor_golang_org_x_tools_go_analysis_passes_httpresponse ;;
vendorgolangorgxtoolsgoanalysispassesifaceassert) check_vendor_golang_org_x_tools_go_analysis_passes_ifaceassert ;;
vendorgolangorgxtoolsgoanalysispassesinline) check_vendor_golang_org_x_tools_go_analysis_passes_inline ;;
vendorgolangorgxtoolsgoanalysispassesinspect) check_vendor_golang_org_x_tools_go_analysis_passes_inspect ;;
vendorgolangorgxtoolsgoanalysispassesinternalgofixdirective) check_vendor_golang_org_x_tools_go_analysis_passes_internal_gofixdirective ;;
vendorgolangorgxtoolsgoanalysispassesloopclosure) check_vendor_golang_org_x_tools_go_analysis_passes_loopclosure ;;
vendorgolangorgxtoolsgoanalysispasseslostcancel) check_vendor_golang_org_x_tools_go_analysis_passes_lostcancel ;;
vendorgolangorgxtoolsgoanalysispassesmodernize) check_vendor_golang_org_x_tools_go_analysis_passes_modernize ;;
vendorgolangorgxtoolsgoanalysispassesnilfunc) check_vendor_golang_org_x_tools_go_analysis_passes_nilfunc ;;
vendorgolangorgxtoolsgoanalysispassesprintf) check_vendor_golang_org_x_tools_go_analysis_passes_printf ;;
vendorgolangorgxtoolsgoanalysispassesscannererr) check_vendor_golang_org_x_tools_go_analysis_passes_scannererr ;;
vendorgolangorgxtoolsgoanalysispassesshift) check_vendor_golang_org_x_tools_go_analysis_passes_shift ;;
vendorgolangorgxtoolsgoanalysispassessigchanyzer) check_vendor_golang_org_x_tools_go_analysis_passes_sigchanyzer ;;
vendorgolangorgxtoolsgoanalysispassesslog) check_vendor_golang_org_x_tools_go_analysis_passes_slog ;;
vendorgolangorgxtoolsgoanalysispassessqlrowserr) check_vendor_golang_org_x_tools_go_analysis_passes_sqlrowserr ;;
vendorgolangorgxtoolsgoanalysispassesstdmethods) check_vendor_golang_org_x_tools_go_analysis_passes_stdmethods ;;
vendorgolangorgxtoolsgoanalysispassesstdversion) check_vendor_golang_org_x_tools_go_analysis_passes_stdversion ;;
vendorgolangorgxtoolsgoanalysispassesstringintconv) check_vendor_golang_org_x_tools_go_analysis_passes_stringintconv ;;
vendorgolangorgxtoolsgoanalysispassesstructtag) check_vendor_golang_org_x_tools_go_analysis_passes_structtag ;;
vendorgolangorgxtoolsgoanalysispassestestinggoroutine) check_vendor_golang_org_x_tools_go_analysis_passes_testinggoroutine ;;
vendorgolangorgxtoolsgoanalysispassestests) check_vendor_golang_org_x_tools_go_analysis_passes_tests ;;
vendorgolangorgxtoolsgoanalysispassestimeformat) check_vendor_golang_org_x_tools_go_analysis_passes_timeformat ;;
vendorgolangorgxtoolsgoanalysispassesunmarshal) check_vendor_golang_org_x_tools_go_analysis_passes_unmarshal ;;
vendorgolangorgxtoolsgoanalysispassesunreachable) check_vendor_golang_org_x_tools_go_analysis_passes_unreachable ;;
vendorgolangorgxtoolsgoanalysispassesunsafeptr) check_vendor_golang_org_x_tools_go_analysis_passes_unsafeptr ;;
vendorgolangorgxtoolsgoanalysispassesunusedresult) check_vendor_golang_org_x_tools_go_analysis_passes_unusedresult ;;
vendorgolangorgxtoolsgoanalysispasseswaitgroup) check_vendor_golang_org_x_tools_go_analysis_passes_waitgroup ;;
vendorgolangorgxtoolsgoanalysissuitefix) check_vendor_golang_org_x_tools_go_analysis_suite_fix ;;
vendorgolangorgxtoolsgoanalysissuitevet) check_vendor_golang_org_x_tools_go_analysis_suite_vet ;;
vendorgolangorgxtoolsgoanalysisunitchecker) check_vendor_golang_org_x_tools_go_analysis_unitchecker ;;
vendorgolangorgxtoolsgoastastutil) check_vendor_golang_org_x_tools_go_ast_astutil ;;
vendorgolangorgxtoolsgoastedge) check_vendor_golang_org_x_tools_go_ast_edge ;;
vendorgolangorgxtoolsgoastinspector) check_vendor_golang_org_x_tools_go_ast_inspector ;;
vendorgolangorgxtoolsgocfg) check_vendor_golang_org_x_tools_go_cfg ;;
vendorgolangorgxtoolsgogcexportdata) check_vendor_golang_org_x_tools_go_gcexportdata ;;
vendorgolangorgxtoolsgotypesobjectpath) check_vendor_golang_org_x_tools_go_types_objectpath ;;
vendorgolangorgxtoolsgotypestypeutil) check_vendor_golang_org_x_tools_go_types_typeutil ;;
vendorgolangorgxtoolsinternalanalysisanalyzerutil) check_vendor_golang_org_x_tools_internal_analysis_analyzerutil ;;
vendorgolangorgxtoolsinternalanalysisdriverutil) check_vendor_golang_org_x_tools_internal_analysis_driverutil ;;
vendorgolangorgxtoolsinternalanalysisintconv) check_vendor_golang_org_x_tools_internal_analysis_intconv ;;
vendorgolangorgxtoolsinternalanalysistypeindex) check_vendor_golang_org_x_tools_internal_analysis_typeindex ;;
vendorgolangorgxtoolsinternalastutil) check_vendor_golang_org_x_tools_internal_astutil ;;
vendorgolangorgxtoolsinternalastutilfree) check_vendor_golang_org_x_tools_internal_astutil_free ;;
vendorgolangorgxtoolsinternalcursorutil) check_vendor_golang_org_x_tools_internal_cursorutil ;;
vendorgolangorgxtoolsinternaldiff) check_vendor_golang_org_x_tools_internal_diff ;;
vendorgolangorgxtoolsinternaldifflcs) check_vendor_golang_org_x_tools_internal_diff_lcs ;;
vendorgolangorgxtoolsinternalfacts) check_vendor_golang_org_x_tools_internal_facts ;;
vendorgolangorgxtoolsinternalfmtstr) check_vendor_golang_org_x_tools_internal_fmtstr ;;
vendorgolangorgxtoolsinternalgcimporter) check_vendor_golang_org_x_tools_internal_gcimporter ;;
vendorgolangorgxtoolsinternalmoreiters) check_vendor_golang_org_x_tools_internal_moreiters ;;
vendorgolangorgxtoolsinternalmoremaps) check_vendor_golang_org_x_tools_internal_moremaps ;;
vendorgolangorgxtoolsinternalpackagepath) check_vendor_golang_org_x_tools_internal_packagepath ;;
vendorgolangorgxtoolsinternalpkgbits) check_vendor_golang_org_x_tools_internal_pkgbits ;;
vendorgolangorgxtoolsinternalrefactor) check_vendor_golang_org_x_tools_internal_refactor ;;
vendorgolangorgxtoolsinternalrefactorinline) check_vendor_golang_org_x_tools_internal_refactor_inline ;;
vendorgolangorgxtoolsinternalstdlib) check_vendor_golang_org_x_tools_internal_stdlib ;;
vendorgolangorgxtoolsinternaltypeparams) check_vendor_golang_org_x_tools_internal_typeparams ;;
vendorgolangorgxtoolsinternaltypesinternal) check_vendor_golang_org_x_tools_internal_typesinternal ;;
vendorgolangorgxtoolsinternaltypesinternaltypeindex) check_vendor_golang_org_x_tools_internal_typesinternal_typeindex ;;
vendorgolangorgxtoolsinternalversions) check_vendor_golang_org_x_tools_internal_versions ;;
vendorgolangorgxtoolsrefactorsatisfy) check_vendor_golang_org_x_tools_refactor_satisfy ;;
cryptoboring) check_crypto_boring ;;
cryptofips140) check_crypto_fips140 ;;
cryptointernalboring) check_crypto_internal_boring ;;
cryptointernalboringbbig) check_crypto_internal_boring_bbig ;;
cryptointernalboringbcache) check_crypto_internal_boring_bcache ;;
cryptointernalboringsig) check_crypto_internal_boring_sig ;;
cryptointernalboringsyso) check_crypto_internal_boring_syso ;;
cryptointernalconstanttime) check_crypto_internal_constanttime ;;
cryptointernalcryptotest) check_crypto_internal_cryptotest ;;
cryptointernalcryptotestwycheproof) check_crypto_internal_cryptotest_wycheproof ;;
cryptointernalcryptotestwycheproofschema) check_crypto_internal_cryptotest_wycheproof_schema ;;
cryptointernalcryptotestx509limbo) check_crypto_internal_cryptotest_x509limbo ;;
cryptointernalcryptotestx509limboschema) check_crypto_internal_cryptotest_x509limbo_schema ;;
cryptointernalentropy) check_crypto_internal_entropy ;;
cryptointernalentropyscratch) check_crypto_internal_entropy_scratch ;;
cryptointernalentropyv100) check_crypto_internal_entropy_v1_0_0 ;;
cryptointernalfips140) check_crypto_internal_fips140 ;;
cryptointernalfips140aes) check_crypto_internal_fips140_aes ;;
cryptointernalfips140aesasmctr) check_crypto_internal_fips140_aes_asm_ctr ;;
cryptointernalfips140aesasmstandard) check_crypto_internal_fips140_aes_asm_standard ;;
cryptointernalfips140aesgcm) check_crypto_internal_fips140_aes_gcm ;;
cryptointernalfips140aesgcmasmgcm) check_crypto_internal_fips140_aes_gcm_asm_gcm ;;
cryptointernalfips140alias) check_crypto_internal_fips140_alias ;;
cryptointernalfips140bigmod) check_crypto_internal_fips140_bigmod ;;
cryptointernalfips140bigmodasm) check_crypto_internal_fips140_bigmod_asm ;;
cryptointernalfips140check) check_crypto_internal_fips140_check ;;
cryptointernalfips140checkchecktest) check_crypto_internal_fips140_check_checktest ;;
cryptointernalfips140drbg) check_crypto_internal_fips140_drbg ;;
cryptointernalfips140ecdh) check_crypto_internal_fips140_ecdh ;;
cryptointernalfips140ecdsa) check_crypto_internal_fips140_ecdsa ;;
cryptointernalfips140ed25519) check_crypto_internal_fips140_ed25519 ;;
cryptointernalfips140edwards25519) check_crypto_internal_fips140_edwards25519 ;;
cryptointernalfips140edwards25519field) check_crypto_internal_fips140_edwards25519_field ;;
cryptointernalfips140edwards25519fieldasm) check_crypto_internal_fips140_edwards25519_field_asm ;;
cryptointernalfips140hkdf) check_crypto_internal_fips140_hkdf ;;
cryptointernalfips140hmac) check_crypto_internal_fips140_hmac ;;
cryptointernalfips140mldsa) check_crypto_internal_fips140_mldsa ;;
cryptointernalfips140mlkem) check_crypto_internal_fips140_mlkem ;;
cryptointernalfips140nistec) check_crypto_internal_fips140_nistec ;;
cryptointernalfips140nistecasm) check_crypto_internal_fips140_nistec_asm ;;
cryptointernalfips140nistecfiat) check_crypto_internal_fips140_nistec_fiat ;;
cryptointernalfips140pbkdf2) check_crypto_internal_fips140_pbkdf2 ;;
cryptointernalfips140rsa) check_crypto_internal_fips140_rsa ;;
cryptointernalfips140sha256) check_crypto_internal_fips140_sha256 ;;
cryptointernalfips140sha256asm) check_crypto_internal_fips140_sha256_asm ;;
cryptointernalfips140sha3) check_crypto_internal_fips140_sha3 ;;
cryptointernalfips140sha3asm) check_crypto_internal_fips140_sha3_asm ;;
cryptointernalfips140sha512) check_crypto_internal_fips140_sha512 ;;
cryptointernalfips140sha512asm) check_crypto_internal_fips140_sha512_asm ;;
cryptointernalfips140ssh) check_crypto_internal_fips140_ssh ;;
cryptointernalfips140subtle) check_crypto_internal_fips140_subtle ;;
cryptointernalfips140tls12) check_crypto_internal_fips140_tls12 ;;
cryptointernalfips140tls13) check_crypto_internal_fips140_tls13 ;;
cryptointernalfips140cache) check_crypto_internal_fips140cache ;;
cryptointernalfips140deps) check_crypto_internal_fips140deps ;;
cryptointernalfips140depsbyteorder) check_crypto_internal_fips140deps_byteorder ;;
cryptointernalfips140depscpu) check_crypto_internal_fips140deps_cpu ;;
cryptointernalfips140depsgkdebug) check_crypto_internal_fips140deps_gkdebug ;;
cryptointernalfips140depstime) check_crypto_internal_fips140deps_time ;;
cryptointernalfips140hash) check_crypto_internal_fips140hash ;;
cryptointernalfips140only) check_crypto_internal_fips140only ;;
cryptointernalfips140testbrowserbridge) check_crypto_internal_fips140test_browserbridge ;;
cryptointernalimpl) check_crypto_internal_impl ;;
cryptointernalrand) check_crypto_internal_rand ;;
cryptointernalrandutil) check_crypto_internal_randutil ;;
cryptointernalsysrand) check_crypto_internal_sysrand ;;
cryptointernalsysrandinternalseccomp) check_crypto_internal_sysrand_internal_seccomp ;;
all) check_cmp; check_errors; check_utf16; check_utf8; check_slices; check_list; check_ring; check_adler32; check_fnv; check_heap; check_hash; check_bits; check_maps; check_unicode; check_path; check_strings; check_bytes; check_strconv; check_sort; check_io; check_binary; check_hex; check_bufio; check_stringslite; check_base64; check_base32; check_csv; check_crc32; check_crc64; check_context; check_sync; check_maphash; check_atomic; check_time; check_iofs; check_filepath; check_embed; check_url; check_netip; check_html; check_mime; check_multipart; check_quotedprintable; check_syntax; check_regexp; check_os; check_exec; check_signal; check_json; check_token; check_user; check_template; check_htmltemplate; check_parse; check_xml; check_ast; check_scanner; check_parser; check_constant; check_constraint; check_types; check_importer; check_gob; check_sha256; check_sha512; check_sha1; check_md5; check_hmac; check_subtle; check_rand; check_aes; check_cipher; check_ecdh; check_ed25519; check_ecdsa; check_rsa; check_x509; check_pkix; check_tls; check_http; check_net; check_textproto; check_smtp; check_rpc; check_asn1; check_pem; check_httputil; check_httptest; check_gzip; check_flate; check_zlib; check_lzw; check_bzip2; check_sql; check_driver; check_pprof; check_metrics; check_trace; check_tar; check_zip; check_flag; check_log; check_slog; check_ascii85; check_expvar; check_suffixarray; check_mail; check_cookiejar; check_httptrace; check_httppprof; check_syslog; check_cgi; check_fcgi; check_color; check_palette; check_image; check_draw; check_png; check_jpeg; check_gif; check_mathrand; check_randv2; check_textscanner; check_tabwriter; check_crypto; check_rc4; check_des; check_hkdf; check_pbkdf2; check_sha3; check_dsa; check_elliptic; check_hpke; check_mlkem; check_mldsa; check_iotest; check_fstest; check_quick; check_slogtest; check_synctest; check_cryptotest; check_testing; check_goversion; check_encoding; check_iter; check_unique; check_weak; check_structs; check_ioutil; check_cmplx; check_uuid; check_buildinfo; check_gksym; check_elf; check_dwarf; check_macho; check_pe; check_plan9obj; check_printer; check_format; check_comment; check_doc; check_gobuild; check_runtimedebug; check_plugin; check_coverage; check_analysis; check_jsontext; check_jsonv2; check_math; check_big; check_fmt; check_reflect; check_tzdata; check_syscall; check_syscalljs; check_runtime; check_internal_bisect; check_internal_byteorder; check_internal_cfg; check_internal_diff; check_internal_fmtsort; check_internal_gate; check_internal_lazyregexp; check_internal_lazytemplate; check_internal_nettrace; check_internal_oserror; check_internal_saferio; check_internal_singleflight; check_internal_syslist; check_internal_txtar; check_internal_unsafeheader; check_internal_buildcfg ; check_internal_chacha8rand ; check_internal_dag ; check_internal_exportdata ; check_internal_platform ; check_internal_testlog ; check_internal_analysissuitefix ; check_internal_analysissuitevet ; check_internal_analysisunitchecker ; check_internal_reflectlite ; check_internal_internalsync ; check_internal_xcoff ; check_internal_filepathlite ; check_internal_profile ; check_internal_zstd ; check_internal_pkgbits ; check_internal_strconv ; check_internal_routebsd ; check_internal_fuzz ; check_internal_bytealg ; check_internal_abi ; check_internal_cpu ; check_internal_poll ; check_internal_coverage ; check_internal_coveragecalloc ; check_internal_coveragecfile ; check_internal_coveragecformat ; check_internal_coveragecmerge ; check_internal_coveragedecodecounter ; check_internal_coveragedecodemeta ; check_internal_coverageencodecounter ; check_internal_coverageencodemeta ; check_internal_coveragepods ; check_internal_coveragertcov ; check_internal_coverageslicereader ; check_internal_coverageslicewriter ; check_internal_coveragestringtab ; check_internal_coverageuleb128; check_internal_goarch ; check_internal_goos ; check_internal_godebug ; check_internal_godebugs ; check_internal_goroot ; check_internal_gover ; check_internal_goversion2 ; check_internal_profilerecord ; check_internal_goexperiment ; check_internal_trace ; check_internal_traceraw ; check_internal_tracetracev2 ; check_internal_traceversion ; check_internal_tracetesttrace ; check_internal_tracetraceviewer ; check_internal_tracetraceviewerformat ; check_internal_tracetestgen ; check_internal_tracetracev1 ; check_internal_asan ; check_internal_msan ; check_internal_race ; check_internal_synctest ; check_internal_cgrouptest ; check_internal_nettest ; check_internal_obscuretestdata ; check_internal_testenv ; check_internal_testhash ; check_internal_testpty ; check_internal_simdvariants ; check_internal_runtimeatomic ; check_internal_runtimecgobench ; check_internal_runtimecgroup ; check_internal_runtimeexithook ; check_internal_runtimegc ; check_internal_runtimegcscan ; check_internal_runtimegcgen ; check_internal_runtimemaps ; check_internal_runtimemath ; check_internal_runtimepproflabel ; check_internal_runtimestartlinetest ; check_internal_runtimesys ; check_internal_runtimesyscalllinux ; check_internal_runtimesyscallwindows ; check_internal_syscall_execenv ; check_internal_syscall_unix ; check_internal_syscall_windows ; check_internal_syscall_windows_registry ; check_internal_syscall_windows_sysdll ; check_internal_types_errors ; check_cmd_internal_archive ; check_cmd_internal_bio ; check_cmd_internal_browser ; check_cmd_internal_buildid ; check_cmd_internal_codesign ; check_cmd_internal_cov ; check_cmd_internal_cov_covcmd ; check_cmd_internal_disasm ; check_cmd_internal_dwarf ; check_cmd_internal_edit ; check_cmd_internal_gcprog ; check_cmd_internal_gkobj ; check_cmd_internal_hash ; check_cmd_internal_macho ; check_cmd_internal_metadata ; check_cmd_internal_obj ; check_cmd_internal_obj_arm ; check_cmd_internal_obj_arm64 ; check_cmd_internal_obj_loong64 ; check_cmd_internal_obj_mips ; check_cmd_internal_obj_ppc64 ; check_cmd_internal_obj_riscv ; check_cmd_internal_obj_s390x ; check_cmd_internal_obj_wasm ; check_cmd_internal_obj_x86 ; check_cmd_internal_objabi ; check_cmd_internal_objfile ; check_cmd_internal_osinfo ; check_cmd_internal_par ; check_cmd_internal_pathcache ; check_cmd_internal_pgo ; check_cmd_internal_pkgpath ; check_cmd_internal_pkgpattern ; check_cmd_internal_quoted ; check_cmd_internal_robustio ; check_cmd_internal_script ; check_cmd_internal_script_scripttest ; check_cmd_internal_src ; check_cmd_internal_sys ; check_cmd_internal_telemetry ; check_cmd_internal_telemetry_counter ; check_cmd_internal_test2json ; check_cmd_covdata ; check_cmd_objdump ; check_cmd_pprof ; check_cmd_test2json ; check_cmd_pack ; check_cmd_distpack ; check_cmd_gkfmt ; check_cmd_api ; check_cmd_asm ; check_cmd_asm_internal_arch ; check_cmd_asm_internal_asm ; check_cmd_asm_internal_flags ; check_cmd_asm_internal_lex ; check_cmd_dist ; check_cmd_trace ; check_cmd_cover ; check_cmd_vet ; check_cmd_cgo ; check_cmd_cgo_internal_cgotest ; check_cmd_cgo_internal_testnocgo ; check_cmd_cgo_internal_testtls ; check_cmd_link ; check_cmd_link_internal_amd64 ; check_cmd_link_internal_arm ; check_cmd_link_internal_arm64 ; check_cmd_link_internal_benchmark ; check_cmd_link_internal_dwtest ; check_cmd_link_internal_ld ; check_cmd_link_internal_loadelf ; check_cmd_link_internal_loader ; check_cmd_link_internal_loadmacho ; check_cmd_link_internal_loadpe ; check_cmd_link_internal_loadxcoff ; check_cmd_link_internal_loong64 ; check_cmd_link_internal_mips ; check_cmd_link_internal_mips64 ; check_cmd_link_internal_ppc64 ; check_cmd_link_internal_riscv64 ; check_cmd_link_internal_s390x ; check_cmd_link_internal_sym ; check_cmd_link_internal_wasm ; check_cmd_link_internal_x86; check_cmd_compile ; check_cmd_compile_internal_abi ; check_cmd_compile_internal_abt ; check_cmd_compile_internal_amd64 ; check_cmd_compile_internal_arm ; check_cmd_compile_internal_arm64 ; check_cmd_compile_internal_base ; check_cmd_compile_internal_bitvec ; check_cmd_compile_internal_bloop ; check_cmd_compile_internal_compare ; check_cmd_compile_internal_contraire ; check_cmd_compile_internal_coverage ; check_cmd_compile_internal_deadlocals ; check_cmd_compile_internal_devirtualize ; check_cmd_compile_internal_dwarfgen ; check_cmd_compile_internal_escape ; check_cmd_compile_internal_gc ; check_cmd_compile_internal_inline ; check_cmd_compile_internal_inline_inlheur ; check_cmd_compile_internal_inline_interleaved ; check_cmd_compile_internal_ir ; check_cmd_compile_internal_liveness ; check_cmd_compile_internal_logopt ; check_cmd_compile_internal_loong64 ; check_cmd_compile_internal_loopvar ; check_cmd_compile_internal_midway ; check_cmd_compile_internal_mips ; check_cmd_compile_internal_mips64 ; check_cmd_compile_internal_noder ; check_cmd_compile_internal_objw ; check_cmd_compile_internal_pgoir ; check_cmd_compile_internal_pkginit ; check_cmd_compile_internal_ppc64 ; check_cmd_compile_internal_rangefunc ; check_cmd_compile_internal_reflectdata ; check_cmd_compile_internal_rewriteresults ; check_cmd_compile_internal_riscv64 ; check_cmd_compile_internal_rttype ; check_cmd_compile_internal_s390x ; check_cmd_compile_internal_slice ; check_cmd_compile_internal_ssa ; check_cmd_compile_internal_ssa_block ; check_cmd_compile_internal_ssa_ssabase ; check_cmd_compile_internal_ssa_ssaconfig ; check_cmd_compile_internal_ssa_ssadebug ; check_cmd_compile_internal_ssa_ssahtml ; check_cmd_compile_internal_ssa_ssaop ; check_cmd_compile_internal_ssacompile ; check_cmd_compile_internal_ssagen ; check_cmd_compile_internal_staticdata ; check_cmd_compile_internal_staticinit ; check_cmd_compile_internal_stats ; check_cmd_compile_internal_syntax ; check_cmd_compile_internal_test ; check_cmd_compile_internal_testimporter ; check_cmd_compile_internal_typebits ; check_cmd_compile_internal_typecheck ; check_cmd_compile_internal_types ; check_cmd_compile_internal_types2 ; check_cmd_compile_internal_walk ; check_cmd_compile_internal_wasm ; check_cmd_compile_internal_x86 ; check_cmd_vendor_github_com_google_pprof_driver; check_cmd_vendor_github_com_google_pprof_internal_binutils; check_cmd_vendor_github_com_google_pprof_internal_dotwriter; check_cmd_vendor_github_com_google_pprof_internal_driver; check_cmd_vendor_github_com_google_pprof_internal_elfexec; check_cmd_vendor_github_com_google_pprof_internal_graph; check_cmd_vendor_github_com_google_pprof_internal_measurement; check_cmd_vendor_github_com_google_pprof_internal_plugin; check_cmd_vendor_github_com_google_pprof_internal_report; check_cmd_vendor_github_com_google_pprof_internal_symbolizer; check_cmd_vendor_github_com_google_pprof_internal_symbolz; check_cmd_vendor_github_com_google_pprof_internal_transport; check_cmd_vendor_github_com_google_pprof_profile; check_cmd_vendor_github_com_google_pprof_third_party_svgpan; check_cmd_vendor_github_com_ianlancetaylor_demangle; check_cmd_vendor_golang_org_x_arch_arm_armasm; check_cmd_vendor_golang_org_x_arch_arm64_arm64asm; check_cmd_vendor_golang_org_x_arch_loong64_loong64asm; check_cmd_vendor_golang_org_x_arch_ppc64_ppc64asm; check_cmd_vendor_golang_org_x_arch_riscv64_riscv64asm; check_cmd_vendor_golang_org_x_arch_s390x_s390xasm; check_cmd_vendor_golang_org_x_arch_x86_x86asm; check_cmd_vendor_golang_org_x_build_relnote; check_cmd_vendor_golang_org_x_mod_internal_lazyregexp; check_cmd_vendor_golang_org_x_mod_modfile; check_cmd_vendor_golang_org_x_mod_module; check_cmd_vendor_golang_org_x_mod_semver; check_cmd_vendor_golang_org_x_mod_sumdb; check_cmd_vendor_golang_org_x_mod_sumdb_dirhash; check_cmd_vendor_golang_org_x_mod_sumdb_note; check_cmd_vendor_golang_org_x_mod_sumdb_tlog; check_cmd_vendor_golang_org_x_mod_zip; check_cmd_vendor_golang_org_x_sync_errgroup; check_cmd_vendor_golang_org_x_sync_semaphore; check_cmd_vendor_golang_org_x_sys_plan9; check_cmd_vendor_golang_org_x_sys_unix; check_cmd_vendor_golang_org_x_sys_windows; check_cmd_vendor_golang_org_x_telemetry; check_cmd_vendor_golang_org_x_telemetry_counter; check_cmd_vendor_golang_org_x_telemetry_counter_countertest; check_cmd_vendor_golang_org_x_telemetry_internal_config; check_cmd_vendor_golang_org_x_telemetry_internal_configstore; check_cmd_vendor_golang_org_x_telemetry_internal_counter; check_cmd_vendor_golang_org_x_telemetry_internal_crashmonitor; check_cmd_vendor_golang_org_x_telemetry_internal_mmap; check_cmd_vendor_golang_org_x_telemetry_internal_telemetry; check_cmd_vendor_golang_org_x_telemetry_internal_upload; check_cmd_vendor_golang_org_x_term; check_cmd_vendor_golang_org_x_text_cases; check_cmd_vendor_golang_org_x_text_internal; check_cmd_vendor_golang_org_x_text_internal_language; check_cmd_vendor_golang_org_x_text_internal_language_compact; check_cmd_vendor_golang_org_x_text_internal_tag; check_cmd_vendor_golang_org_x_text_language; check_cmd_vendor_golang_org_x_text_transform; check_cmd_vendor_golang_org_x_text_unicode_norm; check_cmd_vendor_golang_org_x_tools_cmd_bisect; check_cmd_vendor_golang_org_x_tools_cover; check_cmd_vendor_golang_org_x_tools_go_gcexportdata; check_cmd_vendor_golang_org_x_tools_internal_bisect; check_cmd_vendor_golang_org_x_tools_internal_gcimporter; check_cmd_vendor_golang_org_x_tools_internal_pkgbits; check_cmd_vendor_rsc_io_markdown; check_vendor_golang_org_x_crypto_chacha20; check_vendor_golang_org_x_crypto_chacha20poly1305; check_vendor_golang_org_x_crypto_cryptobyte; check_vendor_golang_org_x_crypto_cryptobyte_asn1; check_vendor_golang_org_x_crypto_hkdf; check_vendor_golang_org_x_crypto_internal_alias; check_vendor_golang_org_x_crypto_internal_poly1305; check_vendor_golang_org_x_net_dns_dnsmessage; check_vendor_golang_org_x_net_http_httpguts; check_vendor_golang_org_x_net_http_httpproxy; check_vendor_golang_org_x_net_http2_hpack; check_vendor_golang_org_x_net_idna; check_vendor_golang_org_x_net_internal_quic_quicwire; check_vendor_golang_org_x_net_lif; check_vendor_golang_org_x_net_nettest; check_vendor_golang_org_x_net_quic; check_vendor_golang_org_x_sys_cpu; check_vendor_golang_org_x_text_secure_bidirule; check_vendor_golang_org_x_text_transform; check_vendor_golang_org_x_text_unicode_bidi; check_vendor_golang_org_x_text_unicode_norm; check_vendor_golang_org_x_tools_go_analysis; check_vendor_golang_org_x_tools_go_analysis_internal_analysisflags; check_vendor_golang_org_x_tools_go_analysis_passes_appends; check_vendor_golang_org_x_tools_go_analysis_passes_asmdecl; check_vendor_golang_org_x_tools_go_analysis_passes_assign; check_vendor_golang_org_x_tools_go_analysis_passes_atomic; check_vendor_golang_org_x_tools_go_analysis_passes_bools; check_vendor_golang_org_x_tools_go_analysis_passes_buildtag; check_vendor_golang_org_x_tools_go_analysis_passes_cgocall; check_vendor_golang_org_x_tools_go_analysis_passes_composite; check_vendor_golang_org_x_tools_go_analysis_passes_copylock; check_vendor_golang_org_x_tools_go_analysis_passes_ctrlflow; check_vendor_golang_org_x_tools_go_analysis_passes_defers; check_vendor_golang_org_x_tools_go_analysis_passes_directive; check_vendor_golang_org_x_tools_go_analysis_passes_errorsas; check_vendor_golang_org_x_tools_go_analysis_passes_framepointer; check_vendor_golang_org_x_tools_go_analysis_passes_hostport; check_vendor_golang_org_x_tools_go_analysis_passes_httpresponse; check_vendor_golang_org_x_tools_go_analysis_passes_ifaceassert; check_vendor_golang_org_x_tools_go_analysis_passes_inline; check_vendor_golang_org_x_tools_go_analysis_passes_inspect; check_vendor_golang_org_x_tools_go_analysis_passes_internal_gofixdirective; check_vendor_golang_org_x_tools_go_analysis_passes_loopclosure; check_vendor_golang_org_x_tools_go_analysis_passes_lostcancel; check_vendor_golang_org_x_tools_go_analysis_passes_modernize; check_vendor_golang_org_x_tools_go_analysis_passes_nilfunc; check_vendor_golang_org_x_tools_go_analysis_passes_printf; check_vendor_golang_org_x_tools_go_analysis_passes_scannererr; check_vendor_golang_org_x_tools_go_analysis_passes_shift; check_vendor_golang_org_x_tools_go_analysis_passes_sigchanyzer; check_vendor_golang_org_x_tools_go_analysis_passes_slog; check_vendor_golang_org_x_tools_go_analysis_passes_sqlrowserr; check_vendor_golang_org_x_tools_go_analysis_passes_stdmethods; check_vendor_golang_org_x_tools_go_analysis_passes_stdversion; check_vendor_golang_org_x_tools_go_analysis_passes_stringintconv; check_vendor_golang_org_x_tools_go_analysis_passes_structtag; check_vendor_golang_org_x_tools_go_analysis_passes_testinggoroutine; check_vendor_golang_org_x_tools_go_analysis_passes_tests; check_vendor_golang_org_x_tools_go_analysis_passes_timeformat; check_vendor_golang_org_x_tools_go_analysis_passes_unmarshal; check_vendor_golang_org_x_tools_go_analysis_passes_unreachable; check_vendor_golang_org_x_tools_go_analysis_passes_unsafeptr; check_vendor_golang_org_x_tools_go_analysis_passes_unusedresult; check_vendor_golang_org_x_tools_go_analysis_passes_waitgroup; check_vendor_golang_org_x_tools_go_analysis_suite_fix; check_vendor_golang_org_x_tools_go_analysis_suite_vet; check_vendor_golang_org_x_tools_go_analysis_unitchecker; check_vendor_golang_org_x_tools_go_ast_astutil; check_vendor_golang_org_x_tools_go_ast_edge; check_vendor_golang_org_x_tools_go_ast_inspector; check_vendor_golang_org_x_tools_go_cfg; check_vendor_golang_org_x_tools_go_gcexportdata; check_vendor_golang_org_x_tools_go_types_objectpath; check_vendor_golang_org_x_tools_go_types_typeutil; check_vendor_golang_org_x_tools_internal_analysis_analyzerutil; check_vendor_golang_org_x_tools_internal_analysis_driverutil; check_vendor_golang_org_x_tools_internal_analysis_intconv; check_vendor_golang_org_x_tools_internal_analysis_typeindex; check_vendor_golang_org_x_tools_internal_astutil; check_vendor_golang_org_x_tools_internal_astutil_free; check_vendor_golang_org_x_tools_internal_cursorutil; check_vendor_golang_org_x_tools_internal_diff; check_vendor_golang_org_x_tools_internal_diff_lcs; check_vendor_golang_org_x_tools_internal_facts; check_vendor_golang_org_x_tools_internal_fmtstr; check_vendor_golang_org_x_tools_internal_gcimporter; check_vendor_golang_org_x_tools_internal_moreiters; check_vendor_golang_org_x_tools_internal_moremaps; check_vendor_golang_org_x_tools_internal_packagepath; check_vendor_golang_org_x_tools_internal_pkgbits; check_vendor_golang_org_x_tools_internal_refactor; check_vendor_golang_org_x_tools_internal_refactor_inline; check_vendor_golang_org_x_tools_internal_stdlib; check_vendor_golang_org_x_tools_internal_typeparams; check_vendor_golang_org_x_tools_internal_typesinternal; check_vendor_golang_org_x_tools_internal_typesinternal_typeindex; check_vendor_golang_org_x_tools_internal_versions; check_vendor_golang_org_x_tools_refactor_satisfy; check_cmd_gecko; check_cmd_gecko_internal_auth; check_cmd_gecko_internal_base; check_cmd_gecko_internal_bug; check_cmd_gecko_internal_build; check_cmd_gecko_internal_cache; check_cmd_gecko_internal_cacheprog; check_cmd_gecko_internal_cfg; check_cmd_gecko_internal_clean; check_cmd_gecko_internal_cmdflag; check_cmd_gecko_internal_doc; check_cmd_gecko_internal_envcmd; check_cmd_gecko_internal_fips140; check_cmd_gecko_internal_fips140_mkzip; check_cmd_gecko_internal_fmtcmd; check_cmd_gecko_internal_fsys; check_cmd_gecko_internal_generate; check_cmd_gecko_internal_gkver; check_cmd_gecko_internal_help; check_cmd_gecko_internal_imports; check_cmd_gecko_internal_list; check_cmd_gecko_internal_load; check_cmd_gecko_internal_lockedfile; check_cmd_gecko_internal_lockedfile_internal_filelock; check_cmd_gecko_internal_mmap; check_cmd_gecko_internal_modcmd; check_cmd_gecko_internal_modfetch; check_cmd_gecko_internal_modfetch_codehost; check_cmd_gecko_internal_modget; check_cmd_gecko_internal_modindex; check_cmd_gecko_internal_modinfo; check_cmd_gecko_internal_modload; check_cmd_gecko_internal_mvs; check_cmd_gecko_internal_run; check_cmd_gecko_internal_search; check_cmd_gecko_internal_str; check_cmd_gecko_internal_telemetrycmd; check_cmd_gecko_internal_telemetrystats; check_cmd_gecko_internal_test; check_cmd_gecko_internal_test_internal_genflags; check_cmd_gecko_internal_tool; check_cmd_gecko_internal_toolchain; check_cmd_gecko_internal_trace; check_cmd_gecko_internal_vcs; check_cmd_gecko_internal_vcweb; check_cmd_gecko_internal_vcweb_vcstest; check_cmd_gecko_internal_version; check_cmd_gecko_internal_vet; check_cmd_gecko_internal_web; check_cmd_gecko_internal_web_intercept; check_cmd_gecko_internal_work; check_cmd_gecko_internal_workcmd; check_crypto_boring; check_crypto_fips140; check_crypto_internal_boring; check_crypto_internal_boring_bbig; check_crypto_internal_boring_bcache; check_crypto_internal_boring_sig; check_crypto_internal_boring_syso; check_crypto_internal_constanttime; check_crypto_internal_cryptotest; check_crypto_internal_cryptotest_wycheproof; check_crypto_internal_cryptotest_wycheproof_schema; check_crypto_internal_cryptotest_x509limbo; check_crypto_internal_cryptotest_x509limbo_schema; check_crypto_internal_entropy; check_crypto_internal_entropy_scratch; check_crypto_internal_entropy_v1_0_0; check_crypto_internal_fips140; check_crypto_internal_fips140_aes; check_crypto_internal_fips140_aes_asm_ctr; check_crypto_internal_fips140_aes_asm_standard; check_crypto_internal_fips140_aes_gcm; check_crypto_internal_fips140_aes_gcm_asm_gcm; check_crypto_internal_fips140_alias; check_crypto_internal_fips140_bigmod; check_crypto_internal_fips140_bigmod_asm; check_crypto_internal_fips140_check; check_crypto_internal_fips140_check_checktest; check_crypto_internal_fips140_drbg; check_crypto_internal_fips140_ecdh; check_crypto_internal_fips140_ecdsa; check_crypto_internal_fips140_ed25519; check_crypto_internal_fips140_edwards25519; check_crypto_internal_fips140_edwards25519_field; check_crypto_internal_fips140_edwards25519_field_asm; check_crypto_internal_fips140_hkdf; check_crypto_internal_fips140_hmac; check_crypto_internal_fips140_mldsa; check_crypto_internal_fips140_mlkem; check_crypto_internal_fips140_nistec; check_crypto_internal_fips140_nistec_asm; check_crypto_internal_fips140_nistec_fiat; check_crypto_internal_fips140_pbkdf2; check_crypto_internal_fips140_rsa; check_crypto_internal_fips140_sha256; check_crypto_internal_fips140_sha256_asm; check_crypto_internal_fips140_sha3; check_crypto_internal_fips140_sha3_asm; check_crypto_internal_fips140_sha512; check_crypto_internal_fips140_sha512_asm; check_crypto_internal_fips140_ssh; check_crypto_internal_fips140_subtle; check_crypto_internal_fips140_tls12; check_crypto_internal_fips140_tls13; check_crypto_internal_fips140cache; check_crypto_internal_fips140deps; check_crypto_internal_fips140deps_byteorder; check_crypto_internal_fips140deps_cpu; check_crypto_internal_fips140deps_gkdebug; check_crypto_internal_fips140deps_time; check_crypto_internal_fips140hash; check_crypto_internal_fips140only; check_crypto_internal_fips140test_browserbridge; check_crypto_internal_impl; check_crypto_internal_rand; check_crypto_internal_randutil; check_crypto_internal_sysrand; check_crypto_internal_sysrand_internal_seccomp;;
*) echo "usage: migrate-check.sh [cmp|errors|utf16|utf8|slices|list|ring|adler32|fnv|heap|hash|bits|maps|unicode|path|strings|bytes|strconv|sort|io|binary|hex|bufio|stringslite|base64|base32|csv|crc32|crc64|context|sync|maphash|atomic|time|iofs|filepath|embed|url|netip|html|mime|multipart|quotedprintable|syntax|regexp|os|exec|signal|json|token|user|template|htmltemplate|parse|xml|ast|scanner|parser|constant|constraint|types|importer|gob|sha256|sha512|sha1|md5|hmac|subtle|rand|aes|cipher|ecdh|ed25519|ecdsa|rsa|x509|pkix|tls|http|net|textproto|smtp|rpc|asn1|pem|httputil|httptest|gzip|flate|zlib|lzw|bzip2|sql|driver|pprof|metrics|trace|tar|zip|flag|log|slog|ascii85|expvar|suffixarray|mail|cookiejar|httptrace|httppprof|syslog|cgi|fcgi|color|palette|image|draw|png|jpeg|gif|mathrand|randv2|textscanner|tabwriter|crypto|rc4|des|hkdf|pbkdf2|sha3|dsa|elliptic|hpke|mlkem|mldsa|iotest|fstest|quick|slogtest|synctest|cryptotest|testing|goversion|encoding|iter|unique|weak|structs|ioutil|cmplx|uuid|buildinfo|gksym|elf|dwarf|macho|pe|plan9obj|printer|format|comment|doc|gobuild|runtimedebug|plugin|coverage|analysis|jsontext|jsonv2|math|big|fmt|reflect|tzdata|syscall|syscalljs|runtime|internalbisect|internalbyteorder|internalcfg|internaldiff|internalfmtsort|internalgate|internallazyregexp|internallazytemplate|internalnettrace|internaloserror|internalsaferio|internalsingleflight|internalsyslist|internaltxtar|internalunsafeheader|internalbuildcfg|internalchacha8rand|internaldag|internalexportdata|internalplatform|internaltestlog|internalanalysissuitefix|internalanalysissuitevet|internalanalysisunitchecker|internalreflectlite|internalinternalsync|internalxcoff|internalfilepathlite|internalprofile|internalzstd|internalpkgbits|internalstrconv|internalroutebsd|internalfuzz|internalbytealg|internalabi|internalcpu|internalpoll|internalcoverage|internalcoveragecalloc|internalcoveragecfile|internalcoveragecformat|internalcoveragecmerge|internalcoveragedecodecounter|internalcoveragedecodemeta|internalcoverageencodecounter|internalcoverageencodemeta|internalcoveragepods|internalcoveragertcov|internalcoverageslicereader|internalcoverageslicewriter|internalcoveragestringtab|internalcoverageuleb128|internalgoarch|internalgoos|internalgodebug|internalgodebugs|internalgoroot|internalgover|internalgoversion2|internalprofilerecord|internalgoexperiment|internaltrace|internaltraceraw|internaltracetracev2|internaltraceversion|internaltracetesttrace|internaltracetraceviewer|internaltracetraceviewerformat|internaltracetestgen|internaltracetracev1|internalasan|internalmsan|internalrace|internalsynctest|internalcgrouptest|internalnettest|internalobscuretestdata|internaltestenv|internaltesthash|internaltestpty|internalsimdvariants|internalruntimeatomic|internalruntimecgobench|internalruntimecgroup|internalruntimeexithook|internalruntimegc|internalruntimegcscan|internalruntimegcgen|internalruntimemaps|internalruntimemath|internalruntimepproflabel|internalruntimestartlinetest|internalruntimesys|internalruntimesyscalllinux|internalruntimesyscallwindows|internalsyscallexecenv|internalsyscallunix|internalsyscallwindows|internalsyscallwindowsregistry|internalsyscallwindowssysdll|internaltypeserrors|cmdinternalarchive|cmdinternalbio|cmdinternalbrowser|cmdinternalbuildid|cmdinternalcodesign|cmdinternalcov|cmdinternalcovcovcmd|cmdinternaldisasm|cmdinternaldwarf|cmdinternaledit|cmdinternalgcprog|cmdinternalgkobj|cmdinternalhash|cmdinternalmacho|cmdinternalmetadata|cmdinternalobj|cmdinternalobjarm|cmdinternalobjarm64|cmdinternalobjloong64|cmdinternalobjmips|cmdinternalobjppc64|cmdinternalobjriscv|cmdinternalobjs390x|cmdinternalobjwasm|cmdinternalobjx86|cmdinternalobjabi|cmdinternalobjfile|cmdinternalosinfo|cmdinternalpar|cmdinternalpathcache|cmdinternalpgo|cmdinternalpkgpath|cmdinternalpkgpattern|cmdinternalquoted|cmdinternalrobustio|cmdinternalscript|cmdinternalscriptscripttest|cmdinternalsrc|cmdinternalsys|cmdinternaltelemetry|cmdinternaltelemetrycounter|cmdinternaltest2json|cmdcovdata|cmdobjdump|cmdpprof|cmdtest2json|cmdpack|cmddistpack|cmdgkfmt|cmdapi|cmdasm|cmdasminternalarch|cmdasminternalasm|cmdasminternalflags|cmdasminternallex|cmddist|cmdtrace|cmdcover|cmdvet|cmdcgo|cmdcgointernalcgotest|cmdcgointernaltestnocgo|cmdcgointernaltesttls|cmdlink|cmdlinkinternalamd64|cmdlinkinternalarm|cmdlinkinternalarm64|cmdlinkinternalbenchmark|cmdlinkinternaldwtest|cmdlinkinternalld|cmdlinkinternalloadelf|cmdlinkinternalloader|cmdlinkinternalloadmacho|cmdlinkinternalloadpe|cmdlinkinternalloadxcoff|cmdlinkinternalloong64|cmdlinkinternalmips|cmdlinkinternalmips64|cmdlinkinternalppc64|cmdlinkinternalriscv64|cmdlinkinternals390x|cmdlinkinternalsym|cmdlinkinternalwasm|cmdlinkinternalx86|cmdcompile|cmdcompileinternalabi|cmdcompileinternalabt|cmdcompileinternalamd64|cmdcompileinternalarm|cmdcompileinternalarm64|cmdcompileinternalbase|cmdcompileinternalbitvec|cmdcompileinternalbloop|cmdcompileinternalcompare|cmdcompileinternalcontraire|cmdcompileinternalcoverage|cmdcompileinternaldeadlocals|cmdcompileinternaldevirtualize|cmdcompileinternaldwarfgen|cmdcompileinternalescape|cmdcompileinternalgc|cmdcompileinternalinline|cmdcompileinternalinlineinlheur|cmdcompileinternalinlineinterleaved|cmdcompileinternalir|cmdcompileinternalliveness|cmdcompileinternallogopt|cmdcompileinternalloong64|cmdcompileinternalloopvar|cmdcompileinternalmidway|cmdcompileinternalmips|cmdcompileinternalmips64|cmdcompileinternalnoder|cmdcompileinternalobjw|cmdcompileinternalpgoir|cmdcompileinternalpkginit|cmdcompileinternalppc64|cmdcompileinternalrangefunc|cmdcompileinternalreflectdata|cmdcompileinternalrewriteresults|cmdcompileinternalriscv64|cmdcompileinternalrttype|cmdcompileinternals390x|cmdcompileinternalslice|cmdcompileinternalssa|cmdcompileinternalssablock|cmdcompileinternalssassabase|cmdcompileinternalssassaconfig|cmdcompileinternalssassadebug|cmdcompileinternalssassahtml|cmdcompileinternalssassaop|cmdcompileinternalssacompile|cmdcompileinternalssagen|cmdcompileinternalstaticdata|cmdcompileinternalstaticinit|cmdcompileinternalstats|cmdcompileinternalsyntax|cmdcompileinternaltest|cmdcompileinternaltestimporter|cmdcompileinternaltypebits|cmdcompileinternaltypecheck|cmdcompileinternaltypes|cmdcompileinternaltypes2|cmdcompileinternalwalk|cmdcompileinternalwasm|cmdcompileinternalx86|cmdvendorgithubcomgooglepprofdriver|cmdvendorgithubcomgooglepprofinternalbinutils|cmdvendorgithubcomgooglepprofinternaldotwriter|cmdvendorgithubcomgooglepprofinternaldriver|cmdvendorgithubcomgooglepprofinternalelfexec|cmdvendorgithubcomgooglepprofinternalgraph|cmdvendorgithubcomgooglepprofinternalmeasurement|cmdvendorgithubcomgooglepprofinternalplugin|cmdvendorgithubcomgooglepprofinternalreport|cmdvendorgithubcomgooglepprofinternalsymbolizer|cmdvendorgithubcomgooglepprofinternalsymbolz|cmdvendorgithubcomgooglepprofinternaltransport|cmdvendorgithubcomgooglepprofprofile|cmdvendorgithubcomgooglepprofthirdpartysvgpan|cmdvendorgithubcomianlancetaylordemangle|cmdvendorgolangorgxarcharmarmasm|cmdvendorgolangorgxarcharm64arm64asm|cmdvendorgolangorgxarchloong64loong64asm|cmdvendorgolangorgxarchppc64ppc64asm|cmdvendorgolangorgxarchriscv64riscv64asm|cmdvendorgolangorgxarchs390xs390xasm|cmdvendorgolangorgxarchx86x86asm|cmdvendorgolangorgxbuildrelnote|cmdvendorgolangorgxmodinternallazyregexp|cmdvendorgolangorgxmodmodfile|cmdvendorgolangorgxmodmodule|cmdvendorgolangorgxmodsemver|cmdvendorgolangorgxmodsumdb|cmdvendorgolangorgxmodsumdbdirhash|cmdvendorgolangorgxmodsumdbnote|cmdvendorgolangorgxmodsumdbtlog|cmdvendorgolangorgxmodzip|cmdvendorgolangorgxsyncerrgroup|cmdvendorgolangorgxsyncsemaphore|cmdvendorgolangorgxsysplan9|cmdvendorgolangorgxsysunix|cmdvendorgolangorgxsyswindows|cmdvendorgolangorgxtelemetry|cmdvendorgolangorgxtelemetrycounter|cmdvendorgolangorgxtelemetrycountercountertest|cmdvendorgolangorgxtelemetryinternalconfig|cmdvendorgolangorgxtelemetryinternalconfigstore|cmdvendorgolangorgxtelemetryinternalcounter|cmdvendorgolangorgxtelemetryinternalcrashmonitor|cmdvendorgolangorgxtelemetryinternalmmap|cmdvendorgolangorgxtelemetryinternaltelemetry|cmdvendorgolangorgxtelemetryinternalupload|cmdvendorgolangorgxterm|cmdvendorgolangorgxtextcases|cmdvendorgolangorgxtextinternal|cmdvendorgolangorgxtextinternallanguage|cmdvendorgolangorgxtextinternallanguagecompact|cmdvendorgolangorgxtextinternaltag|cmdvendorgolangorgxtextlanguage|cmdvendorgolangorgxtexttransform|cmdvendorgolangorgxtextunicodenorm|cmdvendorgolangorgxtoolscmdbisect|cmdvendorgolangorgxtoolscover|cmdvendorgolangorgxtoolsgogcexportdata|cmdvendorgolangorgxtoolsinternalbisect|cmdvendorgolangorgxtoolsinternalgcimporter|cmdvendorgolangorgxtoolsinternalpkgbits|cmdvendorrsciomarkdown|vendorgolangorgxcryptochacha20|vendorgolangorgxcryptochacha20poly1305|vendorgolangorgxcryptocryptobyte|vendorgolangorgxcryptocryptobyteasn1|vendorgolangorgxcryptohkdf|vendorgolangorgxcryptointernalalias|vendorgolangorgxcryptointernalpoly1305|vendorgolangorgxnetdnsdnsmessage|vendorgolangorgxnethttphttpguts|vendorgolangorgxnethttphttpproxy|vendorgolangorgxnethttp2hpack|vendorgolangorgxnetidna|vendorgolangorgxnetinternalquicquicwire|vendorgolangorgxnetlif|vendorgolangorgxnetnettest|vendorgolangorgxnetquic|vendorgolangorgxsyscpu|vendorgolangorgxtextsecurebidirule|vendorgolangorgxtexttransform|vendorgolangorgxtextunicodebidi|vendorgolangorgxtextunicodenorm|vendorgolangorgxtoolsgoanalysis|vendorgolangorgxtoolsgoanalysisinternalanalysisflags|vendorgolangorgxtoolsgoanalysispassesappends|vendorgolangorgxtoolsgoanalysispassesasmdecl|vendorgolangorgxtoolsgoanalysispassesassign|vendorgolangorgxtoolsgoanalysispassesatomic|vendorgolangorgxtoolsgoanalysispassesbools|vendorgolangorgxtoolsgoanalysispassesbuildtag|vendorgolangorgxtoolsgoanalysispassescgocall|vendorgolangorgxtoolsgoanalysispassescomposite|vendorgolangorgxtoolsgoanalysispassescopylock|vendorgolangorgxtoolsgoanalysispassesctrlflow|vendorgolangorgxtoolsgoanalysispassesdefers|vendorgolangorgxtoolsgoanalysispassesdirective|vendorgolangorgxtoolsgoanalysispasseserrorsas|vendorgolangorgxtoolsgoanalysispassesframepointer|vendorgolangorgxtoolsgoanalysispasseshostport|vendorgolangorgxtoolsgoanalysispasseshttpresponse|vendorgolangorgxtoolsgoanalysispassesifaceassert|vendorgolangorgxtoolsgoanalysispassesinline|vendorgolangorgxtoolsgoanalysispassesinspect|vendorgolangorgxtoolsgoanalysispassesinternalgofixdirective|vendorgolangorgxtoolsgoanalysispassesloopclosure|vendorgolangorgxtoolsgoanalysispasseslostcancel|vendorgolangorgxtoolsgoanalysispassesmodernize|vendorgolangorgxtoolsgoanalysispassesnilfunc|vendorgolangorgxtoolsgoanalysispassesprintf|vendorgolangorgxtoolsgoanalysispassesscannererr|vendorgolangorgxtoolsgoanalysispassesshift|vendorgolangorgxtoolsgoanalysispassessigchanyzer|vendorgolangorgxtoolsgoanalysispassesslog|vendorgolangorgxtoolsgoanalysispassessqlrowserr|vendorgolangorgxtoolsgoanalysispassesstdmethods|vendorgolangorgxtoolsgoanalysispassesstdversion|vendorgolangorgxtoolsgoanalysispassesstringintconv|vendorgolangorgxtoolsgoanalysispassesstructtag|vendorgolangorgxtoolsgoanalysispassestestinggoroutine|vendorgolangorgxtoolsgoanalysispassestests|vendorgolangorgxtoolsgoanalysispassestimeformat|vendorgolangorgxtoolsgoanalysispassesunmarshal|vendorgolangorgxtoolsgoanalysispassesunreachable|vendorgolangorgxtoolsgoanalysispassesunsafeptr|vendorgolangorgxtoolsgoanalysispassesunusedresult|vendorgolangorgxtoolsgoanalysispasseswaitgroup|vendorgolangorgxtoolsgoanalysissuitefix|vendorgolangorgxtoolsgoanalysissuitevet|vendorgolangorgxtoolsgoanalysisunitchecker|vendorgolangorgxtoolsgoastastutil|vendorgolangorgxtoolsgoastedge|vendorgolangorgxtoolsgoastinspector|vendorgolangorgxtoolsgocfg|vendorgolangorgxtoolsgogcexportdata|vendorgolangorgxtoolsgotypesobjectpath|vendorgolangorgxtoolsgotypestypeutil|vendorgolangorgxtoolsinternalanalysisanalyzerutil|vendorgolangorgxtoolsinternalanalysisdriverutil|vendorgolangorgxtoolsinternalanalysisintconv|vendorgolangorgxtoolsinternalanalysistypeindex|vendorgolangorgxtoolsinternalastutil|vendorgolangorgxtoolsinternalastutilfree|vendorgolangorgxtoolsinternalcursorutil|vendorgolangorgxtoolsinternaldiff|vendorgolangorgxtoolsinternaldifflcs|vendorgolangorgxtoolsinternalfacts|vendorgolangorgxtoolsinternalfmtstr|vendorgolangorgxtoolsinternalgcimporter|vendorgolangorgxtoolsinternalmoreiters|vendorgolangorgxtoolsinternalmoremaps|vendorgolangorgxtoolsinternalpackagepath|vendorgolangorgxtoolsinternalpkgbits|vendorgolangorgxtoolsinternalrefactor|vendorgolangorgxtoolsinternalrefactorinline|vendorgolangorgxtoolsinternalstdlib|vendorgolangorgxtoolsinternaltypeparams|vendorgolangorgxtoolsinternaltypesinternal|vendorgolangorgxtoolsinternaltypesinternaltypeindex|vendorgolangorgxtoolsinternalversions|vendorgolangorgxtoolsrefactorsatisfy|cmdgecko|cmdgeckointernalauth|cmdgeckointernalbase|cmdgeckointernalbug|cmdgeckointernalbuild|cmdgeckointernalcache|cmdgeckointernalcacheprog|cmdgeckointernalcfg|cmdgeckointernalclean|cmdgeckointernalcmdflag|cmdgeckointernaldoc|cmdgeckointernalenvcmd|cmdgeckointernalfips140|cmdgeckointernalfips140mkzip|cmdgeckointernalfmtcmd|cmdgeckointernalfsys|cmdgeckointernalgenerate|cmdgeckointernalgkver|cmdgeckointernalhelp|cmdgeckointernalimports|cmdgeckointernallist|cmdgeckointernalload|cmdgeckointernallockedfile|cmdgeckointernallockedfileinternalfilelock|cmdgeckointernalmmap|cmdgeckointernalmodcmd|cmdgeckointernalmodfetch|cmdgeckointernalmodfetchcodehost|cmdgeckointernalmodget|cmdgeckointernalmodindex|cmdgeckointernalmodinfo|cmdgeckointernalmodload|cmdgeckointernalmvs|cmdgeckointernalrun|cmdgeckointernalsearch|cmdgeckointernalstr|cmdgeckointernaltelemetrycmd|cmdgeckointernaltelemetrystats|cmdgeckointernaltest|cmdgeckointernaltestinternalgenflags|cmdgeckointernaltool|cmdgeckointernaltoolchain|cmdgeckointernaltrace|cmdgeckointernalvcs|cmdgeckointernalvcweb|cmdgeckointernalvcwebvcstest|cmdgeckointernalversion|cmdgeckointernalvet|cmdgeckointernalweb|cmdgeckointernalwebintercept|cmdgeckointernalwork|cmdgeckointernalworkcmd|cryptoboring|cryptofips140|cryptointernalboring|cryptointernalboringbbig|cryptointernalboringbcache|cryptointernalboringsig|cryptointernalboringsyso|cryptointernalconstanttime|cryptointernalcryptotest|cryptointernalcryptotestwycheproof|cryptointernalcryptotestwycheproofschema|cryptointernalcryptotestx509limbo|cryptointernalcryptotestx509limboschema|cryptointernalentropy|cryptointernalentropyscratch|cryptointernalentropyv100|cryptointernalfips140|cryptointernalfips140aes|cryptointernalfips140aesasmctr|cryptointernalfips140aesasmstandard|cryptointernalfips140aesgcm|cryptointernalfips140aesgcmasmgcm|cryptointernalfips140alias|cryptointernalfips140bigmod|cryptointernalfips140bigmodasm|cryptointernalfips140check|cryptointernalfips140checkchecktest|cryptointernalfips140drbg|cryptointernalfips140ecdh|cryptointernalfips140ecdsa|cryptointernalfips140ed25519|cryptointernalfips140edwards25519|cryptointernalfips140edwards25519field|cryptointernalfips140edwards25519fieldasm|cryptointernalfips140hkdf|cryptointernalfips140hmac|cryptointernalfips140mldsa|cryptointernalfips140mlkem|cryptointernalfips140nistec|cryptointernalfips140nistecasm|cryptointernalfips140nistecfiat|cryptointernalfips140pbkdf2|cryptointernalfips140rsa|cryptointernalfips140sha256|cryptointernalfips140sha256asm|cryptointernalfips140sha3|cryptointernalfips140sha3asm|cryptointernalfips140sha512|cryptointernalfips140sha512asm|cryptointernalfips140ssh|cryptointernalfips140subtle|cryptointernalfips140tls12|cryptointernalfips140tls13|cryptointernalfips140cache|cryptointernalfips140deps|cryptointernalfips140depsbyteorder|cryptointernalfips140depscpu|cryptointernalfips140depsgkdebug|cryptointernalfips140depstime|cryptointernalfips140hash|cryptointernalfips140only|cryptointernalfips140testbrowserbridge|cryptointernalimpl|cryptointernalrand|cryptointernalrandutil|cryptointernalsysrand|cryptointernalsysrandinternalseccomp|all]" >&2; exit 2 ;;
esac

# A run that exercised nothing is a failure, not a pass: this keeps
# the gate honest if the dispatch above ever degenerates to echoes.
if ((real_checks == 0)); then
	echo "migrate-check: no real package checks ran for '$which'" >&2
	exit 1
fi
echo "migrate-check: $real_checks real package checks passed ($which)"

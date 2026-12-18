// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "fmt"

func main() {
	m := map[string]int{}
	for i := 0; i < 20000; i++ {
		key := string(rune('a' + i%7))
		m[key] = m[key] + i
	}
	total := 0
	for k := 0; k < 7; k++ {
		total += m[string(rune('a'+k))]
	}
	fmt.Println(total)
}

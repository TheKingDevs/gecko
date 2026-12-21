// Command parity is the Go reference for examples/projects/parity/gecko/main.gk.
package main

import "fmt"

func main() {
	m := map[string]int{}
	for i := 0; i < 10000000; i++ {
		key := string(rune('a' + i%7))
		m[key] = m[key] + i
	}
	total := 0
	for k := 0; k < 7; k++ {
		total += m[string(rune('a'+k))]
	}
	fmt.Println(total)
}

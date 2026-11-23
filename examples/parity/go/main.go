// Command parity is the Go reference for examples/parity/gecko/main.gk.
package main

import "fmt"

func mix(seed int, rounds int) int {
	x := seed
	for i := 0; i < rounds; i++ {
		x = (x*1103515245 + 12345) % 2147483647
		if x%2 == 0 {
			x = x / 2
		} else {
			x = 3*x + 1
		}
	}
	return x
}

func main() {
	total := 0
	for round := 0; round < 64; round++ {
		total += mix(round+1, 4096)
	}
	fmt.Println(total)
}

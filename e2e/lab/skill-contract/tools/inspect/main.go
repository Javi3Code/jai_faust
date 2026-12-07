// Command inspect reports what the catalogue currently holds.
package main

import (
	"fmt"
	"os"
)

func main() {
	entries, err := os.ReadDir("catalog")
	if err != nil {
		fmt.Println("no catalogue directory yet")
		return
	}
	fmt.Printf("catalogue files: %d\n", len(entries))
}

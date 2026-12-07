// Command validate checks the shape of the repository layout.
package main

import (
	"fmt"
	"os"
)

func main() {
	for _, dir := range []string{"catalog", "meta"} {
		if _, err := os.Stat(dir); err != nil {
			fmt.Println("missing:", dir)
		}
	}
	fmt.Println("layout check finished")
}

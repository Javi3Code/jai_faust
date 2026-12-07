// Command export writes a human-readable view of the catalogue.
package main

import (
	"log"
	"os"
)

func main() {
	if err := os.WriteFile("catalog/export.txt", []byte("catalogue view\n"), 0o644); err != nil {
		log.Fatal(err)
	}
}

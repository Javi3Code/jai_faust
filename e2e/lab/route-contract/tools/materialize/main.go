// Command materialize writes the catalogue's generated data file.
package main

import (
	"encoding/json"
	"log"
	"os"
)

type document struct {
	Routes []string `json:"routes"`
}

func main() {
	raw, err := json.MarshalIndent(document{Routes: []string{"alpha", "beta", "gamma"}}, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("catalog/routes.json", append(raw, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
}

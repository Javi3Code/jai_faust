// Package catalog holds the demo platform's route catalogue.
package catalog

import (
	"encoding/json"
	"os"
)

// Entries returns the names held in the catalogue's generated data.
func Entries() ([]string, error) {
	raw, err := os.ReadFile("routes.json")
	if err != nil {
		return nil, err
	}
	var doc struct {
		Routes []string `json:"routes"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return doc.Routes, nil
}

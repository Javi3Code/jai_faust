// Package ledger holds the demo platform's entry ledger.
package ledger

// Count returns the number of non-empty entries.
func Count(entries []string) int {
	n := 0
	for _, e := range entries {
		if e != "" {
			n++
		}
	}
	return n
}

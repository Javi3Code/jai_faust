// Command bench is the external runner and scorer of SPEC §12 agentic
// flows (cold-build-test): it executes the two-arm loop against a
// candidate repository and scores artifact trees deterministically. It
// imports the bench package and nothing from the jai_faust CLI internals, so
// the jai_faust binary stays untouched.
package main

import (
	"os"

	"github.com/Javi3Code/jai_faust/v2/bench"
)

func main() {
	os.Exit(bench.CLI(os.Args[1:], os.Stdout, os.Stderr))
}

// Command faust reads a committed faust.yml and gives humans and agents the
// same machine-checkable answer about the repository. argv[0] dispatch: the
// binary is also installed as `ws`; both names run identical code (SPEC §1.1).
package main

import (
	"os"
	"path/filepath"

	"github.com/Javi3Code/faust/internal/cli"
)

// version is overridden at build time: -ldflags "-X main.version=<tag>".
var version = "dev"

func main() {
	prog := filepath.Base(os.Args[0])
	if prog != "faust" && prog != "ws" {
		prog = "faust"
	}
	os.Exit(cli.Main(os.Args[1:], prog, os.Stdout, os.Stderr, version))
}

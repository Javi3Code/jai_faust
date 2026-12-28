package cli

import (
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/schema"
)

func TestSchemaCommandTreeRootsParityWithContractCommands(t *testing.T) {
	roots := map[string]bool{}
	for _, cmd := range schema.Build().Commands {
		root, _, _ := strings.Cut(cmd.Name, " ")
		roots[root] = true
	}
	for root := range roots {
		if !contractCommands[root] {
			t.Errorf("served command tree root %q is not in contractCommands (the CLI registry)", root)
		}
	}
	for root := range contractCommands {
		if !roots[root] {
			t.Errorf("contractCommands[%q] = true but the served command tree serves no command with that root", root)
		}
	}
}

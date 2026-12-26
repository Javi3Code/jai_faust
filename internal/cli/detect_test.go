package cli

// Structural pins for `jai_faust detect` (S7.1-S7.3, Risk item 6: no silent
// authority regression):
//
//   - the grep-level check: internal/cli/detect.go imports no writer package
//     and calls no write/spawn/network symbol, so no code path from detect can
//     reach manifest Edit/Save, the lockfile, grants or any write;
//   - `detect` is a member of the SPEC §4.3 command tree (`contractCommands`)
//     and of the served `schema --json` command tree as a read command with
//     `--json` mandatory;
//   - the help text names it.

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestDetectSourceHasNoWritePath is the grep-level half of the "detect is a
// draft, never authority" proof (S7.1): the implementation may read the
// manifest and walk the tree, and nothing else.
func TestDetectSourceHasNoWritePath(t *testing.T) {
	src, err := os.ReadFile("detect.go")
	if err != nil {
		t.Fatalf("read internal/cli/detect.go: %v", err)
	}
	text := string(src)

	// (a) Import allowlist: a read verb may import the manifest parser and
	// the validator (which only reads), the filesystem path helpers and pure
	// stdlib string/sort/io packages — never a writer, grant, lock, index,
	// suite or process package.
	allowedImports := map[string]bool{
		"fmt":           true,
		"io":            true,
		"io/fs":         true,
		"os":            true,
		"path":          true,
		"path/filepath": true,
		"sort":          true,
		"strings":       true,
		"github.com/Javi3Code/jai_faust/v2/internal/manifest": true,
		"github.com/Javi3Code/jai_faust/v2/internal/validate": true,
	}
	open := strings.Index(text, "import (")
	if open < 0 {
		t.Fatalf("internal/cli/detect.go has no import block; the check cannot judge its surface")
	}
	rest := text[open+len("import ("):]
	end := strings.Index(rest, ")")
	if end < 0 {
		t.Fatalf("internal/cli/detect.go has an unterminated import block")
	}
	importRe := regexp.MustCompile(`"([^"]+)"`)
	for _, m := range importRe.FindAllStringSubmatch(rest[:end], -1) {
		if !allowedImports[m[1]] {
			t.Errorf("internal/cli/detect.go imports %q; detect is a read verb and may not import a writer, grant, lock, index or process package", m[1])
		}
	}

	// (b) Forbidden call tokens: any write, mutation, spawn, network or
	// authority surface.
	forbidden := []string{
		"atomicfs", "mutate.", "internal/grant", "internal/suite", "internal/index",
		"internal/mcpserver", "internal/runtime/service", "internal/hook",
		"os.WriteFile", "os.Create", "os.OpenFile", "os.Rename", "os.Remove",
		"os.RemoveAll", "os.Mkdir", "os.MkdirAll", "os.Chmod", "os.Link",
		"os.Symlink", "os.Truncate", "io.Copy", "exec.Command", "net/http",
		"Edit(", "Save(", "SuiteLock", "grant --",
	}
	for _, bad := range forbidden {
		if strings.Contains(text, bad) {
			t.Errorf("internal/cli/detect.go contains %q: no code path from detect may write, spawn, lock, grant or save", bad)
		}
	}
}

// TestDetectIsInTheContractTree: `detect` is part of the SPEC §4.3 command
// tree, so an invocation reaches its own branch instead of the
// "not implemented in this build" fallback.
func TestDetectIsInTheContractTree(t *testing.T) {
	if !contractCommands["detect"] {
		t.Fatalf("contractCommands[\"detect\"] = false; SPEC §4.3 has a row for it")
	}
}

// TestDetectSchemaRowIsReadAndDraftOnly: `jai_faust schema --json` serves the
// detect row as a read command whose only flag is `--json` (mandatory) and
// which says what it is: inferred candidates, a draft, never authority.
func TestDetectSchemaRowIsReadAndDraftOnly(t *testing.T) {
	hermeticCLI(t)
	code, stdout, stderr := runCLIWithStderr(t, "schema", "--json")
	if code != 0 {
		t.Fatalf("schema --json exit = %d, want 0 (stderr: %q)", code, stderr)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("schema --json stdout is not one JSON document: %v", err)
	}
	data, _ := env["data"].(map[string]any)
	commands, _ := data["commands"].([]any)
	var row map[string]any
	for _, c := range commands {
		cm, _ := c.(map[string]any)
		if cm != nil && cm["name"] == "detect" {
			row = cm
			break
		}
	}
	if row == nil {
		t.Fatalf("schema --json serves no `detect` command row")
	}
	if row["class"] != "read" {
		t.Errorf("detect class = %v, want read", row["class"])
	}
	flags, _ := row["flags"].([]any)
	if len(flags) != 1 || flags[0] != "--json" {
		t.Errorf("detect flags = %v, want [--json] (mandatory, as on schema)", flags)
	}
	desc, _ := row["description"].(string)
	for _, want := range []string{"inferred", "draft", "--json"} {
		if !strings.Contains(desc, want) {
			t.Errorf("detect schema description must name %q: %s", want, desc)
		}
	}
}

// TestDetectIsNamedInHelp: the command surface the binary prints names detect.
func TestDetectIsNamedInHelp(t *testing.T) {
	if !strings.Contains(helpText, "detect [path]") {
		t.Fatalf("help text does not name `detect [path]`")
	}
}

package cli

// TestVocabularyMapCitesOnlySchemaNames pins docs/ai/VOCABULARY-MAP.md (S6.2,
// faust-ontological-synergy): every faust name cited in the mapping table's
// "Nombre en faust" column must exist in `faust schema --json` — a manifest
// schema property path, a command name, or a flag of that command (or a
// global flag). The document is prose, so nothing else checks it: a renamed
// field or command turns the build red the moment the tree moves, not when
// someone remembers the document. The negative test pins that a deliberately
// wrong name is reported, so the guard cannot silently pass everything.

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

const vocabularyMapPath = "../../docs/ai/VOCABULARY-MAP.md"

// TestVocabularyMapCitesOnlySchemaNames reads the mapping document, extracts
// the faust names from the "Nombre en faust" column, and asserts each one is
// served by `faust schema --json`. It also pins the four surfaces S6.1 names
// and the explicit non-adoption section (H2 limit fields, auto-granting,
// loader behavior).
func TestVocabularyMapCitesOnlySchemaNames(t *testing.T) {
	hermeticCLI(t)
	raw, err := os.ReadFile(vocabularyMapPath)
	if err != nil {
		t.Fatalf("read %s: %v", vocabularyMapPath, err)
	}
	doc := string(raw)

	cited := vocabularyCitedNames(doc)
	if len(cited) == 0 {
		t.Fatalf("%s: no faust names found in the mapping table's \"Nombre en faust\" column", vocabularyMapPath)
	}

	have := make(map[string]bool, len(cited))
	for _, n := range cited {
		have[n] = true
	}
	for _, want := range []string{"tools", "tooling", "verification", "show --agents-md"} {
		if !have[want] {
			t.Errorf("%s: mapping table does not cite %q (S6.1)", vocabularyMapPath, want)
		}
	}

	schema := vocabularySchema(t)
	if unresolved := vocabularyUnresolved(cited, schema); len(unresolved) > 0 {
		t.Errorf("%s cites faust names that `faust schema --json` does not serve: %s", vocabularyMapPath, strings.Join(unresolved, ", "))
	}

	// S6.1: the document states explicitly what faust does NOT adopt.
	section := vocabularyNotAdoptedSection(doc)
	if section == "" {
		t.Fatalf("%s: no \"no adopta\" section found", vocabularyMapPath)
	}
	for _, want := range []string{"ceilings[]", "job_seconds", "concesión", "loader"} {
		if !strings.Contains(section, want) {
			t.Errorf("%s: non-adoption section does not name %q", vocabularyMapPath, want)
		}
	}
}

// TestVocabularyMapRejectsWrongFaustName is the negative of S6.2: a table
// citing a misspelled manifest field or an unknown flag must be reported as
// unresolved by the same checker the positive test uses.
func TestVocabularyMapRejectsWrongFaustName(t *testing.T) {
	hermeticCLI(t)
	schema := vocabularySchema(t)

	const bad = "| Dialecto | Concepto | Nombre en faust | Qué significa |\n" +
		"| --- | --- | --- | --- |\n" +
		"| CAS `ceilings[]` | límites | `tools.allowd` | campo inexistente |\n" +
		"| CAS `job_seconds` | tiempo | `show --agents-md-nowhere` | flag inexistente |\n"

	cited := vocabularyCitedNames(bad)
	if len(cited) != 2 {
		t.Fatalf("extracted %d names from the fixture table, want 2: %v", len(cited), cited)
	}
	unresolved := vocabularyUnresolved(cited, schema)
	if len(unresolved) != 2 {
		t.Fatalf("unresolved = %v, want both deliberately wrong names reported", unresolved)
	}
	got := make(map[string]bool, len(unresolved))
	for _, n := range unresolved {
		got[n] = true
	}
	for _, want := range []string{"tools.allowd", "show --agents-md-nowhere"} {
		if !got[want] {
			t.Errorf("deliberately wrong name %q was not reported; unresolved = %v", want, unresolved)
		}
	}
}

var vocabularyBacktickRE = regexp.MustCompile("`([^`]+)`")

// vocabularyCitedNames returns the deduplicated, order-preserving backticked
// spans of the "Nombre en faust" column of every markdown table row. Other
// tables and prose lines are ignored: only the mapping column is checked.
func vocabularyCitedNames(markdown string) []string {
	lines := strings.Split(markdown, "\n")
	col := -1
	seen := make(map[string]bool)
	var names []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") {
			col = -1
			continue
		}
		cells := vocabularyTableCells(trimmed)
		if col < 0 {
			for i, c := range cells {
				if strings.Contains(strings.ToLower(c), "nombre en faust") {
					col = i
					break
				}
			}
			continue
		}
		if vocabularyTableSeparator(cells) || col >= len(cells) {
			continue
		}
		for _, m := range vocabularyBacktickRE.FindAllStringSubmatch(cells[col], -1) {
			name := strings.TrimSpace(m[1])
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

func vocabularyTableCells(line string) []string {
	trimmed := strings.Trim(strings.TrimSpace(line), "|")
	parts := strings.Split(trimmed, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func vocabularyTableSeparator(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		if c == "" {
			return false
		}
		if strings.Trim(c, "-: ") != "" {
			return false
		}
	}
	return true
}

// vocabularyNotAdoptedSection returns the body of the first heading that names
// what faust does not adopt, up to the next heading of the same or higher
// level. It returns "" when the section is absent.
func vocabularyNotAdoptedSection(doc string) string {
	lines := strings.Split(doc, "\n")
	start := -1
	level := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "## ") {
			continue
		}
		heading := strings.ToLower(trimmed)
		if strings.Contains(heading, "no adopta") || strings.Contains(heading, "no adoptado") {
			start = i + 1
			level = strings.Count(strings.SplitN(trimmed, " ", 2)[0], "#")
			break
		}
	}
	if start < 0 {
		return ""
	}
	var body []string
	for _, line := range lines[start:] {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			lvl := 0
			for _, r := range trimmed {
				if r == '#' {
					lvl++
				} else {
					break
				}
			}
			if lvl <= level {
				break
			}
		}
		body = append(body, line)
	}
	return strings.Join(body, "\n")
}

// vocabularySchema runs `faust schema --json` through the public CLI and
// returns the envelope's data object.
func vocabularySchema(t *testing.T) map[string]any {
	t.Helper()
	code, stdout := runCLI(t, "schema", "--json")
	if code != 0 {
		t.Fatalf("schema --json exit = %d, want 0: %s", code, stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("schema --json stdout is not one JSON document: %v", err)
	}
	data, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("schema --json envelope has no data object: %s", stdout)
	}
	return data
}

// vocabularyUnresolved returns the cited names that `faust schema --json` does
// not serve: a dotted manifest schema property path, a command name, or a
// "<command> --flag..." reference whose command and every flag exist.
func vocabularyUnresolved(names []string, schema map[string]any) []string {
	commands := make(map[string]map[string]bool)
	for _, raw := range vocabularyAnySlice(schema["commands"]) {
		cmd, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _ := cmd["name"].(string)
		flags := make(map[string]bool)
		for _, rawFlag := range vocabularyAnySlice(cmd["flags"]) {
			if s, ok := rawFlag.(string); ok {
				vocabularyAddFlagNames(flags, s)
			}
		}
		commands[name] = flags
	}

	globalFlags := make(map[string]bool)
	for _, raw := range vocabularyAnySlice(schema["global_flags"]) {
		gf, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if s, ok := gf["flag"].(string); ok {
			vocabularyAddFlagNames(globalFlags, s)
		}
	}

	props := map[string]any{}
	if ms, ok := schema["manifest_schema"].(map[string]any); ok {
		if p, ok := ms["properties"].(map[string]any); ok {
			props = p
		}
	}

	var unresolved []string
	for _, name := range names {
		if !vocabularyResolves(name, commands, globalFlags, props) {
			unresolved = append(unresolved, name)
		}
	}
	return unresolved
}

func vocabularyResolves(name string, commands map[string]map[string]bool, globalFlags map[string]bool, props map[string]any) bool {
	if idx := strings.Index(name, " --"); idx >= 0 {
		cmd := strings.TrimSpace(name[:idx])
		flags, ok := commands[cmd]
		if !ok {
			return false
		}
		for _, f := range strings.Fields(name[idx+1:]) {
			if !flags[f] && !globalFlags[f] {
				return false
			}
		}
		return true
	}
	if _, ok := commands[name]; ok {
		return true
	}
	if strings.Contains(name, ".") {
		return vocabularyPropertyExists(props, name)
	}
	_, ok := props[name]
	return ok
}

// vocabularyPropertyExists walks a dotted manifest schema path, descending
// into array item properties when a segment names an array (e.g.
// tools.allowed.cost).
func vocabularyPropertyExists(props map[string]any, path string) bool {
	current := props
	for _, segment := range strings.Split(path, ".") {
		node, ok := current[segment]
		if !ok {
			return false
		}
		obj, ok := node.(map[string]any)
		if !ok {
			return false
		}
		if next, ok := obj["properties"].(map[string]any); ok {
			current = next
			continue
		}
		if items, ok := obj["items"].(map[string]any); ok {
			if next, ok := items["properties"].(map[string]any); ok {
				current = next
				continue
			}
		}
		current = map[string]any{}
	}
	return true
}

// vocabularyAddFlagNames records the flag names of one schema flag entry, for
// example "--field <path>" (records --field) or "-q, --quiet" (records -q and
// --quiet).
func vocabularyAddFlagNames(set map[string]bool, entry string) {
	for _, token := range strings.Fields(entry) {
		token = strings.Trim(token, ",")
		if strings.HasPrefix(token, "-") {
			set[token] = true
		}
	}
}

func vocabularyAnySlice(value any) []any {
	s, _ := value.([]any)
	return s
}

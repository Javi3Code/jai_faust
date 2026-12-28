package main

// Golden tests for `jai_faust schema --json` (SPEC §4.2/§4.3/§4.4, T28/S9):
// schema serves the whole contract offline as exactly one faust/v1 envelope
// on stdout — command tree, exit-code registry, error/violation-code
// registry, and the JSON Schema of jai_faust.yml. It reads no manifest, needs no
// repository, spawns nothing, and is byte-identical on repeat.
//
// The emitted JSON Schema must validate the committed fixture
// e2e/lab/contract/jai_faust.yml and reject deliberately broken variants; since
// the two-dependency cap forbids a JSON Schema library, a small test-only
// validator below covers exactly the subset the schema emits.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"gopkg.in/yaml.v3"
)

// contractFixture is the committed A/B fixture (read-only; e2e/ is never
// modified by tests).
var contractFixture = filepath.Join("..", "..", "e2e", "lab", "contract", "jai_faust.yml")

// ---- schema: golden exit 0 -------------------------------------------------

func schemaEnvelope(t *testing.T) (runResult, map[string]any) {
	t.Helper()
	bin := faustBin(t)
	// An empty temp dir: schema must work with no repository and no manifest.
	dir := t.TempDir()
	r := runFaust(t, bin, dir, "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr must be empty on success, got %q", r.stderr)
	}
	env := requireEnvelope(t, r)
	if env["schema"] != "faust/v1" || env["command"] != "schema" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	if env["error"] != nil {
		t.Fatalf("error must be null: %v", env["error"])
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(0) {
		t.Fatalf("meta wrong: %v", env["meta"])
	}
	warnings, okW := env["warnings"].([]any)
	next, okN := env["next"].([]any)
	if !okW || !okN || len(warnings) != 0 || len(next) != 0 {
		t.Fatalf("warnings/next must be empty arrays: %v %v", env["warnings"], env["next"])
	}
	return r, env
}

func TestSchemaOKJSONEnvelope(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("data wrong: %v", env["data"])
	}

	// Command tree: every SPEC §4.3 command with flags and read/write class.
	commands, okC := data["commands"].([]any)
	if !okC || len(commands) == 0 {
		t.Fatalf("data.commands wrong: %v", data["commands"])
	}
	byName := map[string]map[string]any{}
	for _, c := range commands {
		cm, _ := c.(map[string]any)
		if cm == nil {
			t.Fatalf("command entry not an object: %v", c)
		}
		name, _ := cm["name"].(string)
		byName[name] = cm
	}
	for _, want := range []string{
		"validate", "schema", "ls", "show", "init", "add", "edit", "rm",
		"scan", "up", "down", "status", "guard",
		"suite plan", "suite apply", "suite check", "suite lock",
		"grant", "mcp",
	} {
		cm, present := byName[want]
		if !present {
			t.Fatalf("command tree missing %q", want)
		}
		class, _ := cm["class"].(string)
		if class != "read" && class != "write" {
			t.Fatalf("command %q class = %q, want read|write", want, class)
		}
		flags, okF := cm["flags"].([]any)
		if !okF || len(flags) == 0 {
			t.Fatalf("command %q must carry flags: %v", want, cm["flags"])
		}
	}
	if byName["validate"]["class"] != "read" || byName["init"]["class"] != "write" {
		t.Fatalf("read/write class wrong: validate=%v init=%v", byName["validate"]["class"], byName["init"]["class"])
	}
	vflags, _ := byName["validate"]["flags"].([]any)
	foundStrict := false
	for _, fl := range vflags {
		if fl == "--strict" {
			foundStrict = true
		}
	}
	if !foundStrict {
		t.Fatalf("validate flags must include --strict: %v", vflags)
	}
	schemaFlags, _ := byName["schema"]["flags"].([]any)
	foundJSON := false
	for _, fl := range schemaFlags {
		if fl == "--json" {
			foundJSON = true
		}
	}
	if !foundJSON || byName["schema"]["class"] != "read" {
		t.Fatalf("schema must be read with --json: %v", byName["schema"])
	}

	// Exit-code registry: 0-5 with meanings, no code added inside 0-5.
	exitCodes, okE := data["exit_codes"].([]any)
	if !okE || len(exitCodes) != 6 {
		t.Fatalf("data.exit_codes wrong: %v", data["exit_codes"])
	}
	wantNames := map[float64]string{0: "ok", 1: "usage", 2: "config_invalid", 3: "not_found", 4: "external_failure", 5: "capability_not_granted"}
	for _, ec := range exitCodes {
		m, _ := ec.(map[string]any)
		if m == nil {
			t.Fatalf("exit code entry not an object: %v", ec)
		}
		code, _ := m["code"].(float64)
		name, _ := m["name"].(string)
		meaning, _ := m["meaning"].(string)
		want, ok := wantNames[code]
		if !ok || name != want || meaning == "" {
			t.Fatalf("exit code %v wrong: %v", code, m)
		}
	}

	// Error/violation-code registry: §4.4 envelope codes plus the §3.5
	// violation codes as implemented in internal/validate.
	errCodes, okRC := data["error_codes"].(map[string]any)
	if !okRC {
		t.Fatalf("data.error_codes wrong: %v", data["error_codes"])
	}
	envelope, okEnv := errCodes["envelope"].(map[string]any)
	if !okEnv {
		t.Fatalf("error_codes.envelope wrong: %v", errCodes["envelope"])
	}
	for _, code := range []string{"usage", "config_invalid", "not_found", "external_failure", "capability_not_granted", "internal"} {
		if msg, ok := envelope[code].(string); !ok || msg == "" {
			t.Fatalf("envelope error code %q missing: %v", code, envelope)
		}
	}
	violations, okV := errCodes["violations"].(map[string]any)
	if !okV {
		t.Fatalf("error_codes.violations wrong: %v", errCodes["violations"])
	}
	for _, code := range []string{
		"path_missing", "path_not_dir", "path_not_repo_root",
		"deny_path_absolute", "deny_path_escape", "deny_overflow",
		"service_name_dup", "readiness_missing", "readiness_ambiguous",
		"mcp_name_dup", "mcp_transport_fields", "containment_violation",
		"unknown_field", "symlinked_manifest", "unsupported_version",
		"name_not_unique", "short_not_unique",
	} {
		if rule, ok := violations[code].(string); !ok || rule == "" {
			t.Fatalf("violation code %q missing from registry: %v", code, violations)
		}
	}

	// JSON Schema of jai_faust.yml: draft 2020-12, strict at every level.
	ms, okM := data["manifest_schema"].(map[string]any)
	if !okM {
		t.Fatalf("data.manifest_schema wrong: %v", data["manifest_schema"])
	}
	if ms["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Fatalf("manifest_schema.$schema = %v", ms["$schema"])
	}
	if ms["type"] != "object" || ms["additionalProperties"] != false {
		t.Fatalf("root schema must be a strict object: %v", ms)
	}
	required, _ := ms["required"].([]any)
	reqSet := map[string]bool{}
	for _, r := range required {
		s, _ := r.(string)
		reqSet[s] = true
	}
	for _, field := range []string{"version", "name", "short", "purpose", "path"} {
		if !reqSet[field] {
			t.Fatalf("required must include %q: %v", field, required)
		}
	}
	props, _ := ms["properties"].(map[string]any)
	version, _ := props["version"].(map[string]any)
	enum, _ := version["enum"].([]any)
	if len(enum) != 1 || enum[0] != float64(1) {
		t.Fatalf("version must be enum [1]: %v", version)
	}
	for _, field := range []string{"commands", "services", "boundaries", "tooling", "context", "stack", "path"} {
		if _, present := props[field]; !present {
			t.Fatalf("properties must describe %q: %v", field, props)
		}
	}
	cmdsSchema, _ := props["commands"].(map[string]any)
	pp, okPP := cmdsSchema["patternProperties"].(map[string]any)
	if !okPP || len(pp) == 0 || cmdsSchema["additionalProperties"] != false {
		t.Fatalf("commands must be a strict pattern-properties map: %v", cmdsSchema)
	}
}

func TestSchemaIdempotentAndWritesNothing(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	before := snapshot(t, dir)
	first := runFaust(t, bin, dir, "schema", "--json")
	second := runFaust(t, bin, dir, "schema", "--json")
	if first.exit != second.exit || first.stdout != second.stdout || first.stderr != second.stderr {
		t.Fatalf("schema not byte-identical on repeat:\n%+v\n%+v", first, second)
	}
	if first.exit != 0 {
		t.Fatalf("exit = %d, want 0", first.exit)
	}
	after := snapshot(t, dir)
	if len(before) != len(after) {
		t.Fatalf("schema changed the tree: %d -> %d entries", len(before), len(after))
	}
}

func TestSchemaJSONPipesToPythonJSONTool(t *testing.T) {
	bin := faustBin(t)
	if _, err := lookupPython3(); err != nil {
		t.Skip("python3 not available")
	}
	dir := t.TempDir()
	faustCmd := runPipe(t, bin, dir, "schema", "--json")
	pyOut, pyErr := pipeThroughJSONTool(t, faustCmd)
	if !strings.Contains(pyOut, `"schema": "faust/v1"`) || !strings.Contains(pyOut, `"manifest_schema"`) {
		t.Fatalf("schema --json envelope did not survive json.tool: %q (stderr: %q)", pyOut, pyErr)
	}
}

// ---- T3/S1: the guard description tells the truth the gate serves ---------

// jsonToolPretty pipes s through `python3 -m json.tool` and fails when python
// rejects it: stdout must be exactly one JSON document (invariant 1).
func jsonToolPretty(t *testing.T, what, s string) string {
	t.Helper()
	py := exec.Command("python3", "-m", "json.tool")
	py.Stdin = strings.NewReader(s)
	var pyOut, pyErr strings.Builder
	py.Stdout = &pyOut
	py.Stderr = &pyErr
	if err := py.Run(); err != nil {
		t.Fatalf("%s did not survive python3 -m json.tool as one document: %v\n%s", what, err, pyErr.String())
	}
	return pyOut.String()
}

// TestSchemaGuardDescriptionAgreesWithServedLimits (T3/S1): `schema --json`
// exists so that "an agent learns the contract without reading" SPEC.md, so
// the guard command description must describe the gate that
// `guard --stage pre-tool --json` serves today. The pre-fix string claimed
// "no shell parsing: no redirection, $VAR, command substitution, &&/;" while
// SPEC §9 and the served `data.limits` say chaining is split strictest-wins,
// redirections are classified, and $VAR/command substitution are refused
// fail-closed with a named `unjudgeable_*` rule. Two runs of `schema --json`
// are byte-identical (read-only, invariant 1/9).
func TestSchemaGuardDescriptionAgreesWithServedLimits(t *testing.T) {
	bin := faustBin(t)
	if _, err := lookupPython3(); err != nil {
		t.Skip("python3 not available")
	}

	// schema --json: pure read from an empty directory, one faust/v1 document
	// on stdout, empty stderr, byte-identical on a second run.
	dir := t.TempDir()
	first := runFaust(t, bin, dir, "schema", "--json")
	second := runFaust(t, bin, dir, "schema", "--json")
	if first.exit != 0 || first.stderr != "" {
		t.Fatalf("schema --json exit=%d stderr=%q, want 0 and empty stderr", first.exit, first.stderr)
	}
	if first.exit != second.exit || first.stdout != second.stdout || first.stderr != second.stderr {
		t.Fatalf("schema --json is not deterministic on a second run")
	}
	jsonToolPretty(t, "schema --json stdout", first.stdout)
	var env map[string]any
	if err := json.Unmarshal([]byte(first.stdout), &env); err != nil {
		t.Fatalf("schema --json stdout is not one JSON document: %v", err)
	}
	if env["schema"] != "faust/v1" || env["command"] != "schema" || env["ok"] != true {
		t.Fatalf("schema envelope wrong: %v", env)
	}
	schemaData, _ := env["data"].(map[string]any)
	commands, _ := schemaData["commands"].([]any)
	desc := ""
	for _, c := range commands {
		if cm, _ := c.(map[string]any); cm != nil && cm["name"] == "guard" {
			desc, _ = cm["description"].(string)
		}
	}
	if desc == "" {
		t.Fatalf("guard command missing from the served command tree: %v", schemaData["commands"])
	}

	// The false enumeration the served schema carried before T3: the gate does
	// judge chaining, redirection and substitution, and refuses what it cannot.
	for _, forbidden := range []string{"no redirection", "no shell parsing: no redirection"} {
		if strings.Contains(desc, forbidden) {
			t.Fatalf("guard description still carries the false limit %q: %s", forbidden, desc)
		}
	}

	// The description must name what the gate does today.
	for _, want := range []struct{ token, why string }{
		{"chaining", "chaining is split strictest-wins"},
		{"&&", "the chaining operators the gate splits"},
		{"redirect", "redirections are classified"},
		{"$VAR", "variable expansion is refused fail-closed"},
		{"command substitution", "command substitution is refused fail-closed"},
		{"unjudgeable_", "the refusal carries a named rule"},
		{"not a sandbox", "the gate is not a sandbox"},
		{"data.limits", "data.limits carries the full list"},
	} {
		if !strings.Contains(desc, want.token) {
			t.Fatalf("guard description must name %q (%s): %s", want.token, want.why, desc)
		}
	}

	// The gate's own verdict for a representative chained line: one faust/v1
	// document, exit 5 (deny), nothing executed, nothing written.
	repo := fixtureRepo(t, guardManifest)
	runEnv := runtimeEnv(t)
	before := snapshot(t, repo)
	sentinel := filepath.Join(repo, "schema_desc_sentinel.txt")
	r := runPreTool(t, bin, repo, runEnv, "kubectl apply -f deploy.yaml && touch schema_desc_sentinel.txt", "--json")
	if r.exit != 5 || r.stderr != "" {
		t.Fatalf("guard --stage pre-tool --json exit=%d stderr=%q, want 5 and empty stderr (stdout: %q)", r.exit, r.stderr, r.stdout)
	}
	jsonToolPretty(t, "guard --stage pre-tool --json stdout", r.stdout)
	doc := preToolJSON(t, r)
	if doc["schema"] != "faust/v1" || doc["command"] != "guard" {
		t.Fatalf("guard envelope wrong: %v", doc)
	}
	if _, err := os.Stat(sentinel); err == nil {
		t.Fatal("the judged line was EXECUTED: sentinel file exists")
	}
	after := snapshot(t, repo)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("guard --stage pre-tool wrote into the repo tree: %d -> %d entries", len(before), len(after))
	}

	// Compare the description against the limits the gate itself serves: for
	// every limit class the verdict declares, the description must restate it
	// in the same direction instead of contradicting it.
	verdict, _ := doc["data"].(map[string]any)
	limits, ok := verdict["limits"].([]any)
	if !ok || len(limits) < 2 {
		t.Fatalf("data.limits must declare the gate's limits: %v", verdict["limits"])
	}
	var served []string
	for _, l := range limits {
		s, _ := l.(string)
		if s == "" {
			t.Fatalf("data.limits entries must be non-empty strings: %v", limits)
		}
		served = append(served, s)
	}
	joined := strings.Join(served, "\n")
	for _, pair := range []struct{ served, inDesc string }{
		{"lexical gate, not a sandbox", "not a sandbox"},
		{"not a shell parser", "not a shell parser"},
		{"unjudgeable_", "unjudgeable_"},
		{"fail-closed", "fail-closed"},
		{"$VAR", "$VAR"},
	} {
		if !strings.Contains(joined, pair.served) {
			t.Fatalf("served data.limits no longer declare %q; re-align the guard description with the limits the gate serves:\n%s", pair.served, joined)
		}
		if !strings.Contains(desc, pair.inDesc) {
			t.Fatalf("guard description contradicts the served limits: %q is served but the description never says %q: %s", pair.served, pair.inDesc, desc)
		}
	}
}

// ---- schema: golden exit 1 (usage) -----------------------------------------

func TestSchemaWithoutJSONExit1(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	r := runFaust(t, bin, dir, "schema")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1 (SPEC §4.3: schema without --json is usage)", r.exit)
	}
	if r.stdout != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", r.stdout)
	}
	want := "jai_faust: schema requires --json: the contract is served as one JSON document\n"
	if r.stderr != want {
		t.Fatalf("stderr = %q, want %q", r.stderr, want)
	}
}

func TestSchemaUsageUnknownFlagExit1(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	r := runFaust(t, bin, dir, "schema", "--nope")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1", r.exit)
	}
	if r.stdout != "" || r.stderr != "jai_faust: unknown flag: --nope\n" {
		t.Fatalf("usage error wrong: %+v", r)
	}
	rj := runFaust(t, bin, dir, "schema", "--json", "--nope")
	if rj.exit != 1 {
		t.Fatalf("--json exit = %d, want 1", rj.exit)
	}
	env := requireEnvelope(t, rj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("usage envelope error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(1) {
		t.Fatalf("meta wrong: %v", meta)
	}
}

// ---- the emitted schema validates the committed fixture --------------------

// yamlToJSONValue converts a decoded YAML document into the JSON value space
// the mini validator works in (numbers as float64).
func yamlToJSONValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = yamlToJSONValue(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = yamlToJSONValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = yamlToJSONValue(val)
		}
		return out
	case int:
		return float64(x)
	case int64:
		return float64(x)
	default:
		return v
	}
}

func fixtureJSON(t *testing.T, mutate func(string) string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(contractFixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	yamlText := string(data)
	if mutate != nil {
		yamlText = mutate(yamlText)
	}
	var raw any
	if err := yaml.Unmarshal([]byte(yamlText), &raw); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	m, ok := yamlToJSONValue(raw).(map[string]any)
	if !ok {
		t.Fatalf("fixture is not a mapping: %T", raw)
	}
	return m
}

func TestEmittedSchemaValidatesContractFixture(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	manifestSchema, _ := data["manifest_schema"].(map[string]any)

	fixture := fixtureJSON(t, nil)
	// Sanity: the fixture must actually exercise the strict union, commands
	// and boundaries so the assertion cannot pass vacuously.
	if fixture["version"] != float64(1) || fixture["commands"] == nil || fixture["boundaries"] == nil {
		t.Fatalf("fixture does not exercise version/commands/boundaries: %v", fixture)
	}
	if errs := validateSchemaNode(manifestSchema, fixture, "$"); len(errs) != 0 {
		t.Fatalf("emitted schema rejects e2e/lab/contract/jai_faust.yml: %v", errs)
	}
}

func TestEmittedSchemaRejectsBrokenVariants(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	manifestSchema, _ := data["manifest_schema"].(map[string]any)

	cases := []struct {
		name   string
		mutate func(string) string
		want   string
	}{
		{"unknown root field", func(s string) string { return s + "bogus: 1\n" }, "bogus"},
		{"unknown field in commands.test", func(s string) string {
			return strings.Replace(s, "    stdin_mode: close\n", "    stdin_mode: close\n    nope: 1\n", 1)
		}, "nope"},
		{"bad version", func(s string) string { return strings.Replace(s, "version: 1\n", "version: 2\n", 1) }, "enum"},
		{"bad stdin_mode", func(s string) string { return strings.Replace(s, "stdin_mode: close\n", "stdin_mode: sometimes\n", 1) }, "enum"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			variant := fixtureJSON(t, tc.mutate)
			errs := validateSchemaNode(manifestSchema, variant, "$")
			if len(errs) == 0 {
				t.Fatalf("broken variant accepted: %s", tc.name)
			}
			joined := strings.Join(errs, "\n")
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("errors %v do not mention %q", errs, tc.want)
			}
		})
	}
}

func TestEmittedSchemaIsItselfValidJSON(t *testing.T) {
	if _, err := lookupPython3(); err != nil {
		t.Skip("python3 not available")
	}
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	manifestSchema, _ := data["manifest_schema"].(map[string]any)
	b, err := json.MarshalIndent(manifestSchema, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	py := exec.Command("python3", "-m", "json.tool")
	py.Stdin = strings.NewReader(string(b))
	var pyOut, pyErr strings.Builder
	py.Stdout = &pyOut
	py.Stderr = &pyErr
	if err := py.Run(); err != nil {
		t.Fatalf("python3 -m json.tool rejected the schema document: %v\n%s", err, pyErr.String())
	}
	if !strings.Contains(pyOut.String(), `"additionalProperties": false`) {
		t.Fatalf("json.tool output unexpected: %q", pyOut.String())
	}
}

// ---- test-only JSON Schema validator ---------------------------------------
//
// Covers exactly the subset internal/schema emits: type, required,
// properties, patternProperties, additionalProperties(false), enum, pattern,
// minimum, maximum, items, anyOf/oneOf. Unknown keywords (description, $schema,
// title) are annotations and ignored. This is a test scaffold, not a schema
// engine; it exists because the two-dependency cap forbids a JSON Schema
// library.

func validateSchemaNode(sch, val any, path string) []string {
	s, ok := sch.(map[string]any)
	if !ok {
		return nil // annotation node, not a schema
	}
	var errs []string
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Sprintf("%s: %s", path, fmt.Sprintf(format, args...)))
	}

	// type
	if typ, ok := s["type"].(string); ok {
		switch typ {
		case "object":
			if _, ok := val.(map[string]any); !ok {
				add("expected object, got %T", val)
				return errs
			}
		case "string":
			if _, ok := val.(string); !ok {
				add("expected string, got %T", val)
				return errs
			}
		case "integer":
			f, ok := val.(float64)
			if !ok || f != math.Trunc(f) {
				add("expected integer, got %v", val)
				return errs
			}
		case "number":
			if _, ok := val.(float64); !ok {
				add("expected number, got %T", val)
				return errs
			}
		case "array":
			if _, ok := val.([]any); !ok {
				add("expected array, got %T", val)
				return errs
			}
		case "boolean":
			if _, ok := val.(bool); !ok {
				add("expected boolean, got %T", val)
				return errs
			}
		default:
			add("validator does not implement type %q", typ)
			return errs
		}
	}

	// enum
	if enum, ok := s["enum"].([]any); ok {
		match := false
		for _, e := range enum {
			if reflect.DeepEqual(e, val) {
				match = true
				break
			}
		}
		if !match {
			add("value %v is not in enum %v", val, enum)
		}
	}

	// pattern (strings)
	if pat, ok := s["pattern"].(string); ok {
		if sv, ok := val.(string); ok {
			re, err := regexp.Compile(pat)
			if err != nil {
				add("invalid schema pattern %q: %v", pat, err)
			} else if !re.MatchString(sv) {
				add("value %q does not match pattern %q", sv, pat)
			}
		}
	}

	// minimum / maximum (numbers)
	if v, ok := val.(float64); ok {
		if min, ok := s["minimum"].(float64); ok && v < min {
			add("value %v is below minimum %v", v, min)
		}
		if max, ok := s["maximum"].(float64); ok && v > max {
			add("value %v is above maximum %v", v, max)
		}
	}

	// object keywords
	if m, ok := val.(map[string]any); ok {
		if req, ok := s["required"].([]any); ok {
			for _, r := range req {
				key, _ := r.(string)
				if _, present := m[key]; !present {
					add("required property %q is missing", key)
				}
			}
		}
		matched := map[string]bool{}
		if props, ok := s["properties"].(map[string]any); ok {
			for k, sub := range props {
				if v, present := m[k]; present {
					errs = append(errs, validateSchemaNode(sub, v, path+"."+k)...)
					matched[k] = true
				}
			}
		}
		if pp, ok := s["patternProperties"].(map[string]any); ok {
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				for pat, sub := range pp {
					re, err := regexp.Compile(pat)
					if err != nil {
						errs = append(errs, fmt.Sprintf("%s: invalid schema pattern %q: %v", path, pat, err))
						continue
					}
					if re.MatchString(k) {
						matched[k] = true
						errs = append(errs, validateSchemaNode(sub, m[k], path+"."+k)...)
					}
				}
			}
		}
		if s["additionalProperties"] == false {
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if !matched[k] {
					add("additional property %q is not allowed", k)
				}
			}
		}
	}

	// array keywords
	if arr, ok := val.([]any); ok {
		if items, ok := s["items"].(map[string]any); ok {
			for i, item := range arr {
				errs = append(errs, validateSchemaNode(items, item, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
	}

	// anyOf / oneOf: on failure, surface the branch errors so the rejection
	// names the offending keyword, not just "no branch matched".
	if anyOf, okAny := s["anyOf"].([]any); okAny {
		hits := 0
		var branchErrs []string
		for _, b := range anyOf {
			bErrs := validateSchemaNode(b, val, path)
			if len(bErrs) == 0 {
				hits++
			}
			branchErrs = append(branchErrs, bErrs...)
		}
		if hits == 0 {
			add("value does not match any anyOf branch (%s)", strings.Join(branchErrs, "; "))
		}
	}
	if oneOf, okOne := s["oneOf"].([]any); okOne {
		hits := 0
		var branchErrs []string
		for _, b := range oneOf {
			bErrs := validateSchemaNode(b, val, path)
			if len(bErrs) == 0 {
				hits++
			}
			branchErrs = append(branchErrs, bErrs...)
		}
		if hits != 1 {
			add("value matches %d oneOf branches, want exactly 1 (%s)", hits, strings.Join(branchErrs, "; "))
		}
	}

	return errs
}

// The pre-tool fail-closed verdict carries error code guard_unreadable_input;
// a code the CLI emits must be served by the registry, or the served
// contract is false about the codes jai_faust can produce.
func TestSchemaServesGuardUnreadableInput(t *testing.T) {
	_, envMap := schemaEnvelope(t)
	data, _ := envMap["data"].(map[string]any)
	errCodes, _ := data["error_codes"].(map[string]any)
	violations, _ := errCodes["violations"].(map[string]any)
	rule, ok := violations["guard_unreadable_input"].(string)
	if !ok || rule == "" {
		t.Fatalf("guard_unreadable_input missing from the served error-code registry: %v", violations)
	}
}

// Every error.code the binary can emit is a string literal on an
// EnvelopeError composite literal in non-test source, so the served registry
// must carry every one of them: `jai_faust schema --json` claims to serve "the
// stable error-code registry", and a code the binary emits but the registry
// omits is a lying contract.
func TestSchemaServesEveryEmittedEnvelopeCode(t *testing.T) {
	emitted := emittedEnvelopeCodes(t)
	for _, must := range []string{"config_invalid", "not_found", "guard_suite_mismatch"} {
		if !emitted[must] {
			t.Fatalf("source scan did not see %q emitted as error.code; the scan would be vacuous: %v", must, emitted)
		}
	}
	_, envMap := schemaEnvelope(t)
	data, _ := envMap["data"].(map[string]any)
	errCodes, _ := data["error_codes"].(map[string]any)
	envelope, _ := errCodes["envelope"].(map[string]any)
	violations, _ := errCodes["violations"].(map[string]any)
	codes := make([]string, 0, len(emitted))
	for code := range emitted {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		_, inEnvelope := envelope[code].(string)
		_, inViolations := violations[code].(string)
		if !inEnvelope && !inViolations {
			t.Errorf("error.code %q is emitted by the binary but the served error-code registry omits it", code)
		}
	}
	// The envelope's own failure codes are documented in the envelope bucket:
	// a code an envelope emits as error.code belongs alongside them.
	for _, code := range []string{
		"usage", "config_invalid", "not_found", "external_failure",
		"capability_not_granted", "internal", "guard_suite_mismatch",
	} {
		if msg, ok := envelope[code].(string); !ok || msg == "" {
			t.Errorf("envelope error code %q is missing from error_codes.envelope", code)
		}
	}
}

// emittedEnvelopeCodes collects the string literal assigned to
// EnvelopeError.Code in every non-test Go file under internal/ and cmd/: each
// one is an error.code the binary can emit.
func emittedEnvelopeCodes(t *testing.T) map[string]bool {
	t.Helper()
	codeRe := regexp.MustCompile(`EnvelopeError\{[^}]*?Code:\s*"([a-z0-9_]+)"`)
	out := map[string]bool{}
	for _, root := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join("..", "..", root), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, m := range codeRe.FindAllStringSubmatch(string(b), -1) {
				out[m[1]] = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scan %s: %v", root, err)
		}
	}
	return out
}

// ---- v5 provisioning: served schema and served codes (W1) -------------------

// TestSchemaServesPromptsJobsSections: the served JSON Schema describes the
// v5 prompts[] and jobs[] sections the strict decoder implements: closed
// objects (additionalProperties false), the required fields of each shape,
// and the when enum derived from the code table (task_match|check_failed|
// always) so the served schema cannot drift from the decoder. The root
// required list is unchanged: both sections are optional.
func TestSchemaServesPromptsJobsSections(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	ms, _ := data["manifest_schema"].(map[string]any)
	props, _ := ms["properties"].(map[string]any)

	prompts, ok := props["prompts"].(map[string]any)
	if !ok {
		t.Fatalf("manifest_schema must describe prompts: %v", props["prompts"])
	}
	if prompts["type"] != "array" {
		t.Fatalf("prompts must be an array: %v", prompts)
	}
	items, _ := prompts["items"].(map[string]any)
	if items["additionalProperties"] != false {
		t.Fatalf("prompts items must be closed objects: %v", items)
	}
	req, _ := items["required"].([]any)
	reqSet := map[string]bool{}
	for _, r := range req {
		s, _ := r.(string)
		reqSet[s] = true
	}
	for _, field := range []string{"id", "triggers", "when", "text"} {
		if !reqSet[field] {
			t.Fatalf("prompts items required must include %q: %v", field, req)
		}
	}
	itemProps, _ := items["properties"].(map[string]any)
	when, _ := itemProps["when"].(map[string]any)
	enum, _ := when["enum"].([]any)
	if len(enum) != 3 || enum[0] != "task_match" || enum[1] != "check_failed" || enum[2] != "always" {
		t.Fatalf("prompts when enum = %v, want [task_match check_failed always]", enum)
	}

	jobs, ok := props["jobs"].(map[string]any)
	if !ok {
		t.Fatalf("manifest_schema must describe jobs: %v", props["jobs"])
	}
	if jobs["type"] != "array" {
		t.Fatalf("jobs must be an array: %v", jobs)
	}
	jItems, _ := jobs["items"].(map[string]any)
	if jItems["additionalProperties"] != false {
		t.Fatalf("jobs items must be closed objects: %v", jItems)
	}
	jReq, _ := jItems["required"].([]any)
	jReqSet := map[string]bool{}
	for _, r := range jReq {
		s, _ := r.(string)
		jReqSet[s] = true
	}
	if !jReqSet["id"] || !jReqSet["cmd"] {
		t.Fatalf("jobs items required must include id and cmd: %v", jReq)
	}
	if jReqSet["cwd"] || jReqSet["env"] || jReqSet["depends_on"] || jReqSet["when"] {
		t.Fatalf("jobs cwd/env/depends_on/when must stay optional: %v", jReq)
	}
	jProps, _ := jItems["properties"].(map[string]any)
	for _, field := range []string{"cwd", "env", "depends_on", "when"} {
		if _, present := jProps[field]; !present {
			t.Fatalf("jobs items properties must describe %q: %v", field, jProps)
		}
	}
	jWhen, _ := jProps["when"].(map[string]any)
	jEnum, _ := jWhen["enum"].([]any)
	if len(jEnum) != 3 || jEnum[0] != "task_match" || jEnum[1] != "check_failed" || jEnum[2] != "always" {
		t.Fatalf("jobs when enum = %v, want [task_match check_failed always]", jEnum)
	}

	// The root required list is unchanged: prompts and jobs are optional.
	required, _ := ms["required"].([]any)
	for _, r := range required {
		s, _ := r.(string)
		if s == "prompts" || s == "jobs" {
			t.Fatalf("prompts/jobs must stay optional at the root: %v", required)
		}
	}
}

// TestSchemaServesAgentSpawnFields: the served schema describes the v5 W1b
// agent spawn declaration — tooling.agents[] items carry optional cmd/cwd/env
// alongside name/why/when, and name stays the only required field (cmd is
// optional at decode; the launch runtime is what rejects an agent without it).
func TestSchemaServesAgentSpawnFields(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	ms, _ := data["manifest_schema"].(map[string]any)
	props, _ := ms["properties"].(map[string]any)
	tooling, ok := props["tooling"].(map[string]any)
	if !ok {
		t.Fatalf("manifest_schema must describe tooling: %v", props["tooling"])
	}
	tProps, _ := tooling["properties"].(map[string]any)
	agents, ok := tProps["agents"].(map[string]any)
	if !ok {
		t.Fatalf("tooling must describe agents: %v", tProps["agents"])
	}
	items, _ := agents["items"].(map[string]any)
	if items["additionalProperties"] != false {
		t.Fatalf("agents items must be closed objects: %v", items)
	}
	req, _ := items["required"].([]any)
	reqSet := map[string]bool{}
	for _, r := range req {
		s, _ := r.(string)
		reqSet[s] = true
	}
	if !reqSet["name"] {
		t.Fatalf("agents items required must include name: %v", req)
	}
	for _, field := range []string{"cmd", "cwd", "env"} {
		if reqSet[field] {
			t.Fatalf("agents %s must stay optional at decode: %v", field, req)
		}
	}
	itemProps, _ := items["properties"].(map[string]any)
	for _, field := range []string{"name", "why", "when", "cmd", "cwd", "env"} {
		if _, present := itemProps[field]; !present {
			t.Fatalf("agents items properties must describe %q: %v", field, itemProps)
		}
	}
	cmd, _ := itemProps["cmd"].(map[string]any)
	if cmd["type"] != "string" {
		t.Fatalf("agents cmd must be a string: %v", itemProps["cmd"])
	}
	envProp, _ := itemProps["env"].(map[string]any)
	if envProp["type"] != "object" {
		t.Fatalf("agents env must be an object: %v", itemProps["env"])
	}
}

// TestSchemaServesV5ViolationCodes: the stable codes the v5 sections report
// are registered in the served error registry the same way agent_name_dup
// is: a code the decoder emits but the registry omits is a lying contract.
// TestSchemaServesAuditPolicySection: the served JSON Schema describes the
// additive audit.policy member the strict decoder implements: a closed
// object {policy} whose enum is derived from the code table
// (manifest.AuditPolicyOrder) so the served schema cannot drift from the
// decoder. The root required list is unchanged: the section is optional.
func TestSchemaServesAuditPolicySection(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	ms, _ := data["manifest_schema"].(map[string]any)
	props, _ := ms["properties"].(map[string]any)

	auditSec, ok := props["audit"].(map[string]any)
	if !ok {
		t.Fatalf("manifest_schema must describe audit: %v", props["audit"])
	}
	if auditSec["type"] != "object" {
		t.Fatalf("audit must be an object: %v", auditSec)
	}
	if auditSec["additionalProperties"] != false {
		t.Fatalf("audit must be a closed object (additionalProperties false): %v", auditSec)
	}
	// The section is optional: not in the root required list.
	required, _ := ms["required"].([]any)
	for _, r := range required {
		if s, _ := r.(string); s == "audit" {
			t.Fatalf("audit must stay optional at the root: %v", required)
		}
	}
	aProps, _ := auditSec["properties"].(map[string]any)
	policy, ok := aProps["policy"].(map[string]any)
	if !ok {
		t.Fatalf("audit must describe policy: %v", aProps)
	}
	// The enum is the code-owned order slice, verbatim: the served schema
	// cannot drift from the strict decoder.
	enum, _ := policy["enum"].([]any)
	want := make([]any, len(manifest.AuditPolicyOrder))
	for i, v := range manifest.AuditPolicyOrder {
		want[i] = v
	}
	if len(enum) != len(want) {
		t.Fatalf("audit.policy enum = %v, want %v (derived from manifest.AuditPolicyOrder)", enum, want)
	}
	for i := range want {
		if enum[i] != want[i] {
			t.Fatalf("audit.policy enum = %v, want %v (derived from manifest.AuditPolicyOrder)", enum, want)
		}
	}
}

// TestSchemaServesGuardModeSection: the served JSON Schema describes the
// additive guard.mode member the strict decoder implements (faust-open-loops
// T3/S3): a closed object {mode} whose enum is derived from the code table
// (manifest.GuardModeOrder) so the served schema cannot drift from the
// decoder. The root required list is unchanged: the section is optional.
func TestSchemaServesGuardModeSection(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	ms, _ := data["manifest_schema"].(map[string]any)
	props, _ := ms["properties"].(map[string]any)

	guardSec, ok := props["guard"].(map[string]any)
	if !ok {
		t.Fatalf("manifest_schema must describe guard: %v", props["guard"])
	}
	if guardSec["type"] != "object" {
		t.Fatalf("guard must be an object: %v", guardSec)
	}
	if guardSec["additionalProperties"] != false {
		t.Fatalf("guard must be a closed object (additionalProperties false): %v", guardSec)
	}
	// The section is optional: not in the root required list.
	required, _ := ms["required"].([]any)
	for _, r := range required {
		if s, _ := r.(string); s == "guard" {
			t.Fatalf("guard must stay optional at the root: %v", required)
		}
	}
	gProps, _ := guardSec["properties"].(map[string]any)
	mode, ok := gProps["mode"].(map[string]any)
	if !ok {
		t.Fatalf("guard must describe mode: %v", gProps)
	}
	// The enum is the code-owned order slice, verbatim: the served schema
	// cannot drift from the strict decoder.
	enum, _ := mode["enum"].([]any)
	want := make([]any, len(manifest.GuardModeOrder))
	for i, v := range manifest.GuardModeOrder {
		want[i] = v
	}
	if len(enum) != len(want) {
		t.Fatalf("guard.mode enum = %v, want %v (derived from manifest.GuardModeOrder)", enum, want)
	}
	for i := range want {
		if enum[i] != want[i] {
			t.Fatalf("guard.mode enum = %v, want %v (derived from manifest.GuardModeOrder)", enum, want)
		}
	}
}

// TestSchemaServesCompositionSection: the served JSON Schema describes the
// additive composition member the strict decoder implements
// (faust-composition-resolver T1/S4): a closed object {refs} whose refs is an
// array of strings — paths to other Faust manifests, relative to the referring
// manifest's directory (SPEC §13 principle 5: declarative composition). The
// root required list is unchanged: the section is optional.
func TestSchemaServesCompositionSection(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	ms, _ := data["manifest_schema"].(map[string]any)
	props, _ := ms["properties"].(map[string]any)

	compSec, ok := props["composition"].(map[string]any)
	if !ok {
		t.Fatalf("manifest_schema must describe composition: %v", props["composition"])
	}
	if compSec["type"] != "object" {
		t.Fatalf("composition must be an object: %v", compSec)
	}
	if compSec["additionalProperties"] != false {
		t.Fatalf("composition must be a closed object (additionalProperties false): %v", compSec)
	}
	// The section is optional: not in the root required list.
	required, _ := ms["required"].([]any)
	for _, r := range required {
		if s, _ := r.(string); s == "composition" {
			t.Fatalf("composition must stay optional at the root: %v", required)
		}
	}
	cProps, _ := compSec["properties"].(map[string]any)
	refs, ok := cProps["refs"].(map[string]any)
	if !ok {
		t.Fatalf("composition must describe refs: %v", cProps)
	}
	if refs["type"] != "array" {
		t.Fatalf("refs must be an array: %v", refs)
	}
	items, _ := refs["items"].(map[string]any)
	if items["type"] != "string" {
		t.Fatalf("refs items must be strings: %v", items)
	}
}

// TestSchemaServesHarnessInvocationMembers: the served JSON Schema describes
// the harness-side invocation contract (faust-open-loops T6/S6, E3): the
// harness stage items carry the optional invocation-plan members endpoint
// (string), prompt (string) and budget_tokens (integer) alongside
// kind/gate/stage/when, and the stage stays a closed object whose only
// required field is kind. The shapes derive from the code-side members
// (manifest.HarnessStage) so the served schema cannot drift from the strict
// decoder; the root required list is unchanged: harness stays optional.
func TestSchemaServesHarnessInvocationMembers(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	ms, _ := data["manifest_schema"].(map[string]any)
	props, _ := ms["properties"].(map[string]any)

	harness, ok := props["harness"].(map[string]any)
	if !ok {
		t.Fatalf("manifest_schema must describe harness: %v", props["harness"])
	}
	items, _ := harness["items"].(map[string]any)
	if items["additionalProperties"] != false {
		t.Fatalf("harness items must stay closed objects: %v", items)
	}
	req, _ := items["required"].([]any)
	if len(req) != 1 || req[0] != "kind" {
		t.Fatalf("harness items required = %v, want [kind]: %v", req, items)
	}
	iProps, _ := items["properties"].(map[string]any)
	for _, want := range []struct{ member, typ string }{
		{"endpoint", "string"},
		{"prompt", "string"},
		{"budget_tokens", "integer"},
	} {
		p, ok := iProps[want.member].(map[string]any)
		if !ok {
			t.Fatalf("harness items must describe %q: %v", want.member, iProps)
		}
		if p["type"] != want.typ {
			t.Fatalf("harness items %q type = %v, want %q", want.member, p["type"], want.typ)
		}
	}
	// The plan members stay optional: not in the items required list.
	for _, r := range req {
		if s, _ := r.(string); s == "endpoint" || s == "prompt" || s == "budget_tokens" {
			t.Fatalf("invocation-plan members must stay optional: %v", req)
		}
	}
	// The root required list is unchanged: harness stays optional.
	required, _ := ms["required"].([]any)
	for _, r := range required {
		if s, _ := r.(string); s == "harness" {
			t.Fatalf("harness must stay optional at the root: %v", required)
		}
	}
}

func TestSchemaServesV5ViolationCodes(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	errCodes, _ := data["error_codes"].(map[string]any)
	violations, _ := errCodes["violations"].(map[string]any)
	for _, code := range []string{
		"prompt_id_dup", "invalid_prompt_when",
		"job_id_dup", "invalid_job_when",
		"job_depends_unknown", "job_dep_cycle",
	} {
		rule, ok := violations[code].(string)
		if !ok || rule == "" {
			t.Fatalf("violation code %q missing from the served registry: %v", code, violations)
		}
	}
}

// TestServedCommandTreeCarriesAgentRow: SPEC §4.3 states the served tree is
// exactly that table, and the table has a row for `agent [path]` (harness-
// major T4, §10.10). A served tree without the row is a lying contract: the
// command is dispatched (contractCommands carries it) but the contract the
// binary serves does not know it exists.
func TestServedCommandTreeCarriesAgentRow(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	commands, _ := data["commands"].([]any)
	if len(commands) == 0 {
		t.Fatalf("data.commands wrong: %v", data["commands"])
	}

	var agentRow map[string]any
	order := []string{}
	for _, c := range commands {
		cm, _ := c.(map[string]any)
		name, _ := cm["name"].(string)
		order = append(order, name)
		if name == "agent" {
			agentRow = cm
		}
	}
	if agentRow == nil {
		t.Fatalf("the served command tree has no agent row (SPEC §4.3 has one): %v", order)
	}
	if agentRow["class"] != "read" {
		t.Fatalf("agent class = %v, want read (a pure read, invariant 9)", agentRow["class"])
	}
	flags, _ := agentRow["flags"].([]any)
	joined := ""
	for _, f := range flags {
		s, _ := f.(string)
		joined += s + " "
	}
	if !strings.Contains(joined, "--json") {
		t.Fatalf("agent flags = %q, want --json (every read command serves --json)", joined)
	}
	desc, _ := agentRow["description"].(string)
	if desc == "" {
		t.Fatal("agent description is empty")
	}
	// The row must state the real behavior: read-only guidance derived from
	// the manifest, non-resident, and the exit codes the command actually
	// returns (0 ok, 1 usage, 2 config_invalid, 3 not_found).
	for _, want := range []string{"read-only", "non-resident", "0", "1", "2", "3"} {
		if !strings.Contains(desc, want) {
			t.Fatalf("agent description must state %q (the real behavior of the command); got: %q", want, desc)
		}
	}
	// Contract order: the SPEC §4.3 table places `agent` right after
	// `hooks emit` and before `baseline`, and `audit show` (faust-
	// audit-followups S2) as the last row, after `mcp`.
	wantOrder := []string{
		"validate", "schema", "detect", "ls", "show", "init", "add", "edit", "rm",
		"scan", "up", "down", "status", "plan", "session", "hooks emit", "agent", "baseline", "delta", "check",
		"guard", "diff check", "receipt verify",
		"suite plan", "suite apply", "suite check", "suite lock",
		"migrate check", "migrate plan", "migrate apply",
		"grant", "launch", "job", "memory put", "memory get", "memory list", "acp connect", "mcp",
		"audit show",
	}
	if strings.Join(order, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("command tree wrong:\n got: %v\nwant: %v", order, wantOrder)
	}
}

// TestServedCommandTreeCarriesAuditShowRow: SPEC §4.3 states the served tree
// is exactly that table, and the table has a row for `audit show`
// (faust-audit-followups S2, the read surface of the machine audit log).
// A served tree without the row is a lying contract: the command is
// dispatched (contractCommands carries it) but the contract the binary
// serves does not know it exists.
func TestServedCommandTreeCarriesAuditShowRow(t *testing.T) {
	_, env := schemaEnvelope(t)
	data, _ := env["data"].(map[string]any)
	commands, _ := data["commands"].([]any)
	if len(commands) == 0 {
		t.Fatalf("data.commands wrong: %v", data["commands"])
	}

	var auditRow map[string]any
	for _, c := range commands {
		cm, _ := c.(map[string]any)
		if name, _ := cm["name"].(string); name == "audit show" {
			auditRow = cm
		}
	}
	if auditRow == nil {
		t.Fatalf("the served command tree has no audit show row (SPEC §4.3 has one): %v", commands)
	}
	if auditRow["class"] != "read" {
		t.Fatalf("audit show class = %v, want read (a pure read, invariant 9)", auditRow["class"])
	}
	flags, _ := auditRow["flags"].([]any)
	joined := ""
	for _, f := range flags {
		s, _ := f.(string)
		joined += s + " "
	}
	if !strings.Contains(joined, "--json") {
		t.Fatalf("audit show flags = %q, want --json (every read command serves --json)", joined)
	}
	desc, _ := auditRow["description"].(string)
	if desc == "" {
		t.Fatal("audit show description is empty")
	}
	// The row must state the real behavior: read-only, the chain verification
	// it serves, and the exit codes the command actually returns (0 ok —
	// chain valid OR broken reported in the data, 1 usage, 4 read/IO failure).
	for _, want := range []string{"read-only", "chain", "0", "1", "4"} {
		if !strings.Contains(desc, want) {
			t.Fatalf("audit show description must state %q (the real behavior of the command); got: %q", want, desc)
		}
	}
}

// The complete command order is pinned by TestServedCommandTreeCarriesAgentRow.
// Check discovery through the binary, including the order of existing flags.
func TestSchemaCommandTreeServesGuardSuiteAndGrantFlags(t *testing.T) {
	r, _ := schemaEnvelope(t)
	var envelope struct {
		Data struct {
			Commands []struct {
				Name, Class, Description string
				Flags                    []string
			}
		}
	}
	if err := json.Unmarshal([]byte(r.stdout), &envelope); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"guard": {
			"--stage pre-commit|pre-push|pre-tool", "--stdin", "--paths",
			"--hook git|ci", "--batch", "--json", "--suite [path]",
		},
		"grant": {
			"--list", "--allow <cap>", "--revoke <cap>", "--all", "--add", "--confirm",
			"--json", "--dry-run", "--propose <cap>", "--requested-by <actor>",
			"--context <text>", "--pending", "--from-proposal", "--expires-in <dur>", "--granted-by <actor>",
		},
	}
	seen := map[string]bool{}
	for _, cmd := range envelope.Data.Commands {
		if cmd.Name == "" || seen[cmd.Name] || cmd.Flags == nil {
			t.Fatalf("invalid or duplicate command: %+v", cmd)
		}
		seen[cmd.Name] = true
		flags := map[string]bool{}
		for _, flag := range cmd.Flags {
			key, _, _ := strings.Cut(flag, " ")
			if key == "" || flags[key] {
				t.Errorf("%s: empty or duplicate flag %q", cmd.Name, flag)
			}
			flags[key] = true
		}
		if expected, ok := want[cmd.Name]; ok && !reflect.DeepEqual(cmd.Flags, expected) {
			t.Errorf("%s flags = %v, want %v", cmd.Name, cmd.Flags, expected)
		}
		if cmd.Name == "grant" {
			for _, term := range []string{"--propose", "grants nothing", "--pending", "--from-proposal", "--expires-in"} {
				if !strings.Contains(cmd.Description, term) {
					t.Errorf("grant description missing %q", term)
				}
			}
		}
		if cmd.Name == "guard" && cmd.Class != "read" || cmd.Name == "grant" && cmd.Class != "write" {
			t.Errorf("%s: unexpected class %q", cmd.Name, cmd.Class)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("missing command %q", name)
		}
	}
}

package schema

// Tests for the emitted JSON Schema of jai_faust.yml (T56, S8/S9): the schema
// must accept exactly the manifest shape SPEC §3.3 and the strict decoder
// accept. The committed contract fixture (e2e/lab/contract/jai_faust.yml) is the
// authoritative shape evidence: its services[].readiness uses the NESTED
// form readiness.{port|http|log}, so the emitted readiness schema must wrap
// each probe in its own key and must still reject a flat probe, an entry
// offering two keys at once, and an entry offering none.
//
// The two-dependency cap forbids a JSON Schema library, so a small test-only
// validator below covers exactly the subset the schema emits (type, required,
// properties, patternProperties, additionalProperties(false), enum, pattern,
// minimum, maximum, items, anyOf/oneOf). It is a test scaffold, not a schema
// engine.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// contractFixture is the committed A/B fixture (read-only; e2e/ is never
// modified by tests).
var contractFixture = filepath.Join("..", "..", "e2e", "lab", "contract", "jai_faust.yml")

func readFixtureManifest(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(contractFixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	m, ok := yamlToJSONValue(raw).(map[string]any)
	if !ok {
		t.Fatalf("fixture is not a mapping: %T", raw)
	}
	return m
}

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

// readinessSchema extracts the services[].readiness subschema from the
// emitted document.
func readinessSchema(t *testing.T) map[string]any {
	t.Helper()
	s := manifestSchema()
	props, _ := s["properties"].(map[string]any)
	services, _ := props["services"].(map[string]any)
	items, _ := services["items"].(map[string]any)
	itemProps, _ := items["properties"].(map[string]any)
	readiness, _ := itemProps["readiness"].(map[string]any)
	if readiness == nil {
		t.Fatal("emitted schema has no services[].readiness")
	}
	return readiness
}

// ---- the emitted schema accepts the contract fixture -----------------------

func TestEmittedSchemaAcceptsContractFixture(t *testing.T) {
	fixture := readFixtureManifest(t)
	if fixture["version"] != float64(1) || fixture["commands"] == nil || fixture["boundaries"] == nil {
		t.Fatalf("fixture does not exercise version/commands/boundaries: %v", fixture)
	}
	// The fixture must carry the nested readiness shape this test guards.
	svcs, _ := fixture["services"].([]any)
	if len(svcs) == 0 {
		t.Fatal("fixture must declare at least one service")
	}
	svc, _ := svcs[0].(map[string]any)
	r, _ := svc["readiness"].(map[string]any)
	if _, ok := r["http"]; !ok {
		t.Fatalf("fixture service must use the nested http readiness shape: %v", r)
	}
	if errs := validateSchemaNode(manifestSchema(), fixture, "$"); len(errs) != 0 {
		t.Fatalf("emitted schema rejects e2e/lab/contract/jai_faust.yml: %v", errs)
	}
}

func TestReadinessSchemaAcceptsEachNestedProbe(t *testing.T) {
	rs := readinessSchema(t)
	cases := []struct {
		name string
		val  map[string]any
	}{
		{
			"port",
			map[string]any{"port": float64(5432)},
		},
		{
			"http with expect_status as a list (fixture shape)",
			map[string]any{"http": map[string]any{
				"url":           "http://127.0.0.1:18321/health",
				"expect_status": []any{float64(200)},
			}},
		},
		{
			"log",
			map[string]any{"log": map[string]any{
				"pattern": "worker ready after [0-9]+ms",
				"stream":  "stdout",
			}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if errs := validateSchemaNode(rs, tc.val, "$.readiness"); len(errs) != 0 {
				t.Fatalf("nested readiness %v must be accepted: %v", tc.val, errs)
			}
		})
	}
}

// ---- the emitted schema rejects shapes the decoder rejects -----------------

func TestReadinessSchemaRejectsFlatProbe(t *testing.T) {
	rs := readinessSchema(t)
	// The flat form {url, expect_status} is what SPEC §3.3, manifest.Readiness
	// and validate all reject: readiness is nested under port|http|log.
	flat := map[string]any{
		"url":           "http://127.0.0.1:18321/health",
		"expect_status": []any{float64(200)},
	}
	errs := validateSchemaNode(rs, flat, "$.readiness")
	if len(errs) == 0 {
		t.Fatalf("flat probe must be rejected by the emitted schema: %v", flat)
	}
}

func TestReadinessSchemaRejectsTwoKeys(t *testing.T) {
	rs := readinessSchema(t)
	two := map[string]any{
		"port": float64(5432),
		"http": map[string]any{"url": "http://127.0.0.1:8080/healthz"},
	}
	if errs := validateSchemaNode(rs, two, "$.readiness"); len(errs) == 0 {
		t.Fatal("readiness offering two keys must be rejected (readiness_ambiguous)")
	}
}

func TestReadinessSchemaRejectsNone(t *testing.T) {
	rs := readinessSchema(t)
	if errs := validateSchemaNode(rs, map[string]any{}, "$.readiness"); len(errs) == 0 {
		t.Fatal("readiness offering no key must be rejected (readiness_missing)")
	}
}

// ---- test-only JSON Schema validator ---------------------------------------
//
// Covers exactly the subset internal/schema emits: type, required,
// properties, patternProperties, additionalProperties(false), enum, pattern,
// minimum, maximum, items, anyOf/oneOf. Unknown keywords (description,
// $schema, title) are annotations and ignored.

// asAnySlice normalizes the Go-native slices manifestSchema() emits
// ([]string, []int) into the []any space the validator works in; schemas
// served over JSON arrive as []any already.
func asAnySlice(v any) ([]any, bool) {
	switch x := v.(type) {
	case []any:
		return x, true
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out, true
	case []int:
		out := make([]any, len(x))
		for i, n := range x {
			out[i] = float64(n)
		}
		return out, true
	}
	return nil, false
}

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
	if enum, ok := asAnySlice(s["enum"]); ok {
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
		if req, ok := asAnySlice(s["required"]); ok {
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
	if anyOf, okAny := asAnySlice(s["anyOf"]); okAny {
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
	if oneOf, okOne := asAnySlice(s["oneOf"]); okOne {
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

// ---- S25.7: the served schema does not deny that checks execute -----------

func TestServedSchemaDoesNotClaimChecksAreNeverExecuted(t *testing.T) {
	s := manifestSchema()
	props, _ := s["properties"].(map[string]any)
	verification, _ := props["verification"].(map[string]any)
	if verification == nil {
		t.Fatal("emitted schema has no verification section")
	}
	desc, _ := verification["description"].(string)
	for _, forbidden := range []string{"does NOT execute", "execution belongs to the consumer"} {
		if strings.Contains(desc, forbidden) {
			t.Fatalf("verification.description still claims jai_faust never runs the checks (%q): %q", forbidden, desc)
		}
	}
	if !strings.Contains(desc, "jai_faust baseline") || !strings.Contains(desc, "checks/declared") {
		t.Fatalf("verification.description must name the commands that execute the checks behind a grant of checks/declared: %q", desc)
	}
	checkProps, _ := verification["properties"].(map[string]any)
	checks, _ := checkProps["checks"].(map[string]any)
	items, _ := checks["items"].(map[string]any)
	itemDesc, _ := items["description"].(string)
	if strings.Contains(itemDesc, "does not execute") {
		t.Fatalf("verification.checks[].description still denies execution: %q", itemDesc)
	}
}

// ---- S25.8: commands.* order is the sorted key order ---------------------

func TestServedBaselineDescriptionStatesTheRealOrder(t *testing.T) {
	var desc string
	for _, c := range Build().Commands {
		if c.Name == "baseline" {
			desc = c.Description
		}
	}
	if desc == "" {
		t.Fatal("the served command tree has no baseline entry")
	}
	if !strings.Contains(desc, "sorted-key order") {
		t.Fatalf("commands.* is enumerated in sorted key order (the manifest decodes it as a map); the served description must say so: %q", desc)
	}
}

// ---- T78 (S45): the served setup.validation_commands text names the grant --

func TestServedSchemaSetupValidationNamesTheGrant(t *testing.T) {
	s := manifestSchema()
	props, _ := s["properties"].(map[string]any)
	setup, _ := props["setup"].(map[string]any)
	if setup == nil {
		t.Fatal("emitted schema has no setup section")
	}
	sp, _ := setup["properties"].(map[string]any)
	vc, _ := sp["validation_commands"].(map[string]any)
	if vc == nil {
		t.Fatal("setup schema has no validation_commands property")
	}
	desc, _ := vc["description"].(string)
	if strings.Contains(desc, "Run by jai_faust up after services are ready; skip") {
		t.Fatalf("validation_commands.description still claims jai_faust up runs them unconditionally: %q", desc)
	}
	if !strings.Contains(desc, "setup/validation") {
		t.Fatalf("validation_commands.description must name the capability setup/validation: %q", desc)
	}
	if !strings.Contains(strings.ToLower(desc), "grant") {
		t.Fatalf("validation_commands.description must name the grant: %q", desc)
	}
}

// ---- the served guard text names the quoted-token rule the code implements --
//
// Served text is contract: a description that still states the pre-fix token
// rule (split on whitespace) is a lie of omission about the rule the code
// now implements (a quoted run is one token; a quoted token containing
// whitespace is judged both whole and as its inner pieces).

func TestServedGuardDescriptionNamesTheQuotedTokenRule(t *testing.T) {
	var desc string
	for _, c := range Build().Commands {
		if c.Name == "guard" {
			desc = c.Description
		}
	}
	if desc == "" {
		t.Fatal("the served command tree has no guard entry")
	}
	for _, want := range []string{
		"quote-aware",
		"a quoted run is one token",
		"judged both whole and as its inner pieces",
		"collapse lexically",
		"symlink aliases included",
	} {
		if !strings.Contains(desc, want) {
			t.Fatalf("guard description must name the quoted-token rule %q; the served text would lie about the implemented rule: %q", want, desc)
		}
	}
}

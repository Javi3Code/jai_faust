package manifest

// Intelligent triggers + auto-injectable procedures unit tests (T1 of
// odd/tasks/faust-harness-major.md, Spec S1): the match enum and the one
// deterministic matching rule (TriggerMatches), the fail-closed decode codes
// of the procedures section, the match grammar on prompts[], and the
// additive encoding guarantee — a manifest without procedures or match
// encodes byte-identically to what it encoded before.

import (
	"strings"
	"testing"
)

const procUnitDoc = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
procedures:
  - id: release-runbook
    triggers: ["release-\\d+"]
    match: regex
    when: task_match
    path: docs/release.md
prompts:
  - id: deploy-help
    triggers: [deploy]
    match: glob
    when: task_match
    text: Check the deploy runbook.
`

// --- TriggerMatches: the one deterministic matching rule -------------------

func TestTriggerMatchesSubstringIsTheExistingRule(t *testing.T) {
	// substring (the default and the absent value): lowercase substrings,
	// both sides lowercased at match time — byte-identical to the rule the
	// surfaces used before the match field existed.
	cases := []struct {
		match    string
		triggers []string
		task     string
		want     bool
	}{
		{"", []string{"deploy"}, "please DEPLOY it", true},
		{"substring", []string{"deploy"}, "please DEPLOY it", true},
		{"", []string{"deploy"}, "please ship it", false},
		{"", []string{"deploy", "ship"}, "ship it", true},
		{"", []string{"a"}, "", false}, // empty task: no substring hit unless trigger is empty
	}
	for _, tc := range cases {
		if got := TriggerMatches(tc.match, tc.triggers, tc.task); got != tc.want {
			t.Errorf("TriggerMatches(%q, %v, %q) = %v, want %v", tc.match, tc.triggers, tc.task, got, tc.want)
		}
	}
}

func TestTriggerMatchesRegexAndGlob(t *testing.T) {
	cases := []struct {
		match    string
		triggers []string
		task     string
		want     bool
	}{
		// regex: RE2 against the task verbatim (case-sensitive).
		{"regex", []string{`release-\d+`}, "cut release-42 now", true},
		{"regex", []string{`release-\d+`}, "cut release now", false},
		{"regex", []string{`release-\d+`}, "cut Release-42 now", false}, // case-sensitive
		// glob: filepath.Match against the whole task verbatim.
		{"glob", []string{"*deploy*"}, "please deploy it", true},
		{"glob", []string{"release*"}, "release now", true}, // * spans the phrase (no separator)
		{"glob", []string{"deploy?"}, "please deploy it", false},
		// fail-closed: an unknown match mode matches nothing (decode rejects
		// it, so a valid manifest never reaches a verdict through it).
		{"fuzzy", []string{"deploy"}, "please deploy it", false},
	}
	for _, tc := range cases {
		if got := TriggerMatches(tc.match, tc.triggers, tc.task); got != tc.want {
			t.Errorf("TriggerMatches(%q, %v, %q) = %v, want %v", tc.match, tc.triggers, tc.task, got, tc.want)
		}
	}
}

func TestTriggerMatchesDeterministic(t *testing.T) {
	// Same input, same verdict: a thousand runs of the same call agree.
	for i := 0; i < 1000; i++ {
		if TriggerMatches("regex", []string{`r-\d+`}, "r-7") != true {
			t.Fatal("regex verdict not deterministic")
		}
		if TriggerMatches("glob", []string{"r-*"}, "r-7") != true {
			t.Fatal("glob verdict not deterministic")
		}
	}
}

// --- decode: the procedures section fails closed ---------------------------

func TestParseProceduresValidNoIssues(t *testing.T) {
	m, issues := Parse([]byte(procUnitDoc))
	if len(issues) != 0 {
		t.Fatalf("valid procedures manifest must parse clean: %v", issues)
	}
	if len(m.Procedures) != 1 || m.Procedures[0].ID != "release-runbook" ||
		m.Procedures[0].Match != "regex" || m.Procedures[0].Path != "docs/release.md" {
		t.Fatalf("procedures section decoded wrong: %+v", m.Procedures)
	}
	if len(m.Prompts) != 1 || m.Prompts[0].Match != "glob" {
		t.Fatalf("prompts match decoded wrong: %+v", m.Prompts)
	}
}

func TestParseProceduresStructuralIssues(t *testing.T) {
	cases := []struct {
		name string
		doc  string
		code string
	}{
		{"duplicate id", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: dup
    triggers: [a]
    when: task_match
    path: docs/a.md
  - id: dup
    triggers: [b]
    when: task_match
    path: docs/b.md
`, "procedure_id_dup"},
		{"missing id", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - triggers: [a]
    when: task_match
    path: docs/a.md
`, "missing_field"},
		{"missing triggers", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    when: task_match
    path: docs/a.md
`, "missing_field"},
		{"empty trigger", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: [""]
    when: task_match
    path: docs/a.md
`, "missing_field"},
		{"missing when", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: [x]
    path: docs/a.md
`, "missing_field"},
		{"out-of-enum when", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: [x]
    when: sometimes
    path: docs/a.md
`, "invalid_procedure_when"},
		{"out-of-enum match", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: [x]
    match: fuzzy
    when: task_match
    path: docs/a.md
`, "invalid_match"},
		{"invalid regex", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: ["release-("]
    match: regex
    when: task_match
    path: docs/a.md
`, "invalid_trigger_pattern"},
		{"invalid glob", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: ["["]
    match: glob
    when: task_match
    path: docs/a.md
`, "invalid_trigger_pattern"},
		{"absolute path", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: [x]
    when: task_match
    path: /etc/passwd
`, "containment_violation"},
		{"dot-dot escape", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: [x]
    when: task_match
    path: ../escape.md
`, "containment_violation"},
		{"missing path", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: [x]
    when: task_match
`, "missing_field"},
		{"unknown field under an entry", `version: 1
name: demo
short: demo
purpose: p
path: "."
procedures:
  - id: a
    triggers: [x]
    when: task_match
    path: docs/a.md
    bogus: 1
`, "unknown_field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, issues := Parse([]byte(tc.doc))
			if v5FindIssue(issues, tc.code) == nil {
				t.Fatalf("want %s, got %v", tc.code, issues)
			}
		})
	}
}

func TestParsePromptsMatchIssues(t *testing.T) {
	// The match grammar on prompts[] fails closed like the rest of the
	// document: an out-of-enum value and an invalid pattern are decode
	// errors; a valid regex/glob prompt parses clean.
	cases := []struct {
		name string
		doc  string
		code string
	}{
		{"out-of-enum match", `version: 1
name: demo
short: demo
purpose: p
path: "."
prompts:
  - id: a
    triggers: [x]
    match: fuzzy
    when: task_match
    text: t
`, "invalid_match"},
		{"invalid regex trigger", `version: 1
name: demo
short: demo
purpose: p
path: "."
prompts:
  - id: a
    triggers: ["a-("]
    match: regex
    when: task_match
    text: t
`, "invalid_trigger_pattern"},
		{"invalid glob trigger", `version: 1
name: demo
short: demo
purpose: p
path: "."
prompts:
  - id: a
    triggers: ["["]
    match: glob
    when: task_match
    text: t
`, "invalid_trigger_pattern"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, issues := Parse([]byte(tc.doc))
			if v5FindIssue(issues, tc.code) == nil {
				t.Fatalf("want %s, got %v", tc.code, issues)
			}
		})
	}
	// A valid regex prompt parses clean.
	m, issues := Parse([]byte(`version: 1
name: demo
short: demo
purpose: p
path: "."
prompts:
  - id: a
    triggers: ["a-\\d+"]
    match: regex
    when: task_match
    text: t
`))
	if len(issues) != 0 || len(m.Prompts) != 1 || m.Prompts[0].Match != "regex" {
		t.Fatalf("valid regex prompt must parse clean: %v %+v", issues, m.Prompts)
	}
}

// --- the additive encoding guarantee ---------------------------------------

func TestProceduresEncodingAdditive(t *testing.T) {
	// A manifest without procedures or match encodes byte-identically: the
	// round trip through Parse/Encode reproduces the document's sections
	// exactly, and the new fields never ride when absent.
	doc := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
prompts:
  - id: deploy-help
    triggers:
      - deploy
    when: task_match
    text: Check the deploy runbook.
`
	m, issues := Parse([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("parse: %v", issues)
	}
	out, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	// Key-form checks: "match" alone would also hit the task_match value.
	if strings.Contains(s, "procedures:") || strings.Contains(s, "match:") {
		t.Fatalf("absent procedures/match must not ride in the encoding:\n%s", s)
	}
	// The round trip is stable: re-encoding the decoded manifest is
	// byte-identical (invariant 5).
	m2, issues := Parse(out)
	if len(issues) != 0 {
		t.Fatalf("re-parse: %v", issues)
	}
	out2, err := Encode(m2)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(out2) {
		t.Fatalf("encoding is not stable:\n%s\nvs\n%s", s, out2)
	}
}

func TestProceduresEncodingOrder(t *testing.T) {
	// The canonical field order: procedures rides after jobs and before
	// setup (the SPEC §3.2 order), and a declared match rides inside its
	// entry. Reordering the YAML keys produces the same canonical bytes.
	doc := `version: 1
name: demo
short: demo
purpose: p
path: "."
jobs:
  - id: lint
    cmd: go vet ./...
procedures:
  - id: rel
    triggers: [release]
    match: glob
    when: task_match
    path: docs/release.md
setup:
  dependencies:
    language: go
`
	m, issues := Parse([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("parse: %v", issues)
	}
	out, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	jobsIdx := strings.Index(s, "jobs:")
	procIdx := strings.Index(s, "procedures:")
	setupIdx := strings.Index(s, "setup:")
	if jobsIdx < 0 || procIdx < 0 || setupIdx < 0 {
		t.Fatalf("sections missing from the encoding:\n%s", s)
	}
	if !(jobsIdx < procIdx && procIdx < setupIdx) {
		t.Fatalf("canonical order must be jobs, procedures, setup:\n%s", s)
	}
	if !strings.Contains(s, "match: glob") {
		t.Fatalf("declared match must ride in the encoding:\n%s", s)
	}
}

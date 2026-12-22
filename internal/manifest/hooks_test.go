package manifest

// Declarative hooks surface unit tests (harness-major T2 of
// odd/tasks/faust-harness-major.md, Spec S2): strict decode of the
// {pre_commit, pre_push, ci} union, the lexical half of the containment rule,
// the ${VAR} whitelist on the cmd form, and the encode preservation floor —
// a manifest without hooks encodes byte-identically to what it encoded
// before the surface existed (the key is absent, not empty).

import (
	"strings"
	"testing"
)

const hooksTestManifest = `version: 1
name: demo
short: demo
purpose: demo repo
path: "."
hooks:
  pre_commit: scripts/hooks/pre-commit.sh
  pre_push:
    cmd: make lint
  ci: scripts/hooks/ci.sh
`

// ---- strict decode ------------------------------------------------------------

func TestHooksParseStrict(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	// The happy path decodes with no issues and the union lands in the
	// canonical shape: the bare string is the script path, the object the cmd.
	m, issues := Parse([]byte(hooksTestManifest))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	if m.Hooks == nil {
		t.Fatal("Hooks must decode")
	}
	if m.Hooks.PreCommit == nil || m.Hooks.PreCommit.Shorthand != "scripts/hooks/pre-commit.sh" || m.Hooks.PreCommit.Cmd != "" {
		t.Fatalf("pre_commit wrong: %+v", m.Hooks.PreCommit)
	}
	if m.Hooks.PrePush == nil || m.Hooks.PrePush.Cmd != "make lint" || m.Hooks.PrePush.Shorthand != "" {
		t.Fatalf("pre_push wrong: %+v", m.Hooks.PrePush)
	}
	if m.Hooks.Ci == nil || m.Hooks.Ci.Shorthand != "scripts/hooks/ci.sh" {
		t.Fatalf("ci wrong: %+v", m.Hooks.Ci)
	}

	cases := []struct {
		name      string
		yaml      string
		wantCode  string
		wantField string
	}{
		{
			"unknown key under hooks",
			strings.Replace(hooksTestManifest, "  ci: scripts/hooks/ci.sh\n",
				"  ci: scripts/hooks/ci.sh\n  bogus: x\n", 1),
			"unknown_field", "hooks.bogus",
		},
		{
			"unknown key inside a hook entry",
			strings.Replace(hooksTestManifest, "    cmd: make lint\n",
				"    cmd: make lint\n    bogus: 1\n", 1),
			"unknown_field", "hooks.pre_push.bogus",
		},
		{
			"non-string non-object entry",
			strings.Replace(hooksTestManifest, "  ci: scripts/hooks/ci.sh\n",
				"  ci: 42\n", 1),
			"decode_error", "hooks.ci",
		},
		{
			"hooks is not a mapping",
			strings.Replace(hooksTestManifest, "hooks:\n  pre_commit: scripts/hooks/pre-commit.sh\n  pre_push:\n    cmd: make lint\n  ci: scripts/hooks/ci.sh\n",
				"hooks: [a, b]\n", 1),
			"decode_error", "hooks",
		},
		{
			"empty entry object",
			strings.Replace(hooksTestManifest, "  pre_push:\n    cmd: make lint\n",
				"  pre_push: {}\n", 1),
			"missing_field", "hooks.pre_push",
		},
		{
			"empty script path",
			strings.Replace(hooksTestManifest, "  pre_commit: scripts/hooks/pre-commit.sh\n",
				"  pre_commit: \"\"\n", 1),
			"missing_field", "hooks.pre_commit",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, iss := Parse([]byte(tc.yaml))
			found := false
			for _, i := range iss {
				if i.Code == tc.wantCode && i.Field == tc.wantField {
					found = true
				}
			}
			if !found {
				t.Fatalf("no %s issue for field %q in %v", tc.wantCode, tc.wantField, iss)
			}
		})
	}
}

// ---- newline values are rejected at decode (R1-001) ----------------------------

// The CI fragment embeds a declared value into a YAML literal block scalar
// (`run: |`), where a newline cannot be neutralized by shell quoting: it
// breaks out of the block. A declared value with a newline is therefore a
// decode error (exit 2), fail-closed, in both forms (script path and cmd).
func TestHooksNewlineValuesRejected(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	cases := []struct {
		name      string
		yaml      string
		wantField string
	}{
		{
			"newline in an inline cmd",
			strings.Replace(hooksTestManifest, "    cmd: make lint\n",
				"    cmd: \"echo hi\\necho bye\"\n", 1),
			"hooks.pre_push.cmd",
		},
		{
			"newline in a script path",
			strings.Replace(hooksTestManifest, "  pre_commit: scripts/hooks/pre-commit.sh\n",
				"  pre_commit: \"scripts/hook\\ns.sh\"\n", 1),
			"hooks.pre_commit",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, iss := Parse([]byte(tc.yaml))
			found := false
			for _, i := range iss {
				if i.Code == "decode_error" && i.Field == tc.wantField {
					found = true
				}
			}
			if !found {
				t.Fatalf("no decode_error issue for field %q in %v", tc.wantField, iss)
			}
		})
	}
}

// ---- null entries are rejected at decode (R1-002) -------------------------------

// A null entry (`~` / `null`) is an entry with neither a script path nor a
// cmd: reject it with the same missing_field code the empty-entry rule uses.
// It must never decode into a declared entry — yaml.v3 keeps the raw scalar
// text in the node value, so `~`/`null` would otherwise become a literal
// script path.
func TestHooksNullEntryRejected(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	cases := []struct {
		name string
		yaml string
		key  string
	}{
		{
			"tilde null entry",
			strings.Replace(hooksTestManifest, "  pre_commit: scripts/hooks/pre-commit.sh\n",
				"  pre_commit: ~\n", 1),
			"pre_commit",
		},
		{
			"explicit null entry",
			strings.Replace(hooksTestManifest, "  pre_push:\n    cmd: make lint\n",
				"  pre_push: null\n", 1),
			"pre_push",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, iss := Parse([]byte(tc.yaml))
			found := false
			for _, i := range iss {
				if i.Code == "missing_field" && i.Field == "hooks."+tc.key {
					found = true
				}
			}
			if !found {
				t.Fatalf("no missing_field issue for hooks.%s in %v", tc.key, iss)
			}
			// The null entry must not decode into a declared entry: the key
			// stays absent, never a literal "~"/"null" script path.
			if m != nil && m.Hooks != nil {
				var e *HookEntry
				switch tc.key {
				case "pre_commit":
					e = m.Hooks.PreCommit
				case "pre_push":
					e = m.Hooks.PrePush
				}
				if e != nil {
					t.Fatalf("hooks.%s must stay absent, got %+v", tc.key, *e)
				}
			}
		})
	}
}

// ---- lexical containment -------------------------------------------------------

func TestHooksLexicalContainment(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	cases := []struct {
		name string
		yaml string
	}{
		{
			"absolute path",
			strings.Replace(hooksTestManifest, "scripts/hooks/pre-commit.sh", "/etc/passwd", 1),
		},
		{
			"escaping path",
			strings.Replace(hooksTestManifest, "scripts/hooks/pre-commit.sh", "../outside.sh", 1),
		},
		{
			"escaping path mid-segment",
			strings.Replace(hooksTestManifest, "scripts/hooks/pre-commit.sh", "scripts/../../outside.sh", 1),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, iss := Parse([]byte(tc.yaml))
			found := false
			for _, i := range iss {
				if i.Code == "containment_violation" && i.Field == "hooks.pre_commit" {
					found = true
				}
			}
			if !found {
				t.Fatalf("no containment_violation for hooks.pre_commit in %v", iss)
			}
		})
	}
}

// ---- ${VAR} whitelist on the cmd form ------------------------------------------

func TestHooksCmdVarWhitelist(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	// A whitelisted variable is fine.
	ok := strings.Replace(hooksTestManifest, "    cmd: make lint\n",
		"    cmd: make ${REPO_ROOT}/lint\n", 1)
	if _, iss := Parse([]byte(ok)); len(iss) != 0 {
		t.Fatalf("whitelisted ${REPO_ROOT} must decode clean: %v", iss)
	}

	// A non-whitelisted variable is env_var_invalid, like every other
	// manifest command string (SPEC §3.4).
	bad := strings.Replace(hooksTestManifest, "    cmd: make lint\n",
		"    cmd: make ${AWS_SECRET_ACCESS_KEY}\n", 1)
	_, iss := Parse([]byte(bad))
	found := false
	for _, i := range iss {
		if i.Code == "env_var_invalid" && i.Field == "hooks.pre_push.cmd" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no env_var_invalid for hooks.pre_push.cmd in %v", iss)
	}
}

// ---- encode: round trip and the preservation floor ------------------------------

func TestHooksEncodeRoundTrip(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	m, issues := Parse([]byte(hooksTestManifest))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := `version: 1
name: demo
short: demo
purpose: demo repo
path: .
hooks:
  pre_commit: scripts/hooks/pre-commit.sh
  pre_push:
    cmd: make lint
  ci: scripts/hooks/ci.sh
`
	if string(got) != want {
		t.Fatalf("Encode not byte-identical to golden:\nwant:\n%s\ngot:\n%s", want, got)
	}
	// The emitted bytes re-decode to the same surface: the union round-trips.
	m2, iss2 := Parse(got)
	if len(iss2) != 0 {
		t.Fatalf("re-parse issues: %v", iss2)
	}
	got2, _ := Encode(m2)
	if string(got2) != string(got) {
		t.Fatalf("re-encode not stable:\n%s\n%s", got, got2)
	}
}

func TestHooksAbsentEncodesByteIdentical(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	// The preservation floor: a manifest without the surface encodes exactly
	// as it encoded before the surface existed — the hooks key is absent,
	// not empty.
	input := `version: 1
name: demo
short: demo
purpose: demo repo
path: "."
`
	m, issues := Parse([]byte(input))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	if m.Hooks != nil {
		t.Fatalf("Hooks must stay nil when absent: %+v", m.Hooks)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := `version: 1
name: demo
short: demo
purpose: demo repo
path: .
`
	if string(got) != want {
		t.Fatalf("Encode not byte-identical to the pre-surface golden:\nwant:\n%s\ngot:\n%s", want, got)
	}
	if strings.Contains(string(got), "hooks") {
		t.Fatalf("Encode must not carry the hooks key when absent: %s", got)
	}
}

func TestHooksEmptySurfaceEncodes(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	// `hooks: {}` declares the surface with no entries: it encodes as the
	// empty mapping and decodes back to an empty non-nil surface.
	input := strings.Replace(hooksTestManifest,
		"hooks:\n  pre_commit: scripts/hooks/pre-commit.sh\n  pre_push:\n    cmd: make lint\n  ci: scripts/hooks/ci.sh\n",
		"hooks: {}\n", 1)
	m, issues := Parse([]byte(input))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	if m.Hooks == nil {
		t.Fatal("hooks: {} must decode to an empty non-nil surface")
	}
	if m.Hooks.PreCommit != nil || m.Hooks.PrePush != nil || m.Hooks.Ci != nil {
		t.Fatalf("empty surface must carry no entries: %+v", m.Hooks)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(got), "hooks: {}") {
		t.Fatalf("hooks: {} must encode as the empty mapping: %s", got)
	}
}

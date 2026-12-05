package manifest

// Encode-path tests (T29/S9): the manifest must round-trip through
// Encode/Parse with stable key order, no timestamps, shorthand-vs-object
// command encoding, and byte-identical repeated encodes (SPEC §4.3 init
// idempotency: re-running with identical inputs produces a byte-identical
// file).

import (
	"strings"
	"testing"
)

func iPtr(v int) *int { return &v }

func TestEncodeMinimalScaffold(t *testing.T) {
	m := &Manifest{
		Version: 1,
		Name:    "demo",
		Short:   "demo",
		Purpose: "A demo repository.",
		Path:    ".",
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := "version: 1\nname: demo\nshort: demo\npurpose: A demo repository.\npath: .\n"
	if string(got) != want {
		t.Fatalf("Encode = %q, want %q", got, want)
	}
	// Deterministic: repeated encodes are byte-identical.
	again, _ := Encode(m)
	if string(again) != string(got) {
		t.Fatalf("Encode not deterministic:\n%q\n%q", got, again)
	}
}

func TestEncodeCommandsShorthandAndObject(t *testing.T) {
	m := &Manifest{
		Version: 1,
		Name:    "demo",
		Short:   "demo",
		Purpose: "p.",
		Path:    ".",
		Commands: map[string]*Command{
			"build": {Shorthand: "go build ./..."},
			"lint":  {Cmd: "golangci-lint run", TimeoutS: iPtr(300), Env: map[string]string{"Z": "1", "A": "2"}},
		},
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: .\n" +
		"commands:\n" +
		"  build: go build ./...\n" +
		"  lint:\n" +
		"    cmd: golangci-lint run\n" +
		"    timeout_s: 300\n" +
		"    env:\n" +
		"      A: \"2\"\n" +
		"      Z: \"1\"\n"
	if string(got) != want {
		t.Fatalf("Encode = %q, want %q", got, want)
	}
}

func TestEncodeOmitsEmptyOptionalFields(t *testing.T) {
	m := &Manifest{Version: 1, Name: "demo", Short: "demo", Purpose: "p.", Path: "."}
	got, _ := Encode(m)
	for _, absent := range []string{"stack:", "commands:", "services:", "boundaries:", "tooling:", "context:"} {
		if strings.Contains(string(got), absent) {
			t.Fatalf("empty optional field %q must be omitted: %q", absent, got)
		}
	}
}

func TestEncodeRoundTripStable(t *testing.T) {
	m, issues := Parse([]byte(fullManifest))
	if len(issues) != 0 {
		t.Fatalf("fixture parse issues: %v", issues)
	}
	first, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	m2, issues := Parse(first)
	if len(issues) != 0 {
		t.Fatalf("round-trip parse issues: %v\nencoded:\n%s", issues, first)
	}
	second, err := Encode(m2)
	if err != nil {
		t.Fatalf("re-Encode: %v", err)
	}
	if string(second) != string(first) {
		t.Fatalf("round-trip not byte-stable:\n%s\n---\n%s", first, second)
	}
	// Shorthand/object command forms survive the round trip.
	if m2.Commands["build"].Shorthand != "go build ./..." {
		t.Fatalf("shorthand command lost: %+v", m2.Commands["build"])
	}
	if m2.Commands["test"].Cmd != "go test ./... -race" || m2.Commands["test"].Shorthand != "" {
		t.Fatalf("object command lost: %+v", m2.Commands["test"])
	}
}

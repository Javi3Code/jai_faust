package suite

// T78 (S41/S44): the declared setup.validation_commands set resolves as the
// capability `setup/validation`, fingerprinted over the complete document
// through the same capability path as checks/declared (S24). Two
// load-bearing properties:
//
//   - the fingerprint is a pure function of the declared document and not of
//     the machine: faust.lock is committed, so the same manifest must resolve
//     to the same fingerprint under two different repository roots, while a
//     change to any byte of the declared set must resolve to a different one
//     (fail-closed drift);
//   - a manifest that declares no setup validation commands resolves no
//     setup/validation capability at all (the row in `suite plan` stays
//     additive).

import (
	"strings"
	"testing"
)

const setupCapabilityManifest = `version: 1
name: demo
short: demo
purpose: Setup validation capability test repository.
path: "."
setup:
  validation_commands:
    - "go build ./..."
    - "go test ./..."
`

func TestSetupValidationResolvesAsOneCapability(t *testing.T) {
	m := parseChecksManifest(t, setupCapabilityManifest)

	one := findCapability(Resolve(m, "/scratch/machine-a/repo"), "setup/validation")
	if one == nil {
		t.Fatalf("a repository declaring setup.validation_commands must resolve setup/validation")
	}
	if one.Type != "setup" || one.Name != "validation" {
		t.Fatalf("capability = %+v, want type setup name validation", one)
	}
	if !strings.HasPrefix(one.Fingerprint, "sha256:") || len(one.Fingerprint) != len("sha256:")+64 {
		t.Fatalf("fingerprint %q must be sha256:<64 hex>", one.Fingerprint)
	}

	// Machine-independence: the document carries the declared forms, so the
	// fingerprint is identical under any repository root (S28.7).
	other := findCapability(Resolve(m, "/scratch/machine-b/other/repo"), "setup/validation")
	if other == nil || other.Fingerprint != one.Fingerprint {
		t.Fatalf("fingerprint must not depend on the repository root: a=%v b=%v", one.Fingerprint, other)
	}

	// The document covers the declared commands in declaration order, with the
	// repo-root cwd in declared form.
	raw, ok := one.Doc["commands"].([]any)
	if !ok || len(raw) != 2 {
		t.Fatalf("doc.commands = %v, want the two declared commands", one.Doc["commands"])
	}
	first, _ := raw[0].(map[string]any)
	if first["cmd"] != "go build ./..." {
		t.Fatalf("doc.commands[0].cmd = %v, want the first declared command verbatim", first["cmd"])
	}
	if cwd, _ := first["cwd"].(string); !strings.Contains(cwd, "REPO_ROOT") {
		t.Fatalf("doc.commands[0].cwd = %v, must record the repo-root cwd in declared form", first["cwd"])
	}
	second, _ := raw[1].(map[string]any)
	if second["cmd"] != "go test ./..." {
		t.Fatalf("doc.commands[1].cmd = %v, declaration order must survive", second["cmd"])
	}
}

func TestSetupValidationDriftChangesFingerprint(t *testing.T) {
	base := parseChecksManifest(t, setupCapabilityManifest)
	before := findCapability(Resolve(base, "/scratch/repo"), "setup/validation")
	if before == nil {
		t.Fatal("baseline capability missing")
	}

	drifted := parseChecksManifest(t, setupCapabilityManifest)
	drifted.Setup.ValidationCommands[1] = "go test ./... -count=1" // one byte of meaning changed
	after := findCapability(Resolve(drifted, "/scratch/repo"), "setup/validation")
	if after == nil {
		t.Fatal("drifted capability missing")
	}
	if after.Fingerprint == before.Fingerprint {
		t.Fatalf("changing a declared command must change the fingerprint (fail-closed drift): both %q", after.Fingerprint)
	}
}

func TestNoSetupNoSetupValidationCapability(t *testing.T) {
	m := parseChecksManifest(t, checksCapabilityManifest) // declares checks, no setup
	if one := findCapability(Resolve(m, "/scratch/repo"), "setup/validation"); one != nil {
		t.Fatalf("a manifest without setup.validation_commands must resolve no setup/validation capability: %+v", one)
	}
}

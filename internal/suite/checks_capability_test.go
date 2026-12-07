package suite

// The declared check set as a capability (S24). Two properties are load-bearing
// and a change to either one reopens the hole T64 closes:
//
//   - the capability exists for every repository that declares at least one
//     check, with or without any other capability, so a checks-only repo can
//     never execute its commands ungranted;
//   - its fingerprint is a pure function of the resolved check set and not of
//     the machine: faust.lock is committed, so the same manifest must resolve to
//     the same fingerprint under two different repository roots (invariant 5),
//     while a change to any byte of the set must resolve to a different one
//     (fail-closed drift).

import (
	"strings"
	"testing"

	"github.com/Javi3Code/faust/internal/baseline"
	"github.com/Javi3Code/faust/internal/manifest"
)

const checksCapabilityManifest = `version: 1
name: demo
short: demo
purpose: Declared checks capability test repository.
path: "."
commands:
  test: go test ./...
  build:
    cmd: go build ./...
    cwd: sub
    timeout_s: 7
    env:
      B_VAR: b
verification:
  checks:
    - test -f marker
`

func parseChecksManifest(t *testing.T, body string) *manifest.Manifest {
	t.Helper()
	m, issues := manifest.Parse([]byte(body))
	if len(issues) > 0 {
		t.Fatalf("manifest issues: %v", issues)
	}
	if m == nil {
		t.Fatal("manifest did not decode")
	}
	return m
}

func findCapability(caps []Capability, id string) *Capability {
	for i := range caps {
		if caps[i].ID == id {
			return &caps[i]
		}
	}
	return nil
}

func TestDeclaredChecksResolveAsOneCapability(t *testing.T) {
	m := parseChecksManifest(t, checksCapabilityManifest)

	one := findCapability(Resolve(m, "/scratch/machine-a/repo"), baseline.CheckSetID)
	if one == nil {
		t.Fatalf("a repository declaring checks must resolve %s", baseline.CheckSetID)
	}
	if one.Type != "checks" || one.Name != "declared" {
		t.Fatalf("capability = %+v, want type checks name declared", one)
	}
	if !strings.HasPrefix(one.Fingerprint, "sha256:") || len(one.Fingerprint) != len("sha256:")+64 {
		t.Fatalf("fingerprint %q must be sha256:<64 hex>", one.Fingerprint)
	}

	// The document carries every field that decides what would execute.
	raw, ok := one.Doc["checks"].([]any)
	if !ok || len(raw) != 3 {
		t.Fatalf("doc.checks = %v, want the three declared checks", one.Doc["checks"])
	}
	build, _ := raw[1].(map[string]any)
	if build["name"] != "commands.build" || build["cmd"] != "go build ./..." || build["cwd"] != "sub" {
		t.Fatalf("commands.build document = %v", build)
	}
	if build["timeout_s"] != 7 {
		t.Fatalf("commands.build timeout_s = %v, want 7", build["timeout_s"])
	}
	env, _ := build["env"].(map[string]any)
	if env["B_VAR"] != "b" {
		t.Fatalf("commands.build env = %v, want the declared value", build["env"])
	}

	// Same manifest, different machine and path: same fingerprint, because the
	// document carries the declared cwd and never the resolved absolute path.
	two := findCapability(Resolve(m, "/scratch/machine-b/other-checkout"), baseline.CheckSetID)
	if two == nil {
		t.Fatalf("second resolution lost %s", baseline.CheckSetID)
	}
	if two.Fingerprint != one.Fingerprint {
		t.Fatalf("the fingerprint depends on the repository path: %s != %s", one.Fingerprint, two.Fingerprint)
	}
}

func TestDeclaredCheckDriftYieldsADifferentFingerprint(t *testing.T) {
	one := findCapability(Resolve(parseChecksManifest(t, checksCapabilityManifest), "/scratch/repo"), baseline.CheckSetID)
	if one == nil {
		t.Fatal("no check-set capability to compare")
	}

	// One byte of one check: one more space inside the test command.
	drifted := strings.Replace(checksCapabilityManifest, "go test ./...", "go test  ./...", 1)
	if drifted == checksCapabilityManifest {
		t.Fatal("the fixture no longer contains the check this test edits")
	}
	two := findCapability(Resolve(parseChecksManifest(t, drifted), "/scratch/repo"), baseline.CheckSetID)
	if two == nil {
		t.Fatal("no check-set capability after drift")
	}
	if two.Fingerprint == one.Fingerprint {
		t.Fatalf("one byte of a declared check left the fingerprint unchanged: %s", one.Fingerprint)
	}
}

func TestNoDeclaredChecksMeansNoCheckSetCapability(t *testing.T) {
	// Nothing declared means nothing to execute, so there is nothing to grant
	// and no row to review (S14: the short path stays one invocation).
	m := parseChecksManifest(t, "version: 1\nname: demo\nshort: demo\npurpose: No checks declared here.\npath: \".\"\n")
	if cap := findCapability(Resolve(m, "/scratch/repo"), baseline.CheckSetID); cap != nil {
		t.Fatalf("a repository with no declared checks resolved %+v", cap)
	}
}

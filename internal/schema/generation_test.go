package schema

// Tests for the additive contract-generation marker (S1.1/S1.4): the
// deterministic identifier of the contract generation `jai_faust schema --json`
// serves. The marker is computed by the binary, never hand-maintained:
// byte-identical across reruns of the same binary (invariant 5), well-formed
// as a sha256 digest, and purely additive — every existing member of the
// document keeps its name and the new member is present in the JSON.

import (
	"bytes"
	"encoding/json"
	"regexp"
	"testing"
)

var contractGenerationRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// TestContractGenerationDeterministic: two builds of the same binary serve
// the same identifier, and the whole document marshals byte-identically
// (invariant 5: schema is byte-identical on repeat).
func TestContractGenerationDeterministic(t *testing.T) {
	a := Build()
	b := Build()
	if a.ContractGeneration == "" {
		t.Fatal("contract_generation must be a computed, non-empty identifier")
	}
	if a.ContractGeneration != b.ContractGeneration {
		t.Fatalf("contract_generation not deterministic across builds: %q vs %q",
			a.ContractGeneration, b.ContractGeneration)
	}
	if !contractGenerationRe.MatchString(a.ContractGeneration) {
		t.Fatalf("contract_generation %q does not match sha256:<64 lowercase hex>",
			a.ContractGeneration)
	}
	ja, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	jb, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ja, jb) {
		t.Fatal("the schema document is not byte-identical across builds")
	}
}

// TestContractGenerationAdditiveAndShared: the exported ContractGeneration
// (read by the schema-skew hint on a manifest failure) is the very identifier
// the served document carries, and the additive member appears beside every
// existing one — no existing member renamed or removed.
func TestContractGenerationAdditiveAndShared(t *testing.T) {
	d := Build()
	if got := ContractGeneration(); got != d.ContractGeneration {
		t.Fatalf("ContractGeneration() = %q, served document carries %q",
			got, d.ContractGeneration)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"manifest_version", "commands", "global_flags", "exit_codes",
		"error_codes", "manifest_schema", "receipt_schema", "contract_generation",
	} {
		if _, ok := doc[key]; !ok {
			t.Fatalf("served document missing %q: %s", key, raw)
		}
	}
}

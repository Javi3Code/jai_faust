package main

// S28.1 pins for refusal `next[]` entries: a refusal that asks a human to
// grant a capability carries `by: "user"` with `command: null` and names the
// capability in `description` — never a runnable grant command, and never
// `jai_faust grant --all` (SPEC §3.2/§4.2). The narrow `jai_faust grant --allow <id>`
// line stays allowed in human text prose only.

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestUpUngrantedServiceRefusalNextCarriesNoCommand pins the ungranted-service
// refusal of `up` (internal/cli/runtime.go): through the public CLI the JSON
// refusal must ask the human with by:"user", command:null, and name the
// service in description. It must never hand the agent a runnable grant.
func TestUpUngrantedServiceRefusalNextCarriesNoCommand(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest) // one service: services/greeter
	env := runtimeEnv(t)                    // no grants at all

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 5 {
		t.Fatalf("up exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	if grantAllRe.MatchString(r.stdout) {
		t.Fatalf("refusal stdout names `jai_faust grant --all`: %q", r.stdout)
	}
	if strings.Contains(r.stdout, "jai_faust grant --allow") {
		t.Fatalf("refusal JSON carries a runnable grant command: %q", r.stdout)
	}
	var doc struct {
		Next []struct {
			By          string  `json:"by"`
			Command     *string `json:"command"`
			Description string  `json:"description"`
		} `json:"next"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, r.stdout)
	}
	if len(doc.Next) == 0 {
		t.Fatalf("refusal carries no next[] entry asking the human: %q", r.stdout)
	}
	named := false
	for _, e := range doc.Next {
		if e.By != "user" {
			t.Fatalf("next entry by = %q, want user (a grant is a human decision)", e.By)
		}
		if e.Command != nil {
			t.Fatalf("next entry carries runnable command %q; S28.1 forbids a refusal handing the agent a grant", *e.Command)
		}
		if strings.Contains(e.Description, "services/greeter") {
			named = true
		}
	}
	if !named {
		t.Fatalf("next[] does not name the ungranted capability in description: %v", doc.Next)
	}
}

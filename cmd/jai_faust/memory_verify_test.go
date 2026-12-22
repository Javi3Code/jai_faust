package main

// memory_verify_test.go — the four memory behaviors the independent
// verification of cb0afda (E2 memory command) confirmed by probe but that the
// committed suite did not pin:
//
//  1. an EXPIRED grant (grant --allow memory/file --expires-in 1s + sleep)
//     refuses every verb with exit 5 and error.code grant_expired — the
//     expiry is a static check at consumption time, no daemon, no reaper;
//  2. the grant/gate fingerprint equality: the fingerprint in the ungranted
//     put's error.details.fingerprint is exactly the fingerprint written into
//     grants.yml by `grant --allow memory/file` (S27.3: the refusal names the
//     capability, the hash travels only in details, and the grant the machine
//     writes is that hash);
//  3. atomic fail-closed: with the store dir chmod 555 the put exits 4 and
//     the previous record's bytes are unchanged (the original is never
//     touched in place);
//  4. ttl advisory: `memory: {backend: file, ttl_seconds: 3600}` — the put
//     stores the advisory and `get --json` serves ttl_seconds 3600 in data.
//
// Hermetic: every test gets its own HOME, config dir and state dir via
// runtimeEnv, so the real machine state is never touched. Nothing is spawned.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// memoryVerifyEnvelope parses the faust/v1 stdout envelope of a refusal.
func memoryVerifyEnvelope(t *testing.T, r runResult) map[string]any {
	t.Helper()
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	return env
}

// ---- 1. expired grant: every verb exits 5 grant_expired ---------------------

func TestMemoryVerifyExpiredGrantExit5(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)

	// The owner grants with a one-second expiry, then the clock passes it.
	g := runIn(t, bin, repo, env, "grant", "--allow", "memory/file", "--expires-in", "1s", "--json")
	if g.exit != 0 {
		t.Fatalf("grant --allow memory/file --expires-in 1s exit = %d, want 0 (stdout: %q stderr: %q)", g.exit, g.stdout, g.stderr)
	}
	time.Sleep(1500 * time.Millisecond)

	for _, verb := range [][]string{
		{"memory", "put", "k", "v", "--json"},
		{"memory", "get", "k", "--json"},
		{"memory", "list", "--json"},
	} {
		r := runIn(t, bin, repo, env, verb...)
		if r.exit != 5 {
			t.Fatalf("%v with an expired grant exit = %d, want 5 (stdout: %q stderr: %q)", verb, r.exit, r.stdout, r.stderr)
		}
		envDoc := memoryVerifyEnvelope(t, r)
		errObj, _ := envDoc["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "grant_expired" {
			t.Fatalf("%v: error.code wrong, want grant_expired: %v", verb, envDoc["error"])
		}
		if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 5 {
			t.Fatalf("%v: meta.exit_code must mirror 5: %v", verb, envDoc["meta"])
		}
	}
	// The refusal happens before any storage I/O: no record was created.
	if _, err := os.Stat(filepath.Join(stateDirOf(env), "memory")); !os.IsNotExist(err) {
		t.Fatalf("expired-grant run created the memory store: %v", err)
	}
}

// ---- 2. grant/gate fingerprint equality --------------------------------------

func TestMemoryVerifyGrantFingerprintMatchesRefusal(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)
	// No grant: the ungranted put refuses with the capability fingerprint in
	// error.details.fingerprint (S27.3: never in the message).
	r := runIn(t, bin, repo, env, "memory", "put", "k", "v", "--json")
	if r.exit != 5 {
		t.Fatalf("ungranted put exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	envDoc := memoryVerifyEnvelope(t, r)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	msg, _ := errObj["message"].(string)
	if msg == "" || strings.Contains(msg, "sha256:") {
		t.Fatalf("the refusal message must name the capability, never the fingerprint: %q", msg)
	}
	details, _ := errObj["details"].(map[string]any)
	fp, _ := details["fingerprint"].(string)
	if !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(fp) {
		t.Fatalf("error.details.fingerprint = %q, want sha256:<64 lowercase hex>", fp)
	}

	// The owner grants: the fingerprint written into grants.yml is the very
	// one the refusal named in details.
	if g := runIn(t, bin, repo, env, "grant", "--allow", "memory/file", "--json"); g.exit != 0 {
		t.Fatalf("grant --allow memory/file exit = %d (stdout: %q)", g.exit, g.stdout)
	}
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	raw, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatalf("read grants.yml: %v", err)
	}
	var grantsDoc struct {
		Version int `yaml:"version"`
		Grants  map[string]struct {
			CapabilityType string `yaml:"capability_type"`
			CapabilityName string `yaml:"capability_name"`
		} `yaml:"grants"`
	}
	if err := yamlUnmarshal(raw, &grantsDoc); err != nil {
		t.Fatalf("parse grants.yml: %v", err)
	}
	if len(grantsDoc.Grants) != 1 {
		t.Fatalf("grants.yml must hold exactly the one granted capability, got %d entries", len(grantsDoc.Grants))
	}
	entry, ok := grantsDoc.Grants[fp]
	if !ok {
		t.Fatalf("the granted fingerprint %v is not the one the refusal named in details: %v", fp, grantsDoc.Grants)
	}
	if entry.CapabilityType != "memory" || entry.CapabilityName != "file" {
		t.Fatalf("the granted capability is not memory/file: %+v", entry)
	}
}

// ---- 3. atomic fail-closed: read-only store dir, exit 4, bytes intact --------

func TestMemoryVerifyAtomicFailClosedReadOnlyStore(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)
	memoryGrant(t, bin, repo, env, "memory/file")

	r1 := runIn(t, bin, repo, env, "memory", "put", "k", "v1", "--json")
	if r1.exit != 0 {
		t.Fatalf("first put exit = %d, want 0 (stdout: %q)", r1.exit, r1.stdout)
	}
	recPath := memoryRecordPath(t, r1)
	before, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatal(err)
	}

	// Inject the failure: the store dir is read-only (r-x), so the atomic
	// writer cannot stage its temp file next to the record. The original must
	// never be touched in place.
	root := filepath.Dir(recPath)
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(root, 0o700)

	r2 := runIn(t, bin, repo, env, "memory", "put", "k", "v2", "--json")
	if r2.exit != 4 {
		t.Fatalf("put with a read-only store dir exit = %d, want 4 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}

	after, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatalf("the previous record must survive a failed write: %v", err)
	}
	if string(before) != string(after) {
		t.Fatalf("failed write must leave the previous record byte-identical:\n%s\n---\n%s", before, after)
	}
}

// ---- 4. ttl advisory: get --json serves the declared ttl_seconds ------------

func TestMemoryVerifyTTLAdvisoryServedInGetJSON(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory: {backend: file, ttl_seconds: 3600}\n"))
	env := runtimeEnv(t)
	memoryGrant(t, bin, repo, env, "memory/file")

	if r := runIn(t, bin, repo, env, "memory", "put", "k", "v", "--json"); r.exit != 0 {
		t.Fatalf("put exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	r := runIn(t, bin, repo, env, "memory", "get", "k", "--json")
	if r.exit != 0 {
		t.Fatalf("get exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["ttl_seconds"].(float64) != 3600 {
		t.Fatalf("get --json must serve the advisory ttl_seconds 3600 in data: %v", data)
	}
}

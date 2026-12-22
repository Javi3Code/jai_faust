package main

// memory command tests (E2 of odd/tasks/faust-execution-halves.md, S1+S3):
// `jai_faust memory put|get|list` — the first EXECUTION half of the declared
// memory surface, under the machine-grant trust model.
//
// The rules pinned here:
//   - the declared `memory` surface is read from the validated manifest; no
//     surface → exit 2 (config: no memory backend declared);
//   - backend `none` → documented no-op: exit 0, no I/O, for all three verbs;
//   - ANY other unimplemented backend string → exit 2 (a config error, never
//     a silent success); v1 ships the `file` backend only (S3);
//   - grant gate: the capability `memory/<backend>` is checked through the
//     existing grant machinery before any storage I/O; no matching grant →
//     exit 5 and NO file created;
//   - `put <key> <value>` writes one record per key through the file backend
//     (atomic temp+validate+rename); --dry-run performs no write; the same
//     put twice leaves byte-identical state and exits 0 the second time;
//   - `get <key>`/`list` --dry-run serve the would_read envelope (the key,
//     or "list"), need no grant and perform no read and no write;
//   - `get <key>` reads a record; --json serves the faust/v1 envelope; a
//     missing key is exit 3;
//   - `list` serves keys + count; an empty store is exit 0 with an empty
//     list, never null;
//   - ttl_seconds is advisory data stored with the record, never a reaper;
//   - exit codes only 0/1/2/3/4/5; --json on every read verb; non-interactive.
//
// Hermetic: every test gets its own HOME, config dir and state dir, so the
// real machine state is never touched. Nothing is spawned: the file backend
// is plain filesystem I/O.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// memoryManifest builds a minimal valid manifest declaring the memory surface
// with the given YAML body (the members under `memory:`).
func memoryManifest(t *testing.T, memoryBody string) string {
	t.Helper()
	return fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust memory tests.
path: "."
%s
`, memoryBody)
}

// memoryGrant grants the memory/<backend> capability through the grant CLI —
// the owner's act, the same path a human takes. It fails the test when the
// grant cannot be written, so a happy-path test never runs ungranted by
// accident.
func memoryGrant(t *testing.T, bin, repo string, env []string, capID string) {
	t.Helper()
	r := runIn(t, bin, repo, env, "grant", "--allow", capID, "--json")
	if r.exit != 0 {
		t.Fatalf("grant --allow %s exit = %d, want 0 (stdout: %q stderr: %q)", capID, r.exit, r.stdout, r.stderr)
	}
}

// memoryRecordPath is the record file the put envelope reports.
func memoryRecordPath(t *testing.T, r runResult) string {
	t.Helper()
	data := envelopeData(t, r)
	p, _ := data["path"].(string)
	if p == "" {
		t.Fatalf("data.path missing from put envelope: %v", data)
	}
	return p
}

// ---- no declared surface: exit 2, config error --------------------------------

func TestMemoryNoSurfaceExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, ``))
	env := runtimeEnv(t)

	for _, verb := range [][]string{
		{"memory", "put", "k", "v", "--json"},
		{"memory", "get", "k", "--json"},
		{"memory", "list", "--json"},
	} {
		r := runIn(t, bin, repo, env, verb...)
		if r.exit != 2 {
			t.Fatalf("%v exit = %d, want 2 (stdout: %q stderr: %q)", verb, r.exit, r.stdout, r.stderr)
		}
		var envDoc map[string]any
		if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
			t.Fatalf("%v: stdout not JSON: %v", verb, err)
		}
		errObj, _ := envDoc["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "config_invalid" {
			t.Fatalf("%v: error.code wrong: %v", verb, envDoc["error"])
		}
		msg, _ := errObj["message"].(string)
		if !strings.Contains(msg, "no memory backend declared") {
			t.Fatalf("%v: message must name the missing surface: %q", verb, msg)
		}
		if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 2 {
			t.Fatalf("%v: meta.exit_code must mirror 2: %v", verb, envDoc["meta"])
		}
	}
	// No I/O: the state dir was never created.
	if _, err := os.Stat(stateDirOf(env)); !os.IsNotExist(err) {
		t.Fatalf("no-surface run created state: %v", err)
	}
}

// ---- backend none: documented no-op, exit 0, no I/O ---------------------------

func TestMemoryNoneBackendNoopExit0(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: none\n"))
	env := runtimeEnv(t)

	for _, verb := range []string{"put", "get", "list"} {
		args := []string{"memory", verb, "--json"}
		if verb == "put" {
			args = []string{"memory", "put", "k", "v", "--json"}
		}
		if verb == "get" {
			args = []string{"memory", "get", "k", "--json"}
		}
		r := runIn(t, bin, repo, env, args...)
		if r.exit != 0 {
			t.Fatalf("backend none %s exit = %d, want 0 (stdout: %q stderr: %q)", verb, r.exit, r.stdout, r.stderr)
		}
		data := envelopeData(t, r)
		if data["backend"] != "none" {
			t.Fatalf("backend none %s: data.backend = %v, want none", verb, data["backend"])
		}
		if data["action"] != "noop" {
			t.Fatalf("backend none %s: data.action = %v, want noop", verb, data["action"])
		}
	}
	// No I/O of any kind: the state dir was never created.
	if _, err := os.Stat(stateDirOf(env)); !os.IsNotExist(err) {
		t.Fatalf("backend none must perform no I/O, but state exists: %v", err)
	}
}

// ---- unimplemented backend: exit 2, never a silent success --------------------

func TestMemoryUnimplementedBackendExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: engram\n"))
	env := runtimeEnv(t)

	for _, verb := range [][]string{
		{"memory", "put", "k", "v", "--json"},
		{"memory", "get", "k", "--json"},
		{"memory", "list", "--json"},
	} {
		r := runIn(t, bin, repo, env, verb...)
		if r.exit != 2 {
			t.Fatalf("%v exit = %d, want 2 (stdout: %q stderr: %q)", verb, r.exit, r.stdout, r.stderr)
		}
		var envDoc map[string]any
		if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
			t.Fatalf("%v: stdout not JSON: %v", verb, err)
		}
		errObj, _ := envDoc["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "config_invalid" {
			t.Fatalf("%v: error.code wrong: %v", verb, envDoc["error"])
		}
		msg, _ := errObj["message"].(string)
		if !strings.Contains(msg, "engram") || !strings.Contains(strings.ToLower(msg), "unimplemented") {
			t.Fatalf("%v: message must name the unimplemented backend: %q", verb, msg)
		}
	}
	// No I/O: the refusal happens before any storage access.
	if _, err := os.Stat(stateDirOf(env)); !os.IsNotExist(err) {
		t.Fatalf("unimplemented-backend run created state: %v", err)
	}
}

// ---- grant gate: no grant → exit 5, no file created ---------------------------

func TestMemoryNoGrantExit5NoFileCreated(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)
	// No grant: the memory/file capability is not granted.

	for _, verb := range [][]string{
		{"memory", "put", "k", "v", "--json"},
		{"memory", "get", "k", "--json"},
		{"memory", "list", "--json"},
	} {
		r := runIn(t, bin, repo, env, verb...)
		if r.exit != 5 {
			t.Fatalf("%v exit = %d, want 5 (stdout: %q stderr: %q)", verb, r.exit, r.stdout, r.stderr)
		}
		var envDoc map[string]any
		if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
			t.Fatalf("%v: stdout not JSON: %v", verb, err)
		}
		errObj, _ := envDoc["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "capability_not_granted" {
			t.Fatalf("%v: error.code wrong: %v", verb, envDoc["error"])
		}
		if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 5 {
			t.Fatalf("%v: meta.exit_code must mirror 5: %v", verb, envDoc["meta"])
		}
		// S28.1: next carries an ask-the-human entry with NO runnable command.
		next, _ := envDoc["next"].([]any)
		if len(next) == 0 {
			t.Fatalf("%v: next must carry the ask-the-human entry: %v", verb, envDoc["next"])
		}
		for _, n := range next {
			row, _ := n.(map[string]any)
			if row["command"] != nil {
				t.Fatalf("%v: a refusal must not hand a runnable grant command in next: %v", verb, row)
			}
		}
	}
	// NO I/O of any kind: not even the store root was created.
	if _, err := os.Stat(filepath.Join(stateDirOf(env), "memory")); !os.IsNotExist(err) {
		t.Fatalf("ungranted run created the memory store: %v", err)
	}
}

// ---- happy paths: put / get / list with --json envelope shapes ---------------

func TestMemoryPutGetListHappyPath(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n  ttl_seconds: 3600\n"))
	env := runtimeEnv(t)
	memoryGrant(t, bin, repo, env, "memory/file")

	// put: written, changed true, the record path reported.
	r := runIn(t, bin, repo, env, "memory", "put", "greeting", "hello", "--json")
	if r.exit != 0 {
		t.Fatalf("put exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["key"] != "greeting" || data["backend"] != "file" {
		t.Fatalf("put data wrong: %v", data)
	}
	if data["action"] != "written" || data["changed"] != true {
		t.Fatalf("put action/changed wrong: %v", data)
	}
	recPath := memoryRecordPath(t, r)
	raw, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatalf("record file not written at %s: %v", recPath, err)
	}
	var rec map[string]any
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("record is not JSON: %v", err)
	}
	if rec["key"] != "greeting" || rec["value"] != "hello" {
		t.Fatalf("record content wrong: %v", rec)
	}
	// ttl_seconds is advisory data stored with the record.
	if rec["ttl_seconds"].(float64) != 3600 {
		t.Fatalf("record must carry the declared ttl_seconds: %v", rec)
	}

	// get: the faust/v1 envelope carries key, value, backend and ttl_seconds.
	r = runIn(t, bin, repo, env, "memory", "get", "greeting", "--json")
	if r.exit != 0 {
		t.Fatalf("get exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data = envelopeData(t, r)
	if data["key"] != "greeting" || data["value"] != "hello" || data["backend"] != "file" {
		t.Fatalf("get data wrong: %v", data)
	}
	if data["ttl_seconds"].(float64) != 3600 {
		t.Fatalf("get must serve the advisory ttl_seconds: %v", data)
	}

	// list: keys + count.
	r = runIn(t, bin, repo, env, "memory", "list", "--json")
	if r.exit != 0 {
		t.Fatalf("list exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data = envelopeData(t, r)
	keys, _ := data["keys"].([]any)
	if len(keys) != 1 || keys[0] != "greeting" {
		t.Fatalf("list keys wrong: %v", data["keys"])
	}
	if data["count"].(float64) != 1 || data["backend"] != "file" {
		t.Fatalf("list data wrong: %v", data)
	}

	// A second key sorts deterministically.
	if r := runIn(t, bin, repo, env, "memory", "put", "alpha", "one", "--json"); r.exit != 0 {
		t.Fatalf("second put exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	r = runIn(t, bin, repo, env, "memory", "list", "--json")
	data = envelopeData(t, r)
	keys, _ = data["keys"].([]any)
	if len(keys) != 2 || keys[0] != "alpha" || keys[1] != "greeting" {
		t.Fatalf("list must be sorted by key: %v", data["keys"])
	}
	if data["count"].(float64) != 2 {
		t.Fatalf("list count wrong: %v", data)
	}
}

// ---- declared endpoint: the store root is the endpoint ------------------------

func TestMemoryEndpointRoot(t *testing.T) {
	bin := faustBin(t)
	store := t.TempDir()
	repo := fixtureRepo(t, memoryManifest(t, fmt.Sprintf("memory:\n  backend: file\n  endpoint: %s\n", store)))
	env := runtimeEnv(t)
	memoryGrant(t, bin, repo, env, "memory/file")

	r := runIn(t, bin, repo, env, "memory", "put", "k", "v", "--json")
	if r.exit != 0 {
		t.Fatalf("put exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	recPath := memoryRecordPath(t, r)
	if dir := filepath.Dir(recPath); dir != store {
		t.Fatalf("record must live under the declared endpoint %s, got %s", store, dir)
	}
	// The state-dir fallback was not used.
	if _, err := os.Stat(filepath.Join(stateDirOf(env), "memory")); !os.IsNotExist(err) {
		t.Fatalf("declared endpoint must not also write the state-dir store: %v", err)
	}
	// get reads back through the endpoint.
	r = runIn(t, bin, repo, env, "memory", "get", "k", "--json")
	if r.exit != 0 {
		t.Fatalf("get exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	if data := envelopeData(t, r); data["value"] != "v" {
		t.Fatalf("get through endpoint wrong: %v", data)
	}
}

// ---- put --dry-run: performs no write, needs no grant ------------------------

func TestMemoryPutDryRunWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)
	// No grant: --dry-run needs no grant (the launch/up precedent) and still
	// performs no write.
	r := runIn(t, bin, repo, env, "memory", "put", "k", "v", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run put exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["action"] != "would_write" || data["changed"] != false || data["dry_run"] != true {
		t.Fatalf("dry-run data wrong: %v", data)
	}
	if _, err := os.Stat(filepath.Join(stateDirOf(env), "memory")); !os.IsNotExist(err) {
		t.Fatalf("dry-run must write nothing: %v", err)
	}
}

// ---- get/list --dry-run: would_read, needs no grant, writes nothing --------

func TestMemoryGetListDryRunWouldRead(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)
	// No grant: --dry-run needs no grant (the launch/up/put precedent).

	r := runIn(t, bin, repo, env, "memory", "get", "k", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run get exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["action"] != "would_read" || data["key"] != "k" || data["backend"] != "file" || data["dry_run"] != true {
		t.Fatalf("dry-run get data wrong: %v", data)
	}

	r = runIn(t, bin, repo, env, "memory", "list", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run list exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data = envelopeData(t, r)
	if data["action"] != "would_read" || data["key"] != "list" || data["backend"] != "file" || data["dry_run"] != true {
		t.Fatalf("dry-run list data wrong: %v", data)
	}
	// No I/O of any kind: neither the store nor the state dir was created.
	if _, err := os.Stat(filepath.Join(stateDirOf(env), "memory")); !os.IsNotExist(err) {
		t.Fatalf("dry-run must write nothing: %v", err)
	}
}

// ---- put idempotency: same put twice, byte-identical state -------------------

func TestMemoryPutIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)
	memoryGrant(t, bin, repo, env, "memory/file")

	r1 := runIn(t, bin, repo, env, "memory", "put", "k", "v", "--json")
	if r1.exit != 0 {
		t.Fatalf("first put exit = %d, want 0 (stdout: %q)", r1.exit, r1.stdout)
	}
	recPath := memoryRecordPath(t, r1)
	before, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatal(err)
	}

	r2 := runIn(t, bin, repo, env, "memory", "put", "k", "v", "--json")
	if r2.exit != 0 {
		t.Fatalf("second put exit = %d, want 0 (stdout: %q)", r2.exit, r2.stdout)
	}
	data := envelopeData(t, r2)
	if data["action"] != "unchanged" || data["changed"] != false {
		t.Fatalf("second identical put must be a no-op: %v", data)
	}
	after, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("state must be byte-identical after an identical put:\n%s\n---\n%s", before, after)
	}
}

// ---- get missing key: exit 3 --------------------------------------------------

func TestMemoryGetMissingKeyExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)
	memoryGrant(t, bin, repo, env, "memory/file")

	r := runIn(t, bin, repo, env, "memory", "get", "nope", "--json")
	if r.exit != 3 {
		t.Fatalf("get missing key exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatalf("stdout not JSON: %v", err)
	}
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
}

// ---- list empty: exit 0, empty list, never null ------------------------------

func TestMemoryListEmpty(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)
	memoryGrant(t, bin, repo, env, "memory/file")

	r := runIn(t, bin, repo, env, "memory", "list", "--json")
	if r.exit != 0 {
		t.Fatalf("list on empty store exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	keys, ok := data["keys"].([]any)
	if !ok {
		t.Fatalf("data.keys must be an empty array, never null: %v", data["keys"])
	}
	if len(keys) != 0 {
		t.Fatalf("data.keys must be empty: %v", keys)
	}
	if data["count"].(float64) != 0 {
		t.Fatalf("data.count must be 0: %v", data)
	}
}

// ---- atomic-write failure: the previous record stays intact ------------------

func TestMemoryAtomicWriteFailureKeepsPreviousRecord(t *testing.T) {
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

	// Inject the failure: make the store root read-only so the atomic writer
	// cannot stage its temp file (invariant 3: the original is never touched
	// in place).
	root := filepath.Dir(recPath)
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(root, 0o700)

	r2 := runIn(t, bin, repo, env, "memory", "put", "k", "v2", "--json")
	if r2.exit != 4 {
		t.Fatalf("put under a failed atomic write exit = %d, want 4 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}

	after, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatalf("the previous record must survive a failed write: %v", err)
	}
	if string(before) != string(after) {
		t.Fatalf("failed write must leave the previous record byte-identical:\n%s\n---\n%s", before, after)
	}
	// No temp-file litter: the store holds exactly the one record.
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("store must hold exactly one record, got %v", names)
	}
}

// ---- usage: missing/unknown verb and wrong arity are exit 1 ------------------

func TestMemoryUsage(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)

	for _, verb := range [][]string{
		{"memory", "--json"},
		{"memory", "frobnicate", "--json"},
		{"memory", "put", "only-one-arg", "--json"},
		{"memory", "put", "a", "b", "c", "--json"},
		{"memory", "get", "--json"},
		{"memory", "list", "extra", "--json"},
	} {
		r := runIn(t, bin, repo, env, verb...)
		if r.exit != 1 {
			t.Fatalf("%v exit = %d, want 1 (stdout: %q stderr: %q)", verb, r.exit, r.stdout, r.stderr)
		}
	}
}

// ---- text mode smoke: get prints the value -----------------------------------

func TestMemoryGetTextMode(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)
	memoryGrant(t, bin, repo, env, "memory/file")

	if r := runIn(t, bin, repo, env, "memory", "put", "k", "the-value", "--json"); r.exit != 0 {
		t.Fatalf("put exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	r := runIn(t, bin, repo, env, "memory", "get", "k")
	if r.exit != 0 {
		t.Fatalf("text get exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if strings.TrimSpace(r.stdout) != "the-value" {
		t.Fatalf("text get must print the value, got %q", r.stdout)
	}
}

// ---- the command is served: schema tree and help text ------------------------

func TestMemoryServedInSchemaAndHelp(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema exit = %d, want 0", r.exit)
	}
	data := envelopeData(t, r)
	commands, _ := data["commands"].([]any)
	seen := map[string]string{}
	for _, c := range commands {
		row, _ := c.(map[string]any)
		name, _ := row["name"].(string)
		class, _ := row["class"].(string)
		seen[name] = class
	}
	for name, wantClass := range map[string]string{
		"memory put":  "write",
		"memory get":  "read",
		"memory list": "read",
	} {
		if got, ok := seen[name]; !ok {
			t.Fatalf("command %q missing from the served command tree", name)
		} else if got != wantClass {
			t.Fatalf("command %q class = %q, want %q", name, got, wantClass)
		}
	}

	h := runIn(t, bin, repo, env, "--help")
	if h.exit != 0 {
		t.Fatalf("help exit = %d", h.exit)
	}
	if !strings.Contains(h.stdout, "memory put|get|list") {
		t.Fatalf("help must document the memory command: %q", h.stdout)
	}
}

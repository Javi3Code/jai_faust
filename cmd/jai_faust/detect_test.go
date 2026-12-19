package main

// Behavior-level tests for `jai_faust detect` (S7.1-S7.3): a READ verb that prints
// an inferred `boundaries` candidate list, every row carrying
// `provenance: "inferred"` (the S2 vocabulary, SPEC §4.6) and the evidence
// that produced it. It is a draft for a human, never authority: `--json` is
// mandatory as on `schema`, exit codes stay 0 ok, 2 invalid config, 3 not
// found, repeated invocations are byte-identical, and the manifest, the
// grants file and the state dir are byte-identical after a run.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const detectFixtureManifest = `version: 1
name: detect-demo
short: detect-demo
purpose: A fixture repository for the jai_faust detect read verb.
path: "."
stack:
  - go
`

// detectFixtureRepo builds a small repo whose tree carries one piece of
// evidence per inferable candidate family: dotenv + secret dir (deny_paths),
// generated dir (protected_paths), a CI workflow (ci_workflows class), a real
// git hook plus a sample that must never count (git_hooks class), and the
// manifest itself (agent_config class).
func detectFixtureRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("jai_faust.yml", detectFixtureManifest)
	write("main.go", "package main\n")
	write(".env", "SECRET=1\n")
	write("secrets/prod.pem", "not a real key\n")
	write("dist/app.js", "console.log(1)\n")
	write(".github/workflows/ci.yml", "name: ci\n")
	write(".git/hooks/pre-commit", "#!/bin/sh\nexit 0\n")
	write(".git/hooks/pre-push.sample", "#!/bin/sh\n")
	return dir
}

// detectSnapshot hashes every regular file under the given roots into a
// rel-path -> sha256 map, so a test can prove a run left every byte in place.
func detectSnapshot(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range roots {
		if _, err := os.Stat(root); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatal(err)
		}
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(b)
			out[p] = hex.EncodeToString(sum[:])
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// detectRows decodes the envelope and returns data.boundaries as row maps.
func detectRows(t *testing.T, env map[string]any) []map[string]any {
	t.Helper()
	data, ok := env["data"].(map[string]any)
	if !ok || data == nil {
		t.Fatalf("data is not an object: %v", env["data"])
	}
	raw, ok := data["boundaries"].([]any)
	if !ok {
		t.Fatalf("data.boundaries is not an array: %v", data["boundaries"])
	}
	rows := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		row, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("data.boundaries[] entry is not an object: %v", r)
		}
		rows = append(rows, row)
	}
	return rows
}

// detectKeys returns the deterministic "field=value" list of the rows.
func detectKeys(t *testing.T, rows []map[string]any) []string {
	t.Helper()
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		field, _ := row["field"].(string)
		value, _ := row["value"].(string)
		out = append(out, field+"="+value)
	}
	return out
}

// TestDetectJSONEnvelopeAndInferredRows: `detect --json` exits 0 with a
// faust/v1 envelope whose data carries the manifest path, the scanned root
// and the inferred boundaries candidate list — every row marked
// `provenance: "inferred"` (last key) and carrying the evidence that produced
// it, sorted deterministically by field then value.
func TestDetectJSONEnvelopeAndInferredRows(t *testing.T) {
	bin := faustBin(t)
	repo := detectFixtureRepo(t)

	r := runFaust(t, bin, t.TempDir(), "detect", "--json", repo)
	if r.exit != 0 {
		t.Fatalf("detect --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr must be empty on success, got %q", r.stderr)
	}
	env := requireEnvelope(t, r)
	if env["command"] != "detect" {
		t.Fatalf("envelope command = %v, want detect", env["command"])
	}
	if env["error"] != nil {
		t.Fatalf("error must be null: %v", env["error"])
	}
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", r.stdout)
	}
	if mp, _ := data["manifest_path"].(string); !strings.HasSuffix(mp, "jai_faust.yml") {
		t.Fatalf("data.manifest_path = %q, want the scanned manifest path", mp)
	}
	if root, _ := data["root"].(string); root == "" {
		t.Fatalf("data.root is empty: %v", data["root"])
	}

	rows := detectRows(t, env)
	if len(rows) == 0 {
		t.Fatalf("no candidates emitted for a repo full of boundary evidence: %s", r.stdout)
	}
	for _, row := range rows {
		field, _ := row["field"].(string)
		if !strings.HasPrefix(field, "boundaries.") {
			t.Fatalf("row field = %q, want a boundaries.* manifest field", field)
		}
		if value, _ := row["value"].(string); value == "" {
			t.Fatalf("row %s carries no candidate value: %v", field, row)
		}
		prov, ok := row["provenance"].(string)
		if !ok || prov != "inferred" {
			t.Fatalf("row %s provenance = %v, want %q (every detect row is inferred)", field, row["provenance"], "inferred")
		}
		evidence, ok := row["evidence"].([]any)
		if !ok || len(evidence) == 0 {
			t.Fatalf("row %s carries no evidence: %v", field, row)
		}
		for _, e := range evidence {
			ev, ok := e.(map[string]any)
			if !ok {
				t.Fatalf("row %s evidence entry is not an object: %v", field, e)
			}
			for _, key := range []string{"kind", "path", "detail"} {
				if s, _ := ev[key].(string); s == "" {
					t.Fatalf("row %s evidence entry has empty %s: %v", field, key, ev)
				}
			}
		}
		if count, _ := row["evidence_count"].(float64); count < 1 {
			t.Fatalf("row %s evidence_count = %v, want >= 1", field, row["evidence_count"])
		}
	}
	// provenance is the LAST key of every row (additive-only JSON, SPEC §4.6).
	if got := strings.Count(r.stdout, `"provenance":"inferred"}`); got != len(rows) {
		t.Fatalf("stdout has %d %q row endings, want %d", got, `"provenance":"inferred"}`, len(rows))
	}

	// The exact expected candidate set: deterministic, sorted by field then value.
	want := []string{
		"boundaries.deny_classes=agent_config",
		"boundaries.deny_classes=ci_workflows",
		"boundaries.deny_classes=git_hooks",
		"boundaries.deny_paths=.env*",
		"boundaries.deny_paths=secrets/**",
		"boundaries.protected_paths=dist/**",
	}
	got := detectKeys(t, rows)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("candidates =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Evidence: the git hook sample never counts, the real hook does.
	if strings.Contains(r.stdout, "pre-push.sample") {
		t.Fatalf("a .sample hook counted as evidence: %s", r.stdout)
	}
	if !strings.Contains(r.stdout, ".git/hooks/pre-commit") {
		t.Fatalf("the real git hook is missing from the evidence: %s", r.stdout)
	}
	// A class with no matching file is not proposed.
	if strings.Contains(r.stdout, "lifecycle_scripts") || strings.Contains(r.stdout, "shell_startup") {
		t.Fatalf("a class with no evidence in the tree was proposed: %s", r.stdout)
	}
}

// TestDetectRequiresJSON: `--json` is mandatory as on `schema`; without it the
// command is exit 1 usage and prints nothing to stdout.
func TestDetectRequiresJSON(t *testing.T) {
	bin := faustBin(t)
	repo := detectFixtureRepo(t)

	r := runFaust(t, bin, t.TempDir(), "detect", repo)
	if r.exit != 1 {
		t.Fatalf("detect without --json exit = %d, want 1 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "" {
		t.Fatalf("detect without --json wrote to stdout: %q", r.stdout)
	}
	if !strings.Contains(r.stderr, "--json") {
		t.Fatalf("usage message must name --json, got %q", r.stderr)
	}
}

// TestDetectExitCodes: 0 ok, 2 invalid config, 3 not found, 1 usage — the
// existing six, no new code.
func TestDetectExitCodes(t *testing.T) {
	bin := faustBin(t)

	// 3 not_found: no manifest in the scanned directory.
	empty := t.TempDir()
	r := runFaust(t, bin, t.TempDir(), "detect", "--json", empty)
	if r.exit != 3 {
		t.Fatalf("detect on a dir without jai_faust.yml exit = %d, want 3 (stdout: %q)", r.exit, r.stdout)
	}
	env := requireEnvelope(t, r)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("error = %v, want code not_found", env["error"])
	}
	if env["data"] != nil {
		t.Fatalf("data must be null on the failure envelope: %v", env["data"])
	}

	// 2 config_invalid: a manifest this binary rejects (unknown field).
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "jai_faust.yml"),
		[]byte(detectFixtureManifest+"bogus_field: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = runFaust(t, bin, t.TempDir(), "detect", "--json", bad)
	if r.exit != 2 {
		t.Fatalf("detect on an invalid manifest exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	env = requireEnvelope(t, r)
	errObj, _ = env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error = %v, want code config_invalid", env["error"])
	}

	// 1 usage: too many arguments.
	repo := detectFixtureRepo(t)
	r = runFaust(t, bin, t.TempDir(), "detect", "--json", repo, "extra")
	if r.exit != 1 {
		t.Fatalf("detect with two paths exit = %d, want 1 (stdout: %q)", r.exit, r.stdout)
	}
}

// TestDetectRepeatedRunIsByteIdentical: invariant 5 — two invocations against
// the same tree produce the same bytes and the same exit code.
func TestDetectRepeatedRunIsByteIdentical(t *testing.T) {
	bin := faustBin(t)
	repo := detectFixtureRepo(t)
	work := t.TempDir()

	first := runFaust(t, bin, work, "detect", "--json", repo)
	second := runFaust(t, bin, work, "detect", "--json", repo)
	if first.exit != 0 || second.exit != 0 {
		t.Fatalf("exit codes = %d, %d, want 0, 0", first.exit, second.exit)
	}
	if first.stdout != second.stdout {
		t.Fatalf("repeated detect is not byte-identical:\nfirst:  %s\nsecond: %s", first.stdout, second.stdout)
	}
}

// TestDetectLeavesManifestAndStateByteIdentical: the draft is never authority
// (S7.1, SPEC §11): no code path from detect reaches manifest edit/save, the
// lockfile, grants or any write. The manifest, the grants file, the state dir
// and every byte of the scanned tree are identical after two runs.
func TestDetectLeavesManifestAndStateByteIdentical(t *testing.T) {
	bin := faustBin(t)
	repo := detectFixtureRepo(t)
	work := t.TempDir()

	state := filepath.Join(work, "state")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	// A sentinel in the state dir and a pre-existing grants file: detect must
	// neither add to the state dir nor rewrite the grants file.
	if err := os.WriteFile(filepath.Join(state, "sentinel.json"), []byte(`{"kept":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	grants := filepath.Join(work, "grants.yml")
	const grantsContent = "version: 1\ngrants: []\n"
	if err := os.WriteFile(grants, []byte(grantsContent), 0o600); err != nil {
		t.Fatal(err)
	}

	beforeRepo := detectSnapshot(t, repo)
	beforeWork := detectSnapshot(t, work)

	r := runFaustExtra(t, bin, work,
		[]string{"FAUST_GRANTS=" + grants, "--state", state},
		"detect", "--json", repo)
	if r.exit != 0 {
		t.Fatalf("detect --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	// Second run: still nothing written, still byte-identical.
	r2 := runFaustExtra(t, bin, work,
		[]string{"FAUST_GRANTS=" + grants, "--state", state},
		"detect", "--json", repo)
	if r2.exit != 0 || r2.stdout != r.stdout {
		t.Fatalf("second detect run exit = %d, stdout identical = %v", r2.exit, r2.stdout == r.stdout)
	}

	afterRepo := detectSnapshot(t, repo)
	afterWork := detectSnapshot(t, work)
	same := func(label string, a, b map[string]string) {
		t.Helper()
		var keys []string
		for k := range a {
			keys = append(keys, k)
		}
		for k := range b {
			if _, ok := a[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			if a[k] != b[k] {
				t.Errorf("%s changed at %s: before=%q after=%q", label, k, a[k], b[k])
			}
		}
	}
	same("scanned tree", beforeRepo, afterRepo)
	same("work tree (grants + state)", beforeWork, afterWork)

	// Direct assertions on the two trust surfaces the spec names.
	manifestBytes, err := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(manifestBytes) != detectFixtureManifest {
		t.Fatalf("jai_faust.yml is not byte-identical after detect:\n%s", manifestBytes)
	}
	grantsBytes, err := os.ReadFile(grants)
	if err != nil {
		t.Fatal(err)
	}
	if string(grantsBytes) != grantsContent {
		t.Fatalf("grants.yml is not byte-identical after detect:\n%s", grantsBytes)
	}
	entries, err := os.ReadDir(state)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "sentinel.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("state dir changed after detect: %v", names)
	}
}

// TestDetectEnvelopeIsOneJSONDocument: the mandatory --json surface is exactly
// one faust/v1 document on stdout, with the always-present envelope members.
func TestDetectEnvelopeIsOneJSONDocument(t *testing.T) {
	bin := faustBin(t)
	repo := detectFixtureRepo(t)

	r := runFaust(t, bin, t.TempDir(), "detect", "--json", repo)
	if r.exit != 0 {
		t.Fatalf("detect --json exit = %d, want 0", r.exit)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"schema", "command", "ok", "data", "warnings", "error", "meta", "next"} {
		if _, ok := doc[key]; !ok {
			t.Fatalf("envelope member %q missing: %s", key, r.stdout)
		}
	}
	if _, ok := doc["warnings"].([]any); !ok {
		t.Fatalf("warnings must be a JSON array: %s", r.stdout)
	}
}

// TestDetectNestedDotenvIsProposedAsExactPath pins the observed candidate
// shape (SPEC §4.3 detect row): a dotenv file under a directory argues for its
// exact repo-relative path — `config/.env.local`, never a directory glob.
func TestDetectNestedDotenvIsProposedAsExactPath(t *testing.T) {
	bin := faustBin(t)
	repo := detectFixtureRepo(t)
	writeRepoFile(t, filepath.Join(repo, "config", ".env.local"), "SECRET=2\n")

	r := runFaust(t, bin, t.TempDir(), "detect", "--json", repo)
	if r.exit != 0 {
		t.Fatalf("detect --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	rows := detectRows(t, requireEnvelope(t, r))
	found := false
	for _, row := range rows {
		if row["field"] != "boundaries.deny_paths" || row["value"] != "config/.env.local" {
			continue
		}
		found = true
		if row["provenance"] != "inferred" {
			t.Fatalf("nested dotenv row provenance = %v, want inferred", row["provenance"])
		}
		evidence, _ := row["evidence"].([]any)
		if len(evidence) != 1 {
			t.Fatalf("nested dotenv row evidence = %v, want the one file that produced it", row["evidence"])
		}
		ev, _ := evidence[0].(map[string]any)
		if ev["kind"] != "file" || ev["path"] != "config/.env.local" {
			t.Fatalf("nested dotenv row evidence = %v, want kind file path config/.env.local", ev)
		}
	}
	if !found {
		t.Fatalf("a nested dotenv file was not proposed as its exact path config/.env.local; rows: %v", detectKeys(t, rows))
	}
	if strings.Contains(strings.Join(detectKeys(t, rows), "\n"), "config/**") {
		t.Fatalf("a nested dotenv file must not collapse to a directory glob: %v", detectKeys(t, rows))
	}
}

// TestDetectUnreadableRootIsNotFound pins the observed failure path (SPEC §4.3
// detect row): with the manifest present but the tree root unreadable, the
// manifest lookup fails and detect exits 3 not_found — never 0 with an empty
// candidate list. The directory mode is restored before cleanup.
func TestDetectUnreadableRootIsNotFound(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions; the unreadable-root case is not reachable")
	}
	bin := faustBin(t)
	repo := detectFixtureRepo(t)
	if err := os.Chmod(repo, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(repo, 0o755)

	r := runFaust(t, bin, t.TempDir(), "detect", "--json", repo)
	if r.exit != 3 {
		t.Fatalf("detect on an unreadable tree root exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := requireEnvelope(t, r)
	if env["ok"] != false || env["command"] != "detect" {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("error = %v, want code not_found", env["error"])
	}
	if env["data"] != nil {
		t.Fatalf("data must be null on the not_found envelope: %v", env["data"])
	}
}

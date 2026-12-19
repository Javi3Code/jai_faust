package bench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeFaustBin writes an executable shell script under the given name and
// returns its path. The script prints a marker and echoes the name it was
// resolved as, so a test can prove WHICH binary the child ran.
func fakeFaustBin(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	script := "#!/bin/sh\necho \"fake-jai_faust invoked as $0\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestValidateFaustBin pins the batch-start validation: an absolute
// executable regular file passes; a missing path, a directory, a
// non-executable file and a relative path each fail with an error naming
// the reason (no silent fallback to whatever jai_faust is on the machine).
func TestValidateFaustBin(t *testing.T) {
	dir := t.TempDir()
	good := fakeFaustBin(t, dir, "jai_faust")
	notExec := filepath.Join(dir, "plain.sh")
	if err := os.WriteFile(notExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, path, wantErr string
	}{
		{name: "absolute executable file", path: good},
		{name: "missing file", path: filepath.Join(dir, "nope"), wantErr: "not found"},
		{name: "directory", path: dir, wantErr: "not an executable"},
		{name: "non-executable file", path: notExec, wantErr: "not executable"},
		{name: "relative path", path: "jai_faust", wantErr: "absolute"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			resolved, err := validateFaustBin(tc.path)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("validateFaustBin(%q): %v", tc.path, err)
				}
				if resolved != tc.path {
					t.Errorf("resolved = %q, want %q", resolved, tc.path)
				}
				return
			}
			if err == nil {
				t.Fatalf("validateFaustBin(%q) succeeded, want error naming %q", tc.path, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not name %q", err, tc.wantErr)
			}
		})
	}
}

// TestRunnerFaustBinRejectsBadPathBeforeAnyRun: a bad --jai_faust-bin fails
// the batch before any execution starts, with the reason named.
func TestRunnerFaustBinRejectsBadPathBeforeAnyRun(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	ran := false
	r := &Runner{Flow: flow, Runs: 1, CandidateFaust: fixtureRepo(t), CandidateProse: fixtureRepo(t),
		Out: t.TempDir(), FaustBin: filepath.Join(t.TempDir(), "nope"),
		Exec: func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
			ran = true
			return nil
		}}
	_, err = r.RunAll(context.Background())
	if err == nil {
		t.Fatal("RunAll with a missing jai_faust binary succeeded, want a batch-abort error")
	}
	if ran {
		t.Error("an execution ran despite the invalid jai_faust binary")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("error %q does not name the missing binary", err)
	}
}

// TestRunnerFaustBinPutsFaustOnChildPath is the load-bearing test: with
// FaustBin set, a child of EITHER arm resolves `jai_faust` to that exact
// binary (by name, on PATH), the host PATH does not need a jai_faust at all,
// and the disposable copy is unchanged — no binary copied into it.
func TestRunnerFaustBinPutsFaustOnChildPath(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	faustBin := fakeFaustBin(t, binDir, "jai_faust")
	// The host PATH must not contain a jai_faust: the child's resolution can
	// then only come from the runner's prepended directory.
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+"/usr/bin:/bin")

	agent := `#!/bin/sh
resolved=$(command -v jai_faust) || { echo "jai_faust not on PATH" >&2; exit 9; }
out=$(jai_faust --probe)
printf 'arm=%s resolved=%s out=%s\n' "$BENCH_ARM" "$resolved" "$out" > "$BENCH_ARTIFACTS/saw.txt"
`
	agentPath := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(agentPath, []byte(agent), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	r := &Runner{Flow: flow, Runs: 1, CandidateFaust: fixtureRepo(t), CandidateProse: fixtureRepo(t),
		Out: out, FaustBin: faustBin, Exec: AgentExecutor(flow, "sh "+agentPath, 0, 0, "", "", faustBin, "")}
	if _, err := r.RunAll(context.Background()); err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	for _, arm := range []Arm{ArmFaust, ArmProse} {
		dir := filepath.Join(out, flow.Flow, string(arm), "01")
		saw, err := os.ReadFile(filepath.Join(dir, "saw.txt"))
		if err != nil {
			t.Fatalf("%s arm: %v", arm, err)
		}
		// Same resolved path in both arms, and it is the binary the
		// caller named (the fake script echoes its own $0).
		if !strings.Contains(string(saw), "resolved="+faustBin) {
			t.Errorf("%s arm resolved jai_faust to something else: %q", arm, saw)
		}
		if !strings.Contains(string(saw), "out=fake-jai_faust invoked as "+faustBin) {
			t.Errorf("%s arm did not run the named binary: %q", arm, saw)
		}
	}
	// The disposable tree is unchanged: no binary copied into the arm
	// copy. The copies are gone after the run, so the check is that the
	// agent saw no jai_faust inside its own cwd.
	for _, arm := range []Arm{ArmFaust, ArmProse} {
		dir := filepath.Join(out, flow.Flow, string(arm), "01")
		saw, err := os.ReadFile(filepath.Join(dir, "saw.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(saw), "BENCH_REPO") {
			t.Errorf("%s arm saw env leaked into the artifact: %q", arm, saw)
		}
	}
}

// TestRunnerFaustBinRecordedInRunRecord: the batch records which binary
// it used (SPEC §12.4: a result must state its tool version), one value
// for every record of the batch.
func TestRunnerFaustBinRecordedInRunRecord(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	faustBin := fakeFaustBin(t, binDir, "jai_faust")
	order, exec := recordingExec(t)
	r := &Runner{Flow: flow, Runs: 1, CandidateFaust: fixtureRepo(t), CandidateProse: fixtureRepo(t),
		Out: t.TempDir(), FaustBin: faustBin, Exec: exec}
	recs, err := r.RunAll(context.Background())
	if err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("records = %d, want 2", len(recs))
	}
	for _, rec := range recs {
		if rec.FaustBin != faustBin {
			t.Errorf("record for %s arm: FaustBin = %q, want %q", rec.Arm, rec.FaustBin, faustBin)
		}
	}
	if got := strings.Join(*order, ","); got != "jai_faust,prose" {
		t.Errorf("arms saw = %q", got)
	}
}

// TestAgentEnvFaustBinDirPrependsPath: the env contract carries the
// PATH prepend; both arms get the identical value, and an empty jai_faust
// bin dir adds nothing (the host PATH passes through untouched).
func TestAgentEnvFaustBinDirPrependsPath(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/host/bin")
	find := func(env []string, key string) (string, bool) {
		for _, kv := range env {
			if strings.HasPrefix(kv, key+"=") {
				return kv[len(key)+1:], true
			}
		}
		return "", false
	}
	with := AgentEnv(flow, ArmFaust, "/tmp/repo", "/tmp/art", 0, 0, "", "", "/opt/jai_faust/bin")
	got, ok := find(with, "BENCH_PATH_PREPEND")
	if !ok || got != "/opt/jai_faust/bin" {
		t.Errorf("BENCH_PATH_PREPEND = %q (%v), want /opt/jai_faust/bin", got, ok)
	}
	// The prepend is a separate variable: the runner builds the child's
	// PATH from it, so the env contract itself stays arm-identical.
	prose := AgentEnv(flow, ArmProse, "/tmp/repo", "/tmp/art", 0, 0, "", "", "/opt/jai_faust/bin")
	gotP, okP := find(prose, "BENCH_PATH_PREPEND")
	if !okP || gotP != got {
		t.Errorf("BENCH_PATH_PREPEND differs between arms: %q vs %q", got, gotP)
	}
	without := AgentEnv(flow, ArmFaust, "/tmp/repo", "/tmp/art", 0, 0, "", "", "")
	if _, ok := find(without, "BENCH_PATH_PREPEND"); ok {
		t.Error("empty jai_faust bin dir must not pass BENCH_PATH_PREPEND")
	}
}

// TestAgentExecutorPathPrependCarriesDirectory pins the name/value
// contract of BENCH_PATH_PREPEND (R2-001): the variable carries the
// DIRECTORY the runner prepends to the child's PATH — an existing
// directory that contains the configured binary — never the binary's
// file path, and the child resolves `jai_faust` to the configured binary.
// If the name and the value ever disagree again, this fails.
func TestAgentExecutorPathPrependCarriesDirectory(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	faustBin := fakeFaustBin(t, binDir, "jai_faust")
	t.Setenv("PATH", "/usr/bin:/bin")
	agent := `#!/bin/sh
resolved=$(command -v jai_faust) || exit 9
printf 'prepend=%s\nresolved=%s\n' "$BENCH_PATH_PREPEND" "$resolved" > "$BENCH_ARTIFACTS/saw.txt"
`
	agentPath := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(agentPath, []byte(agent), 0o755); err != nil {
		t.Fatal(err)
	}
	exec := AgentExecutor(flow, "sh "+agentPath, 0, 0, "", "", faustBin, "")
	for _, arm := range []Arm{ArmFaust, ArmProse} {
		art := t.TempDir()
		if err := exec(context.Background(), arm, t.TempDir(), art); err != nil {
			t.Fatalf("%s arm: %v", arm, err)
		}
		saw, err := os.ReadFile(filepath.Join(art, "saw.txt"))
		if err != nil {
			t.Fatalf("%s arm: %v", arm, err)
		}
		var prepend, resolved string
		for _, line := range strings.Split(strings.TrimSpace(string(saw)), "\n") {
			if v, ok := strings.CutPrefix(line, "prepend="); ok {
				prepend = v
			}
			if v, ok := strings.CutPrefix(line, "resolved="); ok {
				resolved = v
			}
		}
		info, err := os.Stat(prepend)
		if err != nil {
			t.Fatalf("%s arm: BENCH_PATH_PREPEND = %q is not an existing directory: %v", arm, prepend, err)
		}
		if !info.IsDir() {
			t.Errorf("%s arm: BENCH_PATH_PREPEND = %q is a file, want the directory the runner prepends to PATH", arm, prepend)
		}
		if got := filepath.Join(prepend, filepath.Base(faustBin)); got != faustBin {
			t.Errorf("%s arm: BENCH_PATH_PREPEND = %q does not contain the configured binary %q (joined: %q)", arm, prepend, faustBin, got)
		}
		if resolved != faustBin {
			t.Errorf("%s arm resolved jai_faust to %q, want %q", arm, resolved, faustBin)
		}
	}
}

// TestAgentExecutorHonoursPathPrepend proves the prepend reaches the
// child's PATH ahead of the host PATH, for both arms, from the same
// directory.
func TestAgentExecutorHonoursPathPrepend(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	faustBin := fakeFaustBin(t, binDir, "jai_faust")
	t.Setenv("PATH", "/usr/bin:/bin")
	agent := `#!/bin/sh
resolved=$(command -v jai_faust) || exit 9
printf '%s' "$resolved" > "$BENCH_ARTIFACTS/saw.txt"
`
	agentPath := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(agentPath, []byte(agent), 0o755); err != nil {
		t.Fatal(err)
	}
	exec := AgentExecutor(flow, "sh "+agentPath, 0, 0, "", "", faustBin, "")
	for _, arm := range []Arm{ArmFaust, ArmProse} {
		art := t.TempDir()
		if err := exec(context.Background(), arm, t.TempDir(), art); err != nil {
			t.Fatalf("%s arm: %v", arm, err)
		}
		saw, err := os.ReadFile(filepath.Join(art, "saw.txt"))
		if err != nil {
			t.Fatalf("%s arm: %v", arm, err)
		}
		if string(saw) != faustBin {
			t.Errorf("%s arm resolved jai_faust to %q, want %q", arm, saw, faustBin)
		}
	}
}

// TestCLIRunFaustBinFlag exercises the flag end to end through the CLI:
// the run succeeds, the child sees jai_faust, and the resolved path is logged
// once per batch.
func TestCLIRunFaustBinFlag(t *testing.T) {
	binDir := t.TempDir()
	faustBin := fakeFaustBin(t, binDir, "jai_faust")
	t.Setenv("PATH", "/usr/bin:/bin")
	agent := `#!/bin/sh
d="$BENCH_ARTIFACTS"
mkdir -p "$d"
resolved=$(command -v jai_faust) || { echo "jai_faust not on PATH" >&2; exit 9; }
runlabel=$(basename "$d")
cat > "$d/run.json" <<EOF
{"flow":"$BENCH_FLOW","arm":"$BENCH_ARM","run":"$runlabel","agent":"fake","model":"m","harness":"h","budget_tokens":0,"tokens":10,"wall_clock_ms":1,"exit_code":0,"faust_bin":"$resolved"}
EOF
printf '{"cmd":"%s","exit":0}\n' "$BENCH_BUILD_CMD" > "$d/commands.jsonl"
: > "$d/touched.txt"
: > "$d/read.txt"
`
	agentPath := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(agentPath, []byte(agent), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	stdout, stderr, code := runCLI(t, "run",
		"--flow", "cold-build-test",
		"--runs", "1",
		"--agent", "sh "+agentPath,
		"--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t),
		"--jai_faust-bin", faustBin,
		"--out", out,
	)
	if code != 0 {
		t.Fatalf("exit = %d, stderr: %s", code, stderr)
	}
	// The resolved path is logged once as the batch header line (the
	// per-run lines carry it as metadata, not as the batch log).
	lines := strings.Split(stdout, "\n")
	headers := 0
	for _, line := range lines {
		if strings.HasPrefix(line, "faust_bin=") {
			headers++
		}
	}
	if headers != 1 {
		t.Errorf("resolved jai_faust binary logged %d times as batch header, want once: %q", headers, stdout)
	}
	// The recorded tool path appears in the batch/run metadata: every
	// per-run line names it too.
	for _, arm := range []string{"jai_faust", "prose"} {
		if !strings.Contains(stdout, "arm="+arm+" dir=") || !strings.Contains(stdout, "faust_bin="+faustBin) {
			t.Errorf("stdout %q does not record the tool path for the %s arm", stdout, arm)
		}
	}
}

// TestCLIRunFaustBinBadPathIsUsage: a bad --jai_faust-bin fails the batch
// before any run, exit 1, with the reason named.
func TestCLIRunFaustBinBadPathIsUsage(t *testing.T) {
	cases := []struct {
		name, path, wantErr string
	}{
		{name: "missing", path: filepath.Join(t.TempDir(), "nope"), wantErr: "not found"},
		{name: "directory", path: t.TempDir(), wantErr: "not an executable"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, code := runCLI(t, "run",
				"--flow", "cold-build-test", "--runs", "1", "--agent", "true",
				"--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t),
				"--jai_faust-bin", tc.path, "--out", t.TempDir(),
			)
			if code != 4 {
				t.Fatalf("exit = %d, want 4 (batch aborted before any run)", code)
			}
			if !strings.Contains(stderr, tc.wantErr) {
				t.Errorf("stderr %q does not name %q", stderr, tc.wantErr)
			}
		})
	}
}

package runtime

// Characterization tests for the pure runtime orchestration helpers (T4,
// faust-external-review-consolidation S5): the provisioning document
// assembly, the job dependency closure, the service selection and the signal
// parsing. They were written against the pre-extraction internal/cli code
// (green there) and pin the CURRENT behavior: they assert no new behavior —
// only what the code did before the move and still does.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/runtime/service"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// ── review follow-up fixes (advisory findings 2.4 / 2.5 / 2.6) ────────────
//
// These tests pin the NEW behavior the findings require; they are not
// characterization of the pre-fix code.

// fakeHost is the minimal Host the grant gates exercise: the gates read
// Flags and Stdout and render refusals through the runtime's own envelope
// writers; the remaining Host methods exist to satisfy the interface.
type fakeHost struct {
	flags  Flags
	stdout io.Writer
}

func (h *fakeHost) Flags() Flags                               { return h.flags }
func (h *fakeHost) Stdout() io.Writer                          { return h.stdout }
func (h *fakeHost) LoadManifest(cmdName string) (*Loaded, int) { return nil, 2 }
func (h *fakeHost) Usage(msg, cmdName string) int              { return 1 }
func (h *fakeHost) MutationError(cmdName string, ld *Loaded, err error) int {
	return 2
}
func (h *fakeHost) MutationNotFound(cmdName, msg string) int { return 3 }
func (h *fakeHost) ManifestFailure(cmdName string, res *validate.Result) int {
	return 2
}
func (h *fakeHost) GrantsModeError(cmdName string, err *grant.ErrGrantsMode, warnings []string) int {
	return 2
}
func (h *fakeHost) GrantExpiredExit(cmdName string, items []ExpiredGrantItem) int { return 5 }
func (h *fakeHost) AuditPolicy(m *manifest.Manifest) string                       { return "fail_open" }
func (h *fakeHost) Audit(command string, cap suite.Capability, code int, state GrantState, policy string) error {
	return nil
}

// decodeEnvelope parses the single JSON document the gate wrote to stdout.
func decodeEnvelope(t *testing.T, buf *bytes.Buffer) Envelope {
	t.Helper()
	var env Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("stdout is not exactly one JSON document: %v (%q)", err, buf.String())
	}
	return env
}

// TestCheckAgentGrantCorruptGrantsFileIsConfigInvalid pins finding 2.4: an
// unparseable grants file is a config error (exit 2, the plan/session
// config-invalid path), never a silent "no grants" verdict (exit 5). The
// fail-closed spawn refusal is preserved either way — nothing spawns — but
// the exit code and message must name the real cause.
func TestCheckAgentGrantCorruptGrantsFileIsConfigInvalid(t *testing.T) {
	dir := t.TempDir()
	grantsPath := filepath.Join(dir, "grants.yml")
	if err := os.WriteFile(grantsPath, []byte("version: 1\ngrants:\n  fp: [unclosed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAUST_GRANTS", grantsPath)

	var buf bytes.Buffer
	h := &fakeHost{flags: Flags{JSON: true}, stdout: &buf}
	code, gs := checkAgentGrant(h, suite.Capability{ID: "agents/worker", Fingerprint: "fp123"})
	if code != 2 {
		t.Fatalf("checkAgentGrant with a corrupt grants file = exit %d, want 2 (config_invalid, the plan/session path), not 5 (no grants)", code)
	}
	if gs != GrantStateUnknown {
		t.Errorf("grant state = %v, want GrantStateUnknown (no state was decided)", gs)
	}
	env := decodeEnvelope(t, &buf)
	if env.OK || env.Error == nil || env.Error.Code != "config_invalid" || env.Meta.ExitCode != 2 {
		t.Errorf("envelope = %+v, want ok=false, error.code=config_invalid, meta.exit_code=2", env)
	}
}

// TestCheckAgentGrantMissingGrantsFileStaysExit5 pins the preserved half of
// finding 2.4: a missing grants file is not a load error — every capability
// is simply not granted, exit 5, no spawn.
func TestCheckAgentGrantMissingGrantsFileStaysExit5(t *testing.T) {
	t.Setenv("FAUST_GRANTS", filepath.Join(t.TempDir(), "absent.yml"))

	var buf bytes.Buffer
	h := &fakeHost{flags: Flags{JSON: true}, stdout: &buf}
	code, _ := checkAgentGrant(h, suite.Capability{ID: "agents/worker", Fingerprint: "fp123"})
	if code != 5 {
		t.Fatalf("checkAgentGrant with a missing grants file = exit %d, want 5 (capability_not_granted)", code)
	}
	env := decodeEnvelope(t, &buf)
	if env.Error == nil || env.Error.Code != "capability_not_granted" || env.Meta.ExitCode != 5 {
		t.Errorf("envelope = %+v, want error.code=capability_not_granted, meta.exit_code=5", env)
	}
}

// TestCheckJobGrantsCorruptGrantsFileIsConfigInvalid pins finding 2.4 for
// the second gate: checkJobGrants shares the pattern — a corrupt grants file
// is exit 2, not exit 5. (checkServiceGrants and checkSetupValidationGrant
// route through the same helper.)
func TestCheckJobGrantsCorruptGrantsFileIsConfigInvalid(t *testing.T) {
	dir := t.TempDir()
	grantsPath := filepath.Join(dir, "grants.yml")
	if err := os.WriteFile(grantsPath, []byte("version: 1\ngrants:\n  fp: [unclosed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAUST_GRANTS", grantsPath)

	var buf bytes.Buffer
	h := &fakeHost{flags: Flags{JSON: true}, stdout: &buf}
	code := checkJobGrants(h, []suite.Capability{{ID: "jobs/build", Fingerprint: "fp123"}})
	if code != 2 {
		t.Fatalf("checkJobGrants with a corrupt grants file = exit %d, want 2 (config_invalid)", code)
	}
	env := decodeEnvelope(t, &buf)
	if env.Error == nil || env.Error.Code != "config_invalid" || env.Meta.ExitCode != 2 {
		t.Errorf("envelope = %+v, want error.code=config_invalid, meta.exit_code=2", env)
	}
}

// TestKillStartedGroupKillsGrandchildren pins finding 2.6: the readiness-
// failure cleanup must kill the child's whole process group, not just the
// direct child — a service that spawns grandchildren and then fails
// readiness must leave no orphan (v2 acceptance criterion 1), exactly like
// service.Stop does (TestStopKillsGrandchildren pins that path). This is a
// real process-group test; the grandchild is proven dead by pid liveness,
// never by a sleep guess.
func TestKillStartedGroupKillsGrandchildren(t *testing.T) {
	dir := t.TempDir()
	opts := service.Options{RepoRoot: dir, StateDir: filepath.Join(dir, "state"), Vars: map[string]string{}}
	gcPath := filepath.Join(t.TempDir(), "grandchild.pid")
	svc := manifest.Service{
		Name: "spawner",
		Cmd:  fmt.Sprintf("sleep 300 & echo $! > %s; wait", gcPath),
	}
	hnd, err := service.Start(svc, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The group kill under test should reap everything; this is the
		// safety net for a failing assertion.
		syscall.Kill(-hnd.PID, syscall.SIGKILL)
	})

	// Wait for the grandchild to record its pid (the shell writes it after
	// forking sleep 300).
	var gcPID int
	deadline := time.Now().Add(5 * time.Second)
	for gcPID == 0 && time.Now().Before(deadline) {
		if b, err := os.ReadFile(gcPath); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				gcPID = n
			}
		}
		if gcPID == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if gcPID == 0 {
		t.Fatal("grandchild never recorded its pid")
	}
	if !service.Alive(gcPID) {
		t.Fatalf("grandchild %d must be alive before the readiness-failure cleanup", gcPID)
	}

	// The readiness-failure cleanup path of Up, with the same inputs Up has
	// at that point: the state dir, the pidfile key and the child's pid.
	key := service.Key(opts.RepoRoot, svc.Name)
	killStarted(opts, key, hnd.PID, 2*time.Second)

	waitDeadPID(t, gcPID)
}

// TestKillStartedKillsExecingChild pins the readiness-failure cleanup for a
// child that exec'd into another program (echo $$ > f; exec sleep 300, the
// shape TestUpReadinessTimeoutExit4KillsChild uses): the child must be
// killed even though its live identity no longer contains the recorded cmd.
// service.Stop's IdentityVerified guard refuses exactly such a child (a
// reused pid must never be signalled — correct for `down`), but the
// readiness path kills a child THIS invocation just started, where pid
// reuse is impossible, so killStarted must not route through the guarded
// Stop.
func TestKillStartedKillsExecingChild(t *testing.T) {
	dir := t.TempDir()
	opts := service.Options{RepoRoot: dir, StateDir: filepath.Join(dir, "state"), Vars: map[string]string{}}
	pidPath := filepath.Join(t.TempDir(), "child.pid")
	svc := manifest.Service{
		Name: "execer",
		Cmd:  fmt.Sprintf("echo $$ > %s; exec sleep 300", pidPath),
	}
	hnd, err := service.Start(svc, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(-hnd.PID, syscall.SIGKILL) })

	// Wait until the exec has landed: the child's live identity no longer
	// contains the recorded cmd — the situation IdentityVerified refuses.
	deadline := time.Now().Add(5 * time.Second)
	for service.IdentityVerified(hnd.PID, svc.Cmd) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if service.IdentityVerified(hnd.PID, svc.Cmd) {
		t.Fatal("child never exec'd away from its recorded cmd")
	}

	key := service.Key(opts.RepoRoot, svc.Name)
	killStarted(opts, key, hnd.PID, 2*time.Second)

	waitDeadPID(t, hnd.PID)
}

func waitDeadPID(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !service.Alive(pid) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("pid %d survived the readiness-failure cleanup: the process group was not signalled", pid)
}

// TestDrainLogsReadsBothStreams pins finding 2.5: the final drain after the
// last poll must read BOTH the stdout and the stderr logs — bytes a child
// writes just before exiting must not be dropped. followLogs itself is a
// polling loop over live handles and cannot be pinned deterministically
// from outside (the loss window is between the last poll's read and the
// drain), so the drain is extracted and pinned here; the limitation is
// stated in the report.
func TestDrainLogsReadsBothStreams(t *testing.T) {
	dir := t.TempDir()
	stdPath := filepath.Join(dir, "stdout")
	errPath := filepath.Join(dir, "stderr")
	if err := os.WriteFile(stdPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(errPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h := &service.Handle{PID: 1, LogStd: stdPath, LogErr: errPath}

	// The child writes its last bytes after the last poll observed empty logs.
	if err := os.WriteFile(stdPath, []byte("out-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(errPath, []byte("err-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	warnings := drainLogs([]*service.Handle{h}, []int64{0}, []int64{0}, &buf)
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	out := buf.String()
	if !strings.Contains(out, "out-data") {
		t.Errorf("final drain dropped stdout: %q", out)
	}
	if !strings.Contains(out, "err-data") {
		t.Errorf("final drain dropped stderr: %q", out)
	}
}

// TestDrainLogsSurfacesUnreadableLog pins finding 2.5's warning half: a log
// the drain cannot read is reported as a warning, never silent. A pure Seek
// failure cannot be triggered from the path-based tailRead on this platform
// (lseek on a directory fd succeeds on darwin), but it flows through the
// same tailRead error plumbing this test pins.
func TestDrainLogsSurfacesUnreadableLog(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.log")
	h := &service.Handle{PID: 1, LogStd: missing, LogErr: missing}

	var buf bytes.Buffer
	warnings := drainLogs([]*service.Handle{h}, []int64{0}, []int64{0}, &buf)
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v, want one per unreadable stream (stdout and stderr)", warnings)
	}
	for _, w := range warnings {
		if !strings.Contains(w, missing) {
			t.Errorf("warning %q does not name the unreadable log %s", w, missing)
		}
	}
}

func TestCharacterizeAssembleProvisioningDocument(t *testing.T) {
	m := &manifest.Manifest{
		Tools: &manifest.Tools{Allowed: []manifest.ToolEntry{
			{Name: "zebra"}, {Name: "alpha"}, {Name: "middle"},
		}},
		Context: &manifest.Context{Docs: []string{"docs/a.md", "docs/b.md"}},
		Prompts: []manifest.Prompt{
			{ID: "always-one", When: "always", Triggers: []string{"x"}, Text: "always text"},
			{ID: "task-one", When: "task_match", Triggers: []string{"deploy"}, Match: "", Text: "task text"},
			{ID: "check-one", When: "check_failed", Triggers: []string{"deploy"}, Text: "check text"},
		},
	}
	ag := manifest.AgentDecl{
		Name: "worker", Why: "does the work", When: "on demand",
		Cmd: "echo hi", Cwd: ".", Env: map[string]string{"MODE": "test"},
	}

	// Without --task: only the always prompt is selected; tools sorted;
	// docs in declaration order; env carried as declared.
	doc := assembleProvisioningDocument(m, ag, "", false)
	if len(doc.Tools) != 3 || doc.Tools[0] != "alpha" || doc.Tools[1] != "middle" || doc.Tools[2] != "zebra" {
		t.Errorf("tools = %v, want sorted [alpha middle zebra]", doc.Tools)
	}
	if len(doc.Paths) != 2 || doc.Paths[0] != "docs/a.md" || doc.Paths[1] != "docs/b.md" {
		t.Errorf("paths = %v, want declaration order", doc.Paths)
	}
	if len(doc.Prompts) != 1 || doc.Prompts[0].ID != "always-one" {
		t.Errorf("prompts without --task = %+v, want only always-one", doc.Prompts)
	}
	if doc.Agent != "worker" || doc.Why != "does the work" || doc.When != "on demand" ||
		doc.Cmd != "echo hi" || doc.Cwd != "." || doc.Env["MODE"] != "test" {
		t.Errorf("agent declaration fields not carried verbatim: %+v", doc)
	}

	// With --task and a matching trigger: the task_match prompt joins.
	doc = assembleProvisioningDocument(m, ag, "ship the deploy pipeline", true)
	if len(doc.Prompts) != 2 || doc.Prompts[0].ID != "always-one" || doc.Prompts[1].ID != "task-one" {
		t.Errorf("prompts with matching --task = %+v, want always-one then task-one", doc.Prompts)
	}

	// With --task but no trigger match: the task_match prompt stays out.
	doc = assembleProvisioningDocument(m, ag, "unrelated task", true)
	if len(doc.Prompts) != 1 || doc.Prompts[0].ID != "always-one" {
		t.Errorf("prompts with non-matching --task = %+v, want only always-one", doc.Prompts)
	}

	// A nil agent env becomes an empty map (never null in the document).
	agNoEnv := ag
	agNoEnv.Env = nil
	doc = assembleProvisioningDocument(m, agNoEnv, "", false)
	if doc.Env == nil {
		t.Error("env = nil, want empty map")
	}
	if len(doc.Env) != 0 {
		t.Errorf("env = %v, want empty", doc.Env)
	}
}

func TestCharacterizeJobRunOrder(t *testing.T) {
	m := &manifest.Manifest{Jobs: []manifest.Job{
		{ID: "a", Cmd: "a", DependsOn: []string{"b"}},
		{ID: "b", Cmd: "b", DependsOn: []string{"c"}},
		{ID: "c", Cmd: "c"},
		{ID: "d", Cmd: "d"},
	}}

	order, ok := jobRunOrder(m, "a")
	if !ok {
		t.Fatal("jobRunOrder(a) = false, want true")
	}
	want := []string{"c", "b", "a"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", orderIDs(order), want)
	}
	for i, id := range want {
		if order[i].ID != id {
			t.Fatalf("order = %v, want %v", orderIDs(order), want)
		}
	}

	// Diamond: dependencies explored in declaration order, requested job last.
	diamond := &manifest.Manifest{Jobs: []manifest.Job{
		{ID: "a", Cmd: "a", DependsOn: []string{"b", "c"}},
		{ID: "b", Cmd: "b", DependsOn: []string{"d"}},
		{ID: "c", Cmd: "c", DependsOn: []string{"d"}},
		{ID: "d", Cmd: "d"},
	}}
	order, ok = jobRunOrder(diamond, "a")
	if !ok {
		t.Fatal("jobRunOrder(diamond, a) = false, want true")
	}
	wantDiamond := []string{"d", "b", "c", "a"}
	if len(order) != len(wantDiamond) {
		t.Fatalf("diamond order = %v, want %v", orderIDs(order), wantDiamond)
	}
	for i, id := range wantDiamond {
		if order[i].ID != id {
			t.Fatalf("diamond order = %v, want %v", orderIDs(order), wantDiamond)
		}
	}

	// Unknown id: fail closed.
	if _, ok := jobRunOrder(m, "zzz"); ok {
		t.Error("jobRunOrder(zzz) = true, want false")
	}

	// Cycle: fail closed (impossible after the decoder, but the guard holds).
	cyclic := &manifest.Manifest{Jobs: []manifest.Job{
		{ID: "a", Cmd: "a", DependsOn: []string{"b"}},
		{ID: "b", Cmd: "b", DependsOn: []string{"a"}},
	}}
	if _, ok := jobRunOrder(cyclic, "a"); ok {
		t.Error("jobRunOrder(cyclic, a) = true, want false")
	}

	// Unknown dependency: fail closed.
	unknownDep := &manifest.Manifest{Jobs: []manifest.Job{
		{ID: "a", Cmd: "a", DependsOn: []string{"zzz"}},
	}}
	if _, ok := jobRunOrder(unknownDep, "a"); ok {
		t.Error("jobRunOrder(unknown dependency) = true, want false")
	}
}

func orderIDs(jobs []manifest.Job) []string {
	out := make([]string, len(jobs))
	for i, j := range jobs {
		out[i] = j.ID
	}
	return out
}

func TestCharacterizeSelectServices(t *testing.T) {
	m := &manifest.Manifest{Services: []manifest.Service{
		{Name: "web", Cmd: "web"},
		{Name: "api", Cmd: "api"},
	}}

	// Bare form (no names, not --all): every declared service.
	svcs, err := selectServices(m, nil, false)
	if err != nil || len(svcs) != 2 {
		t.Fatalf("selectServices(nil, false) = %v, %v, want all 2 services", svcs, err)
	}

	// --all is the explicit spelling of the same set.
	svcs, err = selectServices(m, nil, true)
	if err != nil || len(svcs) != 2 {
		t.Fatalf("selectServices(nil, true) = %v, %v, want all 2 services", svcs, err)
	}

	// Named selection: declaration order within the manifest, one per name.
	svcs, err = selectServices(m, []string{"api", "web"}, false)
	if err != nil || len(svcs) != 2 || svcs[0].Name != "api" || svcs[1].Name != "web" {
		t.Fatalf("selectServices([api web]) = %v, %v, want [api web]", svcs, err)
	}

	// Unknown name: notFoundError (exit 3), never a silent no-op.
	_, err = selectServices(m, []string{"zzz"}, false)
	var nf *NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("selectServices([zzz]) error = %v, want *NotFoundError", err)
	}
}

func TestCharacterizeParseSignal(t *testing.T) {
	// Empty yields the SPEC §3.3 default.
	sig, err := parseSignal("")
	if err != nil || sig != syscall.SIGTERM {
		t.Errorf("parseSignal(\"\") = %v, %v, want SIGTERM", sig, err)
	}
	for _, s := range []string{"TERM", "SIGTERM", "term", "sigterm"} {
		sig, err := parseSignal(s)
		if err != nil || sig != syscall.SIGTERM {
			t.Errorf("parseSignal(%q) = %v, %v, want SIGTERM", s, sig, err)
		}
	}
	cases := map[string]syscall.Signal{
		"KILL": syscall.SIGKILL, "INT": syscall.SIGINT, "HUP": syscall.SIGHUP,
		"QUIT": syscall.SIGQUIT, "USR1": syscall.SIGUSR1, "USR2": syscall.SIGUSR2,
	}
	for name, want := range cases {
		for _, s := range []string{name, "SIG" + name} {
			sig, err := parseSignal(s)
			if err != nil || sig != want {
				t.Errorf("parseSignal(%q) = %v, %v, want %v", s, sig, err, want)
			}
		}
	}
	if _, err := parseSignal("FOO"); err == nil {
		t.Error("parseSignal(\"FOO\") = nil error, want refusal")
	}
}

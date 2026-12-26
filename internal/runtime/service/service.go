// Package service owns the runtime lifecycle of declared services (T34/S10):
// pidfiles with command fingerprint, detached spawn via sh -c (invariant 11:
// sh exists only to run a manifest's own cmd string, verbatim, once),
// readiness probes (port/http/log), stop with signal escalation, and status
// inspection. No daemon and no supervisor: up forks children and returns;
// the pidfile is the handle (invariant 11).
//
// It may import internal/manifest and internal/atomicfs; it imports no other
// internal package, so the runtime layer stays testable.
package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// ── state layout ──────────────────────────────────────────────────────────

// ServicesDir is the directory under the state dir that holds pidfiles and
// service logs. T33 records that runtime pidfiles live under the --state
// dir, separate from the index.
func ServicesDir(stateDir string) string {
	return filepath.Join(stateDir, "services")
}

// Key is the state-dir key of one service: the first 12 hex digits of
// sha256(resolved repo root) plus the sanitized service name. The repo-root
// hash makes the key unique per repository without needing the index (which
// is a cache, invariant 10); service names are sanitized so a hostile name
// cannot escape the services dir.
func Key(repoRoot, name string) string {
	sum := sha256.Sum256([]byte(repoRoot))
	return hex.EncodeToString(sum[:])[:12] + "-" + sanitize(name) + ".pid"
}

func sanitize(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	// Dots survive sanitization, but a ".." run must never reach the path:
	// collapse it so no key can contain a traversal element.
	out := strings.ReplaceAll(b.String(), "..", "_")
	if out == "" {
		return "service"
	}
	return out
}

// PidPath is the full path of a service pidfile.
func PidPath(stateDir, key string) string {
	return filepath.Join(ServicesDir(stateDir), key)
}

// LogPath is the full path of a service log stream file.
func LogPath(stateDir, key, stream string) string {
	return filepath.Join(ServicesDir(stateDir), key+"."+stream+".log")
}

// ── agent runtime state (v5 provisioning, W4a) ────────────────────────────
//
// `jai_faust launch` tracks each spawned agent the way `up` tracks a service: a
// pidfile plus a command fingerprint under the state dir, and the provisioning
// document it passes to the child via FAUST_PROVISIONING. The agent state lives
// under <state>/agents, separate from the service state under <state>/services,
// so the two runtime surfaces never collide.

// AgentsDir is the directory under the state dir that holds agent pidfiles,
// provisioning documents and agent logs.
func AgentsDir(stateDir string) string {
	return filepath.Join(stateDir, "agents")
}

// AgentKey is the state-dir base key of one agent: the first 12 hex digits of
// sha256(resolved repo root) plus the sanitized agent name. The repo-root hash
// makes the key unique per repository; the name is sanitized so a hostile name
// cannot escape the agents dir (the same rule service Key uses). Unlike Key it
// carries no extension, so the pidfile, provisioning document and log streams
// of one agent share a base name.
func AgentKey(repoRoot, name string) string {
	sum := sha256.Sum256([]byte(repoRoot))
	return hex.EncodeToString(sum[:])[:12] + "-" + sanitize(name)
}

// AgentPidPath is the full path of an agent pidfile.
func AgentPidPath(stateDir, key string) string {
	return filepath.Join(AgentsDir(stateDir), key+".pid")
}

// AgentProvisioningPath is the full path of an agent provisioning document.
func AgentProvisioningPath(stateDir, key string) string {
	return filepath.Join(AgentsDir(stateDir), key+".provisioning.json")
}

// AgentLogPath is the full path of an agent log stream file.
func AgentLogPath(stateDir, key, stream string) string {
	return filepath.Join(AgentsDir(stateDir), key+"."+stream+".log")
}

// ── job runtime state (v5 provisioning, W4b) ──────────────────────────────
//
// `jai_faust job` tracks each run the way `up` tracks a service and `launch`
// tracks an agent: a pidfile plus a command fingerprint under the state dir.
// The job state lives under <state>/jobs, separate from the service state
// under <state>/services and the agent state under <state>/agents, so the
// three runtime surfaces never collide. Jobs run on demand: no scheduler and
// no resident process — `jai_faust job` is the only trigger (SPEC §3.3, §9).

// JobsDir is the directory under the state dir that holds job pidfiles and
// job logs.
func JobsDir(stateDir string) string {
	return filepath.Join(stateDir, "jobs")
}

// JobKey is the state-dir key of one job: the first 12 hex digits of
// sha256(resolved repo root) plus the sanitized job id. The repo-root hash
// makes the key unique per repository; the id is sanitized so a hostile id
// cannot escape the jobs dir (the same rule service Key and AgentKey use).
func JobKey(repoRoot, id string) string {
	sum := sha256.Sum256([]byte(repoRoot))
	return hex.EncodeToString(sum[:])[:12] + "-" + sanitize(id)
}

// JobPidPath is the full path of a job pidfile.
func JobPidPath(stateDir, key string) string {
	return filepath.Join(JobsDir(stateDir), key+".pid")
}

// JobLogPath is the full path of a job log stream file.
func JobLogPath(stateDir, key, stream string) string {
	return filepath.Join(JobsDir(stateDir), key+"."+stream+".log")
}

// JobReadPidFile reads a job pidfile (the job run handle). A missing file
// yields (nil, nil).
func JobReadPidFile(stateDir, key string) (*PidFile, error) {
	return readPidFile(JobPidPath(stateDir, key))
}

// JobWritePidFile writes a job pidfile atomically.
func JobWritePidFile(stateDir, key string, pf *PidFile) error {
	return writePidFile(JobPidPath(stateDir, key), pf)
}

// JobRemovePidFile deletes a job pidfile.
func JobRemovePidFile(stateDir, key string) error {
	return removePidFile(JobPidPath(stateDir, key))
}

// ── pidfile ───────────────────────────────────────────────────────────────

// PidFile tracks one detached child: its pid plus the command fingerprint
// that was active when it was started (invariant 11). Cmd is the manifest's
// verbatim cmd string, kept for identity verification before signalling.
type PidFile struct {
	PID         int    `json:"pid"`
	Fingerprint string `json:"fingerprint"`
	Cmd         string `json:"cmd"`
}

// readPidFile reads one pidfile from an explicit path. A missing file yields
// (nil, nil): an absent pidfile means "not running", never an error.
func readPidFile(path string) (*PidFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var pf PidFile
	if err := json.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("cannot parse pidfile %s: %w", path, err)
	}
	return &pf, nil
}

// writePidFile writes one pidfile atomically via internal/atomicfs (temp +
// fsync + rename, serialized by the advisory lock): a concurrent reader never
// observes a half-written pidfile. Pidfiles are runtime handles, not manifests,
// but invariant 3's mechanism is the right one for them.
func writePidFile(path string, pf *PidFile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(pf)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return atomicfs.Write(path, b, 0o644, nil)
}

// removePidFile deletes one pidfile; an absent file is not an error.
func removePidFile(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ReadPidFile reads the service pidfile. A missing file yields (nil, nil): an
// absent pidfile means "not running", never an error.
func ReadPidFile(stateDir, key string) (*PidFile, error) {
	return readPidFile(PidPath(stateDir, key))
}

// WritePidFile writes the service pidfile atomically.
func WritePidFile(stateDir, key string, pf *PidFile) error {
	return writePidFile(PidPath(stateDir, key), pf)
}

// RemovePidFile deletes a service pidfile.
func RemovePidFile(stateDir, key string) error {
	return removePidFile(PidPath(stateDir, key))
}

// AgentReadPidFile reads an agent pidfile (the launch handle). A missing file
// yields (nil, nil).
func AgentReadPidFile(stateDir, key string) (*PidFile, error) {
	return readPidFile(AgentPidPath(stateDir, key))
}

// AgentWritePidFile writes an agent pidfile atomically.
func AgentWritePidFile(stateDir, key string, pf *PidFile) error {
	return writePidFile(AgentPidPath(stateDir, key), pf)
}

// AgentRemovePidFile deletes an agent pidfile.
func AgentRemovePidFile(stateDir, key string) error {
	return removePidFile(AgentPidPath(stateDir, key))
}

// WriteAgentProvisioning writes one agent provisioning document atomically into
// the state dir (L2): the document jai_faust assembles for the agent it launches,
// handed to the child via FAUST_PROVISIONING. It is the only file jai_faust writes
// for a launch — never another harness's configuration file.
func WriteAgentProvisioning(stateDir, key string, data []byte) error {
	if err := os.MkdirAll(AgentsDir(stateDir), 0o755); err != nil {
		return err
	}
	return atomicfs.Write(AgentProvisioningPath(stateDir, key), data, 0o644, nil)
}

// RemoveAgentProvisioning deletes an agent provisioning document; an absent
// file is not an error.
func RemoveAgentProvisioning(stateDir, key string) error {
	err := os.Remove(AgentProvisioningPath(stateDir, key))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ── resolution + fingerprint ──────────────────────────────────────────────

// Options locates everything a runtime operation needs.
type Options struct {
	RepoRoot string            // resolved absolute repo root
	StateDir string            // --state dir (or the machine default)
	Vars     map[string]string // resolved ${VAR} values (SPEC §3.4)
}

// Resolved is one service with every ${VAR} expanded.
type Resolved struct {
	Name string
	Cmd  string
	Cwd  string
	Env  map[string]string
}

// Resolve expands ${VAR} in the service's cwd and env values (REPO_ROOT is
// provided by the caller's Vars map). Unresolved names are an error: up
// cannot run what it cannot locate.
func Resolve(svc manifest.Service, o Options) (*Resolved, error) {
	r := &Resolved{Name: svc.Name, Cmd: svc.Cmd}
	cwd := svc.Cwd
	if cwd == "" {
		cwd = "."
	}
	resolved, unresolved := manifest.ResolveVars(cwd, o.Vars)
	if len(unresolved) > 0 {
		return nil, fmt.Errorf("services.%s.cwd: unresolved ${%s}", svc.Name, strings.Join(unresolved, ", ${"))
	}
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(o.RepoRoot, resolved)
	}
	r.Cwd = resolved
	r.Env = make(map[string]string, len(svc.Env))
	for k, v := range svc.Env {
		ev, un := manifest.ResolveVars(v, o.Vars)
		if len(un) > 0 {
			return nil, fmt.Errorf("services.%s.env.%s: unresolved ${%s}", svc.Name, k, strings.Join(un, ", ${"))
		}
		r.Env[k] = ev
	}
	return r, nil
}

// Fingerprint is the sha256 hex digest of the service's effective definition
// (cmd, resolved cwd, resolved env), JSON-encoded with sorted map keys: the
// command fingerprint of invariant 11. It changes when any of those change,
// which is exactly when a running child must not be trusted as "matching".
func Fingerprint(r *Resolved) string {
	doc := struct {
		Cmd string            `json:"cmd"`
		Cwd string            `json:"cwd"`
		Env map[string]string `json:"env"`
	}{r.Cmd, r.Cwd, r.Env}
	b, err := json.Marshal(doc)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ── liveness ──────────────────────────────────────────────────────────────

// Alive reports whether pid currently exists (kill -0). EPERM means the
// process exists but is owned by another user: still alive.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// IdentityVerified checks that pid really runs the recorded cmd string
// (ps -p <pid> -o args= must contain it). This is the pid-reuse guard that
// precedes any signal: a recycled pid runs something else, and jai_faust never
// signals what it cannot identify. Spawning ps is allowed here because down
// is a write/execute command (invariant 9 covers reads only).
func IdentityVerified(pid int, cmd string) bool {
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "args=").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), cmd)
}

// groupAlive reports whether any process still exists in the process group
// led by pgid (kill -0 against the group). EPERM means the group exists but
// is owned by another user: still alive.
func groupAlive(pgid int) bool {
	err := syscall.Kill(-pgid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// ── spawn ─────────────────────────────────────────────────────────────────

// Handle is a started child: the pidfile fields plus a Done channel closed
// when the process exits (reaped by jai_faust while it lives).
type Handle struct {
	PID    int
	FP     string
	Done   <-chan struct{}
	LogStd string
	LogErr string
	Cmd    string
}

// Start forks the service's cmd verbatim via sh -c as a detached child
// (setsid), wires stdout/stderr to per-service log files in the state dir,
// and writes the pidfile. On any failure after spawn the child is killed
// and the logs removed: up never leaves an orphan behind a failure (v2
// acceptance criterion 1).
func Start(svc manifest.Service, o Options) (*Handle, error) {
	r, err := Resolve(svc, o)
	if err != nil {
		return nil, err
	}
	fp := Fingerprint(r)
	key := Key(o.RepoRoot, svc.Name)
	if err := os.MkdirAll(ServicesDir(o.StateDir), 0o755); err != nil {
		return nil, err
	}
	logStd := LogPath(o.StateDir, key, "stdout")
	logErr := LogPath(o.StateDir, key, "stderr")
	fStd, err := os.OpenFile(logStd, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("cannot open stdout log %s: %w", logStd, err)
	}
	fErr, err := os.OpenFile(logErr, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fStd.Close()
		os.Remove(logStd)
		return nil, fmt.Errorf("cannot open stderr log %s: %w", logErr, err)
	}

	// The service env overrides the inherited environment for its keys.
	override := make(map[string]bool, len(r.Env))
	for k := range r.Env {
		override[k] = true
	}
	env := make([]string, 0, len(os.Environ())+len(r.Env))
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if !override[k] {
			env = append(env, e)
		}
	}
	keys := make([]string, 0, len(r.Env))
	for k := range r.Env {
		keys = append(keys, k)
	}
	// Sorted for determinism of the child environment.
	sortStrings(keys)
	for _, k := range keys {
		env = append(env, k+"="+r.Env[k])
	}

	cmd := exec.Command("sh", "-c", svc.Cmd) // invariant 11: sh runs the manifest's own cmd string, verbatim, once
	cmd.Dir = r.Cwd
	cmd.Env = env
	cmd.Stdout = fStd
	cmd.Stderr = fErr
	// nil Stdin connects the child to the null device: a background service
	// must never wait on a TTY.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // detached: no controlling terminal, own process group
	if err := cmd.Start(); err != nil {
		fStd.Close()
		fErr.Close()
		os.Remove(logStd)
		os.Remove(logErr)
		return nil, fmt.Errorf("cannot start service %s: %w", svc.Name, err)
	}

	done := make(chan struct{})
	go func() {
		_ = cmd.Wait() // reaps the child so jai_faust never leaves a zombie behind
		fStd.Close()
		fErr.Close()
		close(done)
	}()

	pf := &PidFile{PID: cmd.Process.Pid, Fingerprint: fp, Cmd: svc.Cmd}
	if err := WritePidFile(o.StateDir, key, pf); err != nil {
		killChild(cmd, done)
		return nil, fmt.Errorf("cannot write pidfile for %s: %w", svc.Name, err)
	}
	return &Handle{
		PID:    cmd.Process.Pid,
		FP:     fp,
		Done:   done,
		LogStd: logStd,
		LogErr: logErr,
		Cmd:    svc.Cmd,
	}, nil
}

func killChild(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd.Process != nil {
		cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
			return
		case <-time.After(2 * time.Second):
			cmd.Process.Signal(syscall.SIGKILL)
			<-done
		}
	}
}

// ── agent spawn (v5 provisioning, W4a) ────────────────────────────────────

// ResolveAgent expands ${VAR} in an agent's cwd and env values, exactly like
// Resolve does for a service: the cwd becomes an absolute path under the repo
// root and the env values are resolved, while the cmd string stays verbatim
// (invariant 11: sh runs the manifest's own cmd string, once). Unresolved
// ${VAR} names are an error: launch cannot run what it cannot locate.
func ResolveAgent(ag manifest.AgentDecl, o Options) (*Resolved, error) {
	r := &Resolved{Name: ag.Name, Cmd: ag.Cmd}
	cwd := ag.Cwd
	if cwd == "" {
		cwd = "."
	}
	resolved, unresolved := manifest.ResolveVars(cwd, o.Vars)
	if len(unresolved) > 0 {
		return nil, fmt.Errorf("tooling.agents[%s].cwd: unresolved ${%s}", ag.Name, strings.Join(unresolved, ", ${"))
	}
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(o.RepoRoot, resolved)
	}
	r.Cwd = resolved
	r.Env = make(map[string]string, len(ag.Env))
	for k, v := range ag.Env {
		ev, un := manifest.ResolveVars(v, o.Vars)
		if len(un) > 0 {
			return nil, fmt.Errorf("tooling.agents[%s].env.%s: unresolved ${%s}", ag.Name, k, strings.Join(un, ", ${"))
		}
		r.Env[k] = ev
	}
	return r, nil
}

// StartAgent forks a declared agent's cmd verbatim via sh -c (invariant 11) as a
// detached child (setsid), wires stdout/stderr to per-agent log files in the
// state dir, passes the provisioning document path to the child through
// FAUST_PROVISIONING (L2), and writes the pidfile carrying the agent capability
// fingerprint. On any failure after spawn the child is killed and the logs and
// pidfile removed: launch never leaves an orphan behind a failure. The caller
// owns the provisioning document (written before the call, removed on failure).
func StartAgent(ag manifest.AgentDecl, o Options, fingerprint, provisioningPath string) (*Handle, error) {
	r, err := ResolveAgent(ag, o)
	if err != nil {
		return nil, err
	}
	key := AgentKey(o.RepoRoot, ag.Name)
	if err := os.MkdirAll(AgentsDir(o.StateDir), 0o755); err != nil {
		return nil, err
	}
	logStd := AgentLogPath(o.StateDir, key, "stdout")
	logErr := AgentLogPath(o.StateDir, key, "stderr")
	fStd, err := os.OpenFile(logStd, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("cannot open stdout log %s: %w", logStd, err)
	}
	fErr, err := os.OpenFile(logErr, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fStd.Close()
		os.Remove(logStd)
		return nil, fmt.Errorf("cannot open stderr log %s: %w", logErr, err)
	}

	// The agent env overrides the inherited environment for its keys, and
	// FAUST_PROVISIONING is always set by jai_faust to the document path (L2).
	override := make(map[string]bool, len(r.Env)+1)
	for k := range r.Env {
		override[k] = true
	}
	override["FAUST_PROVISIONING"] = true
	env := make([]string, 0, len(os.Environ())+len(r.Env)+1)
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if !override[k] {
			env = append(env, e)
		}
	}
	keys := make([]string, 0, len(r.Env))
	for k := range r.Env {
		keys = append(keys, k)
	}
	// Sorted for determinism of the child environment.
	sortStrings(keys)
	for _, k := range keys {
		env = append(env, k+"="+r.Env[k])
	}
	env = append(env, "FAUST_PROVISIONING="+provisioningPath)

	cmd := exec.Command("sh", "-c", ag.Cmd) // invariant 11: sh runs the manifest's own cmd string, verbatim, once
	cmd.Dir = r.Cwd
	cmd.Env = env
	cmd.Stdout = fStd
	cmd.Stderr = fErr
	// nil Stdin connects the child to the null device: a launched agent must
	// never wait on a TTY.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // detached: no controlling terminal, own process group
	if err := cmd.Start(); err != nil {
		fStd.Close()
		fErr.Close()
		os.Remove(logStd)
		os.Remove(logErr)
		return nil, fmt.Errorf("cannot start agent %s: %w", ag.Name, err)
	}

	done := make(chan struct{})
	go func() {
		_ = cmd.Wait() // reaps the child so jai_faust never leaves a zombie behind
		fStd.Close()
		fErr.Close()
		close(done)
	}()

	pf := &PidFile{PID: cmd.Process.Pid, Fingerprint: fingerprint, Cmd: ag.Cmd}
	if err := AgentWritePidFile(o.StateDir, key, pf); err != nil {
		killChild(cmd, done)
		os.Remove(logStd)
		os.Remove(logErr)
		return nil, fmt.Errorf("cannot write pidfile for agent %s: %w", ag.Name, err)
	}
	return &Handle{
		PID:    cmd.Process.Pid,
		FP:     fingerprint,
		Done:   done,
		LogStd: logStd,
		LogErr: logErr,
		Cmd:    ag.Cmd,
	}, nil
}

// ── job spawn (v5 provisioning, W4b) ──────────────────────────────────────

// ResolveJob expands ${VAR} in a job's cwd and env values, exactly like
// ResolveAgent does for an agent: the cwd becomes an absolute path under the
// repo root and the env values are resolved, while the cmd string stays
// verbatim (invariant 11: sh runs the manifest's own cmd string, once).
// Unresolved ${VAR} names are an error: job cannot run what it cannot locate.
func ResolveJob(j manifest.Job, o Options) (*Resolved, error) {
	r := &Resolved{Name: j.ID, Cmd: j.Cmd}
	cwd := j.Cwd
	if cwd == "" {
		cwd = "."
	}
	resolved, unresolved := manifest.ResolveVars(cwd, o.Vars)
	if len(unresolved) > 0 {
		return nil, fmt.Errorf("jobs.%s.cwd: unresolved ${%s}", j.ID, strings.Join(unresolved, ", ${"))
	}
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(o.RepoRoot, resolved)
	}
	r.Cwd = resolved
	r.Env = make(map[string]string, len(j.Env))
	for k, v := range j.Env {
		ev, un := manifest.ResolveVars(v, o.Vars)
		if len(un) > 0 {
			return nil, fmt.Errorf("jobs.%s.env.%s: unresolved ${%s}", j.ID, k, strings.Join(un, ", ${"))
		}
		r.Env[k] = ev
	}
	return r, nil
}

// StartJob forks a declared job's cmd verbatim via sh -c (invariant 11) as a
// detached child (setsid), wires stdout/stderr to per-job log files in the
// state dir, and writes the pidfile carrying the job capability fingerprint.
// On any failure after spawn the child is killed and the logs and pidfile
// removed: job never leaves an orphan behind a failure. Jobs run on demand —
// no scheduler, no resident process; the pidfile is the handle (invariant 11).
func StartJob(j manifest.Job, o Options, fingerprint string) (*Handle, error) {
	r, err := ResolveJob(j, o)
	if err != nil {
		return nil, err
	}
	key := JobKey(o.RepoRoot, j.ID)
	if err := os.MkdirAll(JobsDir(o.StateDir), 0o755); err != nil {
		return nil, err
	}
	logStd := JobLogPath(o.StateDir, key, "stdout")
	logErr := JobLogPath(o.StateDir, key, "stderr")
	fStd, err := os.OpenFile(logStd, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("cannot open stdout log %s: %w", logStd, err)
	}
	fErr, err := os.OpenFile(logErr, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fStd.Close()
		os.Remove(logStd)
		return nil, fmt.Errorf("cannot open stderr log %s: %w", logErr, err)
	}

	// The job env overrides the inherited environment for its keys.
	override := make(map[string]bool, len(r.Env))
	for k := range r.Env {
		override[k] = true
	}
	env := make([]string, 0, len(os.Environ())+len(r.Env))
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if !override[k] {
			env = append(env, e)
		}
	}
	keys := make([]string, 0, len(r.Env))
	for k := range r.Env {
		keys = append(keys, k)
	}
	// Sorted for determinism of the child environment.
	sortStrings(keys)
	for _, k := range keys {
		env = append(env, k+"="+r.Env[k])
	}

	cmd := exec.Command("sh", "-c", j.Cmd) // invariant 11: sh runs the manifest's own cmd string, verbatim, once
	cmd.Dir = r.Cwd
	cmd.Env = env
	cmd.Stdout = fStd
	cmd.Stderr = fErr
	// nil Stdin connects the child to the null device: a background job must
	// never wait on a TTY.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // detached: no controlling terminal, own process group
	if err := cmd.Start(); err != nil {
		fStd.Close()
		fErr.Close()
		os.Remove(logStd)
		os.Remove(logErr)
		return nil, fmt.Errorf("cannot start job %s: %w", j.ID, err)
	}

	done := make(chan struct{})
	go func() {
		_ = cmd.Wait() // reaps the child so jai_faust never leaves a zombie behind
		fStd.Close()
		fErr.Close()
		close(done)
	}()

	pf := &PidFile{PID: cmd.Process.Pid, Fingerprint: fingerprint, Cmd: j.Cmd}
	if err := JobWritePidFile(o.StateDir, key, pf); err != nil {
		killChild(cmd, done)
		os.Remove(logStd)
		os.Remove(logErr)
		return nil, fmt.Errorf("cannot write pidfile for job %s: %w", j.ID, err)
	}
	return &Handle{
		PID:    cmd.Process.Pid,
		FP:     fingerprint,
		Done:   done,
		LogStd: logStd,
		LogErr: logErr,
		Cmd:    j.Cmd,
	}, nil
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ── readiness probes (SPEC §3.3) ──────────────────────────────────────────

// logSize returns the size in bytes of a log stream file, or 0 if the file
// does not exist. Used by the check_input output-liveness gate.
func logSize(stateDir, key, stream string) int64 {
	info, err := os.Stat(LogPath(stateDir, key, stream))
	if err != nil {
		return 0
	}
	return info.Size()
}

// CheckInputActed reports whether a service with check_input:true has acted:
// its stdout or stderr log has received at least 1 byte since spawn. Logs
// are truncated at spawn (os.O_TRUNC), so any byte present is a byte since
// spawn. Services without check_input always pass (behavior unchanged).
func CheckInputActed(svc manifest.Service, o Options) bool {
	if !svc.CheckInput {
		return true
	}
	key := Key(o.RepoRoot, svc.Name)
	return logSize(o.StateDir, key, "stdout")+logSize(o.StateDir, key, "stderr") > 0
}

// ProbeResult is the outcome of one readiness check, reported in the
// envelope ("the probe that decided it", v2 acceptance criterion 6).
type ProbeResult struct {
	Type   string `json:"type"` // port | http | log | check_input
	Ready  bool   `json:"ready"`
	Detail string `json:"detail,omitempty"`
}

// ProbeOnce runs the service's declared probe a single time (status).
// When the service declares check_input:true, the output-liveness gate is
// checked first: if no byte has been produced on stdout or stderr since
// spawn, the probe fails with type "check_input" and the service is not
// ready, regardless of the declared probe's outcome.
func ProbeOnce(svc manifest.Service, o Options) ProbeResult {
	// check_input output-liveness gate (T44/S11).
	if svc.CheckInput && !CheckInputActed(svc, o) {
		return ProbeResult{
			Type:   "check_input",
			Detail: "no output on stdout or stderr since spawn",
		}
	}

	d := svc.Readiness
	switch {
	case d.Port != nil:
		err := dialPort(*d.Port, time.Second)
		if err != nil {
			return ProbeResult{Type: "port", Detail: fmt.Sprintf("TCP connect to 127.0.0.1:%d failed: %v", *d.Port, err)}
		}
		return ProbeResult{Type: "port", Ready: true}
	case d.HTTP != nil:
		return probeHTTP(d.HTTP)
	case d.Log != nil:
		key := Key(o.RepoRoot, svc.Name)
		return probeLog(svc, o, key)
	}
	return ProbeResult{Detail: "service declares no readiness probe"}
}

// ProbeWait polls the declared probe until deadline. It also watches the
// started child's Done channel: a child that exits before readiness is a
// crash, not a timeout (v2 acceptance criterion 1).
func ProbeWait(svc manifest.Service, o Options, deadline time.Time, h *Handle) ProbeResult {
	const pollInterval = 200 * time.Millisecond
	var last ProbeResult
	for {
		select {
		case <-h.Done:
			return ProbeResult{Type: probeType(svc), Detail: "service exited before readiness"}
		default:
		}
		last = ProbeOnce(svc, o)
		if last.Ready {
			return last
		}
		if !time.Now().Before(deadline) {
			return last
		}
		time.Sleep(pollInterval)
	}
}

func probeType(svc manifest.Service) string {
	switch {
	case svc.Readiness.Port != nil:
		return "port"
	case svc.Readiness.HTTP != nil:
		return "http"
	case svc.Readiness.Log != nil:
		return "log"
	}
	return ""
}

func dialPort(port int, timeout time.Duration) error {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), timeout)
	if err != nil {
		return err
	}
	conn.Close()
	return nil
}

func probeHTTP(p *manifest.HTTPProbe) ProbeResult {
	expect := p.ExpectStatus
	if len(expect) == 0 {
		// SPEC §3.3 default: 200-399.
		expect = []any{"200-399"}
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(p.URL)
	if err != nil {
		return ProbeResult{Type: "http", Detail: fmt.Sprintf("GET %s failed: %v", p.URL, err)}
	}
	defer resp.Body.Close()
	for _, e := range expect {
		if statusMatches(e, resp.StatusCode) {
			return ProbeResult{Type: "http", Ready: true}
		}
	}
	return ProbeResult{Type: "http", Detail: fmt.Sprintf("GET %s returned %d, not in expected set", p.URL, resp.StatusCode)}
}

// statusMatches accepts an exact code (int, float64 from JSON, or numeric
// string) or a "lo-hi" range string (SPEC §3.3: expect_status is a list of
// ranges or codes).
func statusMatches(expected any, actual int) bool {
	switch v := expected.(type) {
	case int:
		return v == actual
	case float64:
		return int(v) == actual
	case string:
		if lo, hi, ok := strings.Cut(v, "-"); ok {
			l, e1 := strconv.Atoi(strings.TrimSpace(lo))
			h, e2 := strconv.Atoi(strings.TrimSpace(hi))
			if e1 == nil && e2 == nil {
				return actual >= l && actual <= h
			}
		}
		n, err := strconv.Atoi(v)
		return err == nil && n == actual
	}
	return false
}

func probeLog(svc manifest.Service, o Options, key string) ProbeResult {
	d := svc.Readiness.Log
	re, err := regexp.Compile(d.Pattern)
	if err != nil {
		return ProbeResult{Type: "log", Detail: fmt.Sprintf("invalid readiness pattern %q: %v", d.Pattern, err)}
	}
	stream := d.Stream
	if stream == "" {
		stream = "stdout"
	}
	data, err := os.ReadFile(LogPath(o.StateDir, key, stream))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ProbeResult{Type: "log", Detail: fmt.Sprintf("no %s log yet", stream)}
		}
		return ProbeResult{Type: "log", Detail: err.Error()}
	}
	for _, line := range strings.Split(string(data), "\n") {
		if re.MatchString(line) {
			return ProbeResult{Type: "log", Ready: true}
		}
	}
	return ProbeResult{Type: "log", Detail: fmt.Sprintf("no line matching %q on %s yet", d.Pattern, stream)}
}

// ── stop ──────────────────────────────────────────────────────────────────

// StopAction is what one down attempt did to one service.
type StopAction string

const (
	StopStopped        StopAction = "stopped"         // signalled and reaped
	StopAlreadyStopped StopAction = "already_stopped" // no pidfile, or dead pid
	StopNotSignalled   StopAction = "not_signalled"   // fingerprint mismatch: pid reuse protection
)

// StopResult reports one stop attempt.
type StopResult struct {
	Action StopAction
	PID    int
	Detail string
}

// Stop stops one service: it reads the pidfile, refuses to signal a pid
// whose recorded command fingerprint does not match the current manifest
// (v2 acceptance criterion 4: pid reuse protection), signals the service's
// whole process group, waits timeout, then escalates to SIGKILL on the
// group. A stale pidfile (dead pid) is removed and reported as
// already_stopped; a group that is already gone (ESRCH) is a successful
// stop, not an error.
//
// Why group signalling is safe after the gates: Start spawns through a
// shell with Setsid, so the recorded pid leads its own session and process
// group, and every descendant the service forks (the compiled binary under
// `go run`, a backgrounded `sleep`) inherits that group. A process group id
// equals its leader's pid, so -<pid> can only name a group led by the
// verified process; the fingerprint check plus IdentityVerified above prove
// that pid runs this service's recorded command before any signal is sent.
// The honest limit (SPEC §3.3): a process that setsid's itself away leaves
// the group and is out of reach.
func Stop(stateDir, key string, currentFP string, sig syscall.Signal, timeout time.Duration) StopResult {
	pf, err := ReadPidFile(stateDir, key)
	if err != nil {
		return StopResult{Action: StopNotSignalled, Detail: "cannot read pidfile: " + err.Error()}
	}
	if pf == nil {
		return StopResult{Action: StopAlreadyStopped}
	}
	if !Alive(pf.PID) {
		// Dead pid: stale handle, safe to remove.
		RemovePidFile(stateDir, key)
		return StopResult{Action: StopAlreadyStopped, PID: pf.PID, Detail: "pid was already dead; stale pidfile removed"}
	}
	if pf.Fingerprint != currentFP {
		// The manifest's command changed since this child started. Signalling
		// is refused: the pid may have been reused, and jai_faust never signals a
		// process whose fingerprint does not match (criterion 4).
		return StopResult{
			Action: StopNotSignalled,
			PID:    pf.PID,
			Detail: "recorded command fingerprint does not match the manifest; process not signalled (pid reuse protection)",
		}
	}
	if !IdentityVerified(pf.PID, pf.Cmd) {
		// Fingerprint matches but the pid does not run the recorded command:
		// the pid was reused. Never signal.
		return StopResult{
			Action: StopNotSignalled,
			PID:    pf.PID,
			Detail: fmt.Sprintf("pid %d does not run the recorded command; not signalled (pid reuse protection)", pf.PID),
		}
	}
	// The guards above passed: this pid runs the recorded command. Signal
	// the whole group through the one group-kill helper (the same helper the
	// runtime's readiness-failure cleanup calls for a child it just started).
	return KillGroup(stateDir, key, pf.PID, sig, timeout)
}

// KillGroup is the group-kill tail of Stop, extracted so the group kill
// lives in ONE place: signal the whole process group led by pid
// (kill -pgid), wait for the group to drain, then escalate to SIGKILL on
// timeout. On a drained group the pidfile at stateDir/key is removed; an
// already-gone group (ESRCH) is a successful stop, not an error. The group
// is the unit of liveness, not the leader: the leader may exit while a
// descendant that ignores the signal is still in the group.
//
// KillGroup carries NO pid-reuse guards — those live in Stop, before this
// helper is reached. Callers that signal a pid they cannot vouch for (a pid
// read from a stale pidfile) must go through Stop; callers that just
// started the child themselves (the runtime's readiness-failure cleanup) may
// call KillGroup directly, because pid reuse is impossible there and Stop's
// IdentityVerified guard would refuse a legitimate kill — an exec-ing child
// no longer runs its recorded cmd.
func KillGroup(stateDir, key string, pid int, sig syscall.Signal, timeout time.Duration) StopResult {
	if err := syscall.Kill(-pid, sig); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			// The whole group is gone: a successful stop, not an error.
			RemovePidFile(stateDir, key)
			return StopResult{Action: StopAlreadyStopped, PID: pid, Detail: "process group was already gone; stale pidfile removed"}
		}
		return StopResult{Action: StopNotSignalled, PID: pid, Detail: fmt.Sprintf("cannot send %s to process group %d: %v", sig, pid, err)}
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !groupAlive(pid) {
			RemovePidFile(stateDir, key)
			return StopResult{Action: StopStopped, PID: pid}
		}
		time.Sleep(100 * time.Millisecond)
	}
	syscall.Kill(-pid, syscall.SIGKILL)
	killDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(killDeadline) {
		if !groupAlive(pid) {
			RemovePidFile(stateDir, key)
			return StopResult{Action: StopStopped, PID: pid, Detail: "escalated to SIGKILL after timeout"}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return StopResult{Action: StopNotSignalled, PID: pid, Detail: fmt.Sprintf("process group %d survived SIGKILL", pid)}
}

// ── status inspection ─────────────────────────────────────────────────────

// InspectState is one of the four states of v2 acceptance criterion 6.
type InspectState string

const (
	StateReady    InspectState = "ready"
	StateStarting InspectState = "starting"
	StateFailed   InspectState = "failed"
	StateStopped  InspectState = "stopped"
)

// InspectResult is the status of one service.
type InspectResult struct {
	Name        string       `json:"name"`
	State       InspectState `json:"state"`
	PID         int          `json:"pid,omitempty"`
	Fingerprint string       `json:"fingerprint,omitempty"`
	Probe       *ProbeResult `json:"probe,omitempty"`
	Detail      string       `json:"detail,omitempty"`
}

// Inspect reads the state dir and probes one service. It is a pure read: it
// spawns nothing and never removes a pidfile (status does not write; a stale
// pidfile is cleaned by the next up/down). currentFP is the fingerprint the
// manifest currently resolves to; "" skips the fingerprint comparison.
func Inspect(svc manifest.Service, o Options, currentFP string) InspectResult {
	res := InspectResult{Name: svc.Name, State: StateStopped}
	key := Key(o.RepoRoot, svc.Name)
	pf, err := ReadPidFile(o.StateDir, key)
	if err != nil {
		res.State = StateFailed
		res.Detail = "cannot read pidfile: " + err.Error()
		return res
	}
	if pf == nil {
		return res
	}
	res.PID = pf.PID
	res.Fingerprint = pf.Fingerprint
	if !Alive(pf.PID) {
		res.Detail = "pidfile present but the process is gone"
		return res
	}
	if currentFP != "" && pf.Fingerprint != currentFP {
		res.State = StateFailed
		res.Detail = "recorded command fingerprint does not match the manifest"
		return res
	}
	probe := ProbeOnce(svc, o)
	res.Probe = &probe
	if probe.Ready {
		res.State = StateReady
	} else {
		res.State = StateStarting
	}
	return res
}

// DefaultUpTimeout is the default --timeout for up: the readiness budget in
// seconds when the flag is absent. SPEC §4.3 lists --timeout without a
// default; 30s is recorded as the resolved value in T34.
const DefaultUpTimeout = 30 * time.Second

// DefaultStopTimeout is the fallback stop.timeout_s when a service declares
// none (SPEC §3.3 default: 10).
const DefaultStopTimeout = 10 * time.Second

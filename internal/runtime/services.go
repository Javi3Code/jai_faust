package runtime

// up / down / status manage the declared services of jai_faust.yml (T34/S10,
// SPEC §4.3 rows). No daemon and no supervisor (invariant 11): up forks
// detached children via sh -c, tracks each with a pidfile + command
// fingerprint in the state dir, waits for the declared readiness probe, and
// returns. Nothing stays resident.
//
// Grants are v4 (T37, invariant 7): up consults grants.yml before any
// effect — a missing/mismatched service grant, or a declared setup validation
// command set that is not granted as the capability `setup/validation`
// (T78/S41), exits 5 with no spawn, no pidfile and no command executed.
// --dry-run needs no grant: it prints what would happen and starts nothing.
//
// Idempotency (invariant 5, SPEC §4.3/§4.5):
//   - up: a service already running with the same command fingerprint is
//     left alone, not restarted, not duplicated; second run exits 0 with
//     action already_running and changed:false.
//   - down: stopping an already-stopped service exits 0 with changed:false;
//     repeated down converges.
//   - status: pure read of the state dir; repeat is identical.
//
// Exit codes (SPEC §4.4): 0 ok (including converged no-ops), 1 usage,
// 2 config_invalid (manifest gate, unresolved ${VAR}), 3 not_found (unknown
// service name), 4 external_failure (spawn failure, crash before readiness,
// readiness timeout — the failed child is killed, no orphan).

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/index"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/runtime/service"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// runtimeOpts builds the service.Options for a runtime command: the state
// dir from --state (or the machine default) and the ${VAR} resolution map
// built exactly like validate builds it (whitelist + REPO_ROOT).
func runtimeOpts(f Flags, repoRoot string) (service.Options, error) {
	stateDir := f.State
	if stateDir == "" {
		stateDir = index.StateDir()
	}
	allowed, err := manifest.LoadWhitelist(f.Config)
	if err != nil {
		return service.Options{}, fmt.Errorf("machine config: %w", err)
	}
	vars := make(map[string]string, len(allowed)+1)
	for name := range allowed {
		if name == "REPO_ROOT" {
			continue
		}
		if v, ok := os.LookupEnv(name); ok {
			vars[name] = v
		}
	}
	vars["REPO_ROOT"] = repoRoot
	return service.Options{RepoRoot: repoRoot, StateDir: stateDir, Vars: vars}, nil
}

// selectServices resolves the positional service names (or --all) against
// the manifest. Unknown names are not_found (exit 3): services are addressed
// by name, never by position ("No indices as identity").
func selectServices(m *manifest.Manifest, names []string, all bool) ([]manifest.Service, error) {
	if all || len(names) == 0 {
		// SPEC is silent on the no-argument form; recorded resolution (T34):
		// bare up/down act on every declared service, --all is the explicit
		// spelling of the same set.
		return m.Services, nil
	}
	var out []manifest.Service
	for _, name := range names {
		found := false
		for _, svc := range m.Services {
			if svc.Name == name {
				out = append(out, svc)
				found = true
				break
			}
		}
		if !found {
			return nil, &NotFoundError{Msg: fmt.Sprintf("service %q is not declared in jai_faust.yml", name)}
		}
	}
	return out, nil
}

// ── data shapes ───────────────────────────────────────────────────────────

type upServiceData struct {
	Name        string               `json:"name"`
	Action      string               `json:"action"` // started|already_running|would_start|would_be_left_alone
	PID         int                  `json:"pid,omitempty"`
	Fingerprint string               `json:"fingerprint,omitempty"`
	Probe       *service.ProbeResult `json:"probe,omitempty"`
}

type upData struct {
	Path          string          `json:"path"`
	Services      []upServiceData `json:"services"`
	Changed       bool            `json:"changed"`
	DryRun        bool            `json:"dry_run,omitempty"`
	SetupCommands []string        `json:"setup_commands,omitempty"` // validation_commands from setup section, if present
}

type downServiceData struct {
	Name   string `json:"name"`
	Action string `json:"action"` // stopped|already_stopped|not_signalled|would_stop|would_be_already_stopped
	PID    int    `json:"pid,omitempty"`
}

type downData struct {
	Path     string            `json:"path"`
	Services []downServiceData `json:"services"`
	Changed  bool              `json:"changed"`
	DryRun   bool              `json:"dry_run,omitempty"`
}

type statusData struct {
	Path     string                  `json:"path"`
	Services []service.InspectResult `json:"services"`
}

// ── up ────────────────────────────────────────────────────────────────────

// Up runs one `jai_faust up [service...]` invocation against the Host.
func Up(h Host, positional []string) int {
	f := h.Flags()
	stdout := h.Stdout()
	if f.RtFollow && (f.JSON || f.DryRun) {
		return h.Usage("flags --follow and --json (or --dry-run) are mutually exclusive: --follow streams logs to stdout", "up")
	}
	ld, code := h.LoadManifest("up")
	if code != 0 {
		return code
	}
	svcs, err := selectServices(ld.Manifest, positional[1:], f.RtAll)
	if err != nil {
		return h.MutationError("up", ld, err)
	}
	opts, err := runtimeOpts(f, ld.RepoRoot)
	if err != nil {
		return runtimeConfigInvalid(h, "up", err)
	}
	timeout := service.DefaultUpTimeout
	if f.RtTimeout > 0 {
		timeout = time.Duration(f.RtTimeout) * time.Second
	}

	// Grant check (v4, invariant 7): verify all services are granted before spawning.
	// Missing/mismatched grant → exit 5, no spawn (fail-closed).
	if !f.DryRun {
		if code := checkServiceGrants(h, ld, svcs); code != 0 {
			return code
		}
		// T78/S42: the declared setup validation command set is a capability
		// (setup/validation). It is resolved and checked before the first
		// service starts, so a denied run has no effect at all: no service
		// started, no pidfile, no command executed.
		if code := checkSetupValidationGrant(h, ld.Manifest); code != 0 {
			return code
		}
	}

	data := upData{Path: ld.ManifestPath, Services: []upServiceData{}, DryRun: f.DryRun}
	var warnings []string
	var handles []*service.Handle

	for _, svc := range svcs {
		resolved, rerr := service.Resolve(svc, opts)
		if rerr != nil {
			return runtimeConfigInvalid(h, "up", rerr)
		}
		fp := service.Fingerprint(resolved)
		key := service.Key(opts.RepoRoot, svc.Name)

		pf, perr := service.ReadPidFile(opts.StateDir, key)
		if perr != nil {
			return runtimeExternal(h, "up", fmt.Sprintf("service %s: %v", svc.Name, perr), false)
		}
		if pf != nil {
			if service.Alive(pf.PID) {
				if pf.Fingerprint == fp {
					// Invariant 5: a matching running service is left alone,
					// not restarted, not duplicated.
					data.Services = append(data.Services, upServiceData{
						Name: svc.Name, Action: "already_running", PID: pf.PID, Fingerprint: fp,
					})
					continue
				}
				// The manifest's command changed under a running child. Faust
				// never signals a pid whose fingerprint does not match, so the
				// old child is left running and reported; the new child starts
				// and the pidfile is replaced.
				warnings = append(warnings, fmt.Sprintf(
					"service %s: running process pid %d has a different command fingerprint and was not signalled (pid reuse protection); terminate it manually if it is still wanted",
					svc.Name, pf.PID))
			} else {
				service.RemovePidFile(opts.StateDir, key)
			}
		}

		if f.DryRun {
			action := "would_start"
			if pf != nil && service.Alive(pf.PID) && pf.Fingerprint == fp {
				action = "would_be_left_alone"
			}
			data.Services = append(data.Services, upServiceData{Name: svc.Name, Action: action})
			continue
		}

		hnd, serr := service.Start(svc, opts)
		if serr != nil {
			return runtimeExternal(h, "up", fmt.Sprintf("service %s: %v", svc.Name, serr), false)
		}
		handles = append(handles, hnd)

		probe := service.ProbeWait(svc, opts, time.Now().Add(timeout), hnd)
		if !probe.Ready {
			// No orphan (v2 acceptance criterion 1): kill the child's whole
			// process group and drop the pidfile before reporting.
			stopTimeout := service.DefaultStopTimeout
			if svc.Stop != nil && svc.Stop.TimeoutS != nil {
				stopTimeout = time.Duration(*svc.Stop.TimeoutS) * time.Second
			}
			killStarted(opts, key, hnd.PID, stopTimeout)
			service.RemovePidFile(opts.StateDir, key)
			retryable := !strings.Contains(probe.Detail, "exited before readiness")
			return runtimeExternal(h, "up",
				fmt.Sprintf("service %s not ready: %s", svc.Name, probe.Detail), retryable)
		}
		data.Services = append(data.Services, upServiceData{
			Name: svc.Name, Action: "started", PID: hnd.PID, Fingerprint: fp, Probe: &probe,
		})
		data.Changed = true
	}

	// ── Run validation_commands after services are ready (T40/S11) ─────────
	// The setup section's validation_commands run after all services are ready.
	// They are gated on the setup/validation capability (T78/S41), checked
	// fail-closed above before any effect; the gate is a no-op here when the
	// manifest declares none. Skip cleanly when the section is absent
	// (invariant: optional, additive).
	// Dry-run: include the commands in the envelope without executing.
	// Non-dry-run: execute each command via `sh -c`; any failure is exit 4.
	if ld.Manifest.Setup != nil && len(ld.Manifest.Setup.ValidationCommands) > 0 {
		if f.DryRun {
			data.SetupCommands = ld.Manifest.Setup.ValidationCommands
		} else {
			for i, cmd := range ld.Manifest.Setup.ValidationCommands {
				c := exec.Command("sh", "-c", cmd)
				c.Dir = ld.RepoRoot
				out, err := c.CombinedOutput()
				if err != nil {
					msg := fmt.Sprintf("setup validation_commands[%d] failed: %s", i, strings.TrimSpace(string(out)))
					return runtimeExternal(h, "up", msg, true)
				}
			}
			data.SetupCommands = ld.Manifest.Setup.ValidationCommands
		}
	}

	if f.DryRun {
		writeRuntimeSuccess(h, "up", data, warnings)
		return 0
	}
	if f.RtFollow {
		warnings = append(warnings, followLogs(handles, stdout)...)
	}
	writeRuntimeSuccess(h, "up", data, warnings)
	return 0
}

// killStarted terminates a child that failed readiness through the one
// group-kill helper: service.KillGroup signals the child's WHOLE process
// group (kill -pgid), waits for the group to drain and escalates to SIGKILL
// — the same group-kill `down` reaches through service.Stop
// (TestStopKillsGrandchildren pins it). The group-kill logic is NOT
// duplicated here.
//
// Unlike service.Stop, this path carries no pid-reuse guards (fingerprint,
// IdentityVerified): the child was started by THIS invocation milliseconds
// ago, so pid reuse is impossible — and the guards would refuse a
// legitimate kill, because an exec-ing child (`echo $$ > f; exec sleep 30`)
// no longer runs its recorded cmd. A service that spawns grandchildren and
// then fails readiness leaves no orphan (v2 acceptance criterion 1).
func killStarted(opts service.Options, key string, pid int, timeout time.Duration) {
	service.KillGroup(opts.StateDir, key, pid, syscall.SIGTERM, timeout)
}

// followLogs streams the started children's logs to stdout until every child
// exits (--follow, text mode only). It returns the warnings collected from
// log reads: a log that cannot be read is reported, never silent.
func followLogs(handles []*service.Handle, stdout io.Writer) []string {
	if len(handles) == 0 {
		return nil
	}
	stdOffsets := make([]int64, len(handles))
	errOffsets := make([]int64, len(handles))
	seen := map[string]bool{}
	var warnings []string
	warn := func(msg string) {
		if !seen[msg] {
			seen[msg] = true
			warnings = append(warnings, msg)
		}
	}
	for {
		allDone := true
		for i, h := range handles {
			select {
			case <-h.Done:
			default:
				allDone = false
			}
			b, err := tailRead(h.LogStd, stdOffsets[i])
			if err != nil {
				warn(fmt.Sprintf("cannot read stdout log %s: %v", h.LogStd, err))
			}
			stdOffsets[i] += int64(len(b))
			if len(b) > 0 {
				stdout.Write(b)
			}
			b, err = tailRead(h.LogErr, errOffsets[i])
			if err != nil {
				warn(fmt.Sprintf("cannot read stderr log %s: %v", h.LogErr, err))
			}
			errOffsets[i] += int64(len(b))
			if len(b) > 0 {
				stdout.Write(b)
			}
		}
		if allDone {
			// Final drain: BOTH streams, mirroring the per-handle loop —
			// bytes written after the last poll must not be lost (finding
			// 2.5). Read failures are warnings, never silent.
			warnings = append(warnings, drainLogs(handles, stdOffsets, errOffsets, stdout)...)
			return warnings
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// drainLogs reads the bytes each handle's logs gained since the recorded
// offsets and writes them to stdout. It drains BOTH streams: the final pass
// after the last poll must not drop the stderr bytes a child wrote just
// before exiting (finding 2.5). Log-read failures are returned as warnings,
// never silent.
func drainLogs(handles []*service.Handle, stdOffsets, errOffsets []int64, stdout io.Writer) []string {
	var warnings []string
	for i, h := range handles {
		b, err := tailRead(h.LogStd, stdOffsets[i])
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("cannot read stdout log %s: %v", h.LogStd, err))
		}
		if len(b) > 0 {
			stdout.Write(b)
		}
		b, err = tailRead(h.LogErr, errOffsets[i])
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("cannot read stderr log %s: %v", h.LogErr, err))
		}
		if len(b) > 0 {
			stdout.Write(b)
		}
	}
	return warnings
}

// tailRead reads the bytes of path from offset to EOF. A file that cannot be
// opened or seeked is an error the caller surfaces as a warning, never
// silence (finding 2.5: Seek failures used to be dropped).
func tailRead(path string, offset int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := f.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return []byte(b.String()), nil
}

// ── down ──────────────────────────────────────────────────────────────────

// Down runs one `jai_faust down [service...]` invocation against the Host.
func Down(h Host, positional []string) int {
	f := h.Flags()
	ld, code := h.LoadManifest("down")
	if code != 0 {
		return code
	}
	svcs, err := selectServices(ld.Manifest, positional[1:], f.RtAll)
	if err != nil {
		return h.MutationError("down", ld, err)
	}
	opts, err := runtimeOpts(f, ld.RepoRoot)
	if err != nil {
		return runtimeConfigInvalid(h, "down", err)
	}
	sig, serr := parseSignal(f.RtSignal)
	if serr != nil {
		return h.Usage(serr.Error(), "down")
	}

	data := downData{Path: ld.ManifestPath, Services: []downServiceData{}, DryRun: f.DryRun}
	var warnings []string

	for _, svc := range svcs {
		resolved, rerr := service.Resolve(svc, opts)
		if rerr != nil {
			return runtimeConfigInvalid(h, "down", rerr)
		}
		fp := service.Fingerprint(resolved)
		key := service.Key(opts.RepoRoot, svc.Name)
		timeout := service.DefaultStopTimeout
		if svc.Stop != nil && svc.Stop.TimeoutS != nil {
			timeout = time.Duration(*svc.Stop.TimeoutS) * time.Second
		}
		if f.RtTimeout > 0 {
			timeout = time.Duration(f.RtTimeout) * time.Second
		}

		pf, perr := service.ReadPidFile(opts.StateDir, key)
		if perr != nil {
			return runtimeExternal(h, "down", fmt.Sprintf("service %s: %v", svc.Name, perr), false)
		}
		running := pf != nil && service.Alive(pf.PID)

		if f.DryRun {
			action := "would_be_already_stopped"
			if running {
				action = "would_stop"
			}
			d := downServiceData{Name: svc.Name, Action: action}
			if pf != nil {
				d.PID = pf.PID
			}
			data.Services = append(data.Services, d)
			continue
		}

		if !running {
			// Converged: already stopped (a stale pidfile is cleaned up by
			// Stop when the pid is dead).
			if pf != nil {
				service.RemovePidFile(opts.StateDir, key)
			}
			data.Services = append(data.Services, downServiceData{Name: svc.Name, Action: "already_stopped"})
			continue
		}

		res := service.Stop(opts.StateDir, key, fp, sig, timeout)
		entry := downServiceData{Name: svc.Name, Action: string(res.Action), PID: res.PID}
		switch res.Action {
		case service.StopStopped:
			data.Changed = true
		case service.StopNotSignalled:
			warnings = append(warnings, fmt.Sprintf("service %s: %s", svc.Name, res.Detail))
		}
		if res.Detail != "" && res.Action == service.StopStopped {
			warnings = append(warnings, fmt.Sprintf("service %s: %s", svc.Name, res.Detail))
		}
		data.Services = append(data.Services, entry)
	}

	writeRuntimeSuccess(h, "down", data, warnings)
	return 0
}

// parseSignal maps the --signal value to a syscall signal. Empty yields the
// SPEC §3.3 default (SIGTERM).
func parseSignal(s string) (syscall.Signal, error) {
	if s == "" {
		return syscall.SIGTERM, nil
	}
	up := strings.ToUpper(strings.TrimPrefix(strings.ToUpper(s), "SIG"))
	switch up {
	case "TERM":
		return syscall.SIGTERM, nil
	case "KILL":
		return syscall.SIGKILL, nil
	case "INT":
		return syscall.SIGINT, nil
	case "HUP":
		return syscall.SIGHUP, nil
	case "QUIT":
		return syscall.SIGQUIT, nil
	case "USR1":
		return syscall.SIGUSR1, nil
	case "USR2":
		return syscall.SIGUSR2, nil
	}
	return 0, fmt.Errorf("down: --signal %q is not a supported signal (TERM, KILL, INT, HUP, QUIT, USR1, USR2, with or without the SIG prefix)", s)
}

// ── status ────────────────────────────────────────────────────────────────

// Status runs one `jai_faust status` invocation against the Host.
func Status(h Host, positional []string) int {
	f := h.Flags()
	stdout := h.Stdout()
	if len(positional) > 1 {
		return h.Usage("too many arguments: "+strings.Join(positional[1:], " "), "status")
	}
	if f.RtWatch != "" && f.JSON {
		return h.Usage("flags --watch and --json are mutually exclusive: --watch streams text status", "status")
	}
	ld, code := h.LoadManifest("status")
	if code != 0 {
		return code
	}
	opts, err := runtimeOpts(f, ld.RepoRoot)
	if err != nil {
		return runtimeConfigInvalid(h, "status", err)
	}

	svcs := ld.Manifest.Services
	if f.RtServiceName != "" {
		var found []manifest.Service
		for _, svc := range ld.Manifest.Services {
			if svc.Name == f.RtServiceName {
				found = append(found, svc)
			}
		}
		if len(found) == 0 {
			return h.MutationNotFound("status", fmt.Sprintf("service %q is not declared in jai_faust.yml", f.RtServiceName))
		}
		svcs = found
	}

	if f.RtWatch != "" {
		dur, derr := time.ParseDuration(f.RtWatch)
		if derr != nil || dur <= 0 {
			return h.Usage(fmt.Sprintf("status: --watch requires a positive duration, got %q", f.RtWatch), "status")
		}
		return watchStatus(h, ld.ManifestPath, opts, svcs, dur)
	}

	data := statusData{Path: ld.ManifestPath, Services: []service.InspectResult{}}
	for _, svc := range svcs {
		data.Services = append(data.Services, inspectOne(svc, opts))
	}
	if f.JSON {
		writeRuntimeSuccess(h, "status", data, nil)
		return 0
	}
	printStatusText(stdout, data)
	return 0
}

// inspectOne resolves the service's current fingerprint and inspects it. An
// unresolvable ${VAR} is not fatal for a read: the fingerprint comparison is
// skipped and reported.
func inspectOne(svc manifest.Service, opts service.Options) service.InspectResult {
	currentFP := ""
	if resolved, err := service.Resolve(svc, opts); err == nil {
		currentFP = service.Fingerprint(resolved)
	}
	return service.Inspect(svc, opts, currentFP)
}

func printStatusText(stdout io.Writer, data statusData) {
	if len(data.Services) == 0 {
		fmt.Fprintln(stdout, "no services declared")
		return
	}
	for _, s := range data.Services {
		line := fmt.Sprintf("%-20s %-9s", s.Name, string(s.State))
		if s.PID != 0 {
			line += fmt.Sprintf("pid %d", s.PID)
		}
		if s.Probe != nil && !s.Probe.Ready && s.Probe.Detail != "" {
			line += " (" + s.Probe.Detail + ")"
		}
		if s.Detail != "" {
			line += " (" + s.Detail + ")"
		}
		fmt.Fprintln(stdout, strings.TrimRight(line, " "))
	}
}

// watchStatus polls and prints the text status every dur until interrupted.
// It is a convenience surface for humans at a terminal; the non-interactive
// core (invariant 8) is the single-shot form.
func watchStatus(h Host, manifestPath string, opts service.Options, svcs []manifest.Service, dur time.Duration) int {
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(interrupt)
	for {
		data := statusData{Path: manifestPath, Services: []service.InspectResult{}}
		for _, svc := range svcs {
			data.Services = append(data.Services, inspectOne(svc, opts))
		}
		printStatusText(h.Stdout(), data)
		select {
		case <-interrupt:
			return 0
		case <-time.After(dur):
		}
	}
}

// ── shared reporting ──────────────────────────────────────────────────────

func writeRuntimeSuccess(h Host, cmdName string, data any, warnings []string) {
	f := h.Flags()
	stdout := h.Stdout()
	if f.JSON {
		WriteJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: true,
			Data: data, Warnings: NonNil(warnings), Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return
	}
	switch cmdName {
	case "up":
		d := data.(upData)
		for _, s := range d.Services {
			if f.DryRun {
				fmt.Fprintf(stdout, "%s: %s\n", s.Name, s.Action)
			} else {
				fmt.Fprintf(stdout, "%s: %s", s.Name, s.Action)
				if s.PID != 0 {
					fmt.Fprintf(stdout, " (pid %d)", s.PID)
				}
				fmt.Fprintln(stdout)
			}
		}
		for _, w := range warnings {
			fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		if !f.DryRun {
			fmt.Fprintf(stdout, "changed: %v\n", d.Changed)
		}
	case "down":
		d := data.(downData)
		for _, s := range d.Services {
			fmt.Fprintf(stdout, "%s: %s\n", s.Name, s.Action)
		}
		for _, w := range warnings {
			fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		fmt.Fprintf(stdout, "changed: %v\n", d.Changed)
	}
}

// runtimeConfigInvalid is exit 2 for runtime commands: the manifest is valid
// but the machine cannot resolve what it needs (unreadable machine config,
// unresolved ${VAR}).
func runtimeConfigInvalid(h Host, cmdName string, err error) int {
	return h.ManifestFailure(cmdName, &validate.Result{
		Violations: []manifest.Issue{{Code: "env_var_invalid", Message: err.Error()}},
	})
}

// grantsLoadRefusal is the exit-2 config_invalid refusal for a grants file
// the machine cannot load — the config-invalid path plan and session serve
// for the same failure (SPEC §5.1; cli's mcpGrantsLoadError): an unparseable
// or unreadable grants file is a named config error, never a per-capability
// "no grants" verdict that misreports the cause as exit 5 (finding 2.4).
// ErrGrantsMode keeps its own named refusal through the Host. A missing
// grants file is not a load error — store.Load returns nil for it — so the
// exit-5 no-grants path is preserved.
func grantsLoadRefusal(h Host, cmdName string, err error) int {
	var modeErr *grant.ErrGrantsMode
	if errors.As(err, &modeErr) {
		return h.GrantsModeError(cmdName, modeErr, nil)
	}
	msg := "cannot load grants: " + err.Error()
	f := h.Flags()
	stdout := h.Stdout()
	if f.JSON {
		WriteJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			// The envelope shape never varies (cli.go): a refusal carries an
			// empty warnings array, never null.
			Warnings: []string{},
			Error:    &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
			Meta:     Meta{ExitCode: 2},
			Next:     []NextEntry{},
		})
	} else {
		fmt.Fprintf(stdout, "%s: %s\n", cmdName, msg)
	}
	return 2
}

// runtimeExternal is exit 4: a tool jai_faust invoked failed or timed out.
func runtimeExternal(h Host, cmdName, msg string, retryable bool) int {
	return WriteExternalFailure(h.Flags().JSON, cmdName, msg, retryable, h.Stdout())
}

// WriteExternalFailure renders the exit-4 external_failure refusal. The
// runtime commands emit it through runtimeExternal; the CLI's other
// grant-gated surfaces (grant, mcp, memory) delegate here too, so the
// renderer has one implementation (faust-external-review-consolidation
// T4/S5).
func WriteExternalFailure(jsonMode bool, cmdName, msg string, retryable bool, stdout io.Writer) int {
	if jsonMode {
		WriteJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  cmdName,
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code: "external_failure", Message: msg, Retryable: retryable,
			},
			Meta: Meta{ExitCode: 4},
			Next: []NextEntry{{
				By:          "agent",
				Command:     StrPtr("jai_faust status --json"),
				Description: "inspect what is running before retrying",
			}},
		})
		return 4
	}
	fmt.Fprintf(stdout, "%s: EXTERNAL FAILURE\n%s\n", cmdName, msg)
	return 4
}

// checkServiceGrants verifies all services are granted before spawning.
// Returns exit 5 if any service is ungranted (fail-closed, invariant 7).
func checkServiceGrants(h Host, ld *Loaded, svcs []manifest.Service) int {
	f := h.Flags()
	stdout := h.Stdout()
	repoRoot := ld.RepoRoot
	caps := suite.Resolve(ld.Manifest, repoRoot)
	capMap := make(map[string]suite.Capability)
	for _, cap := range caps {
		capMap[cap.ID] = cap
	}

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		// A grants file the machine cannot load is a config error (exit 2),
		// never a silent "no grants" (exit 5): the same config-invalid path
		// plan serves (finding 2.4). A missing file loads clean and keeps the
		// exit-5 path below.
		return grantsLoadRefusal(h, "up", err)
	}

	var ungranted []string
	var expired []ExpiredGrantItem
	for _, svc := range svcs {
		id := "services/" + svc.Name
		cap, ok := capMap[id]
		if !ok {
			// Service capability not declared (shouldn't happen, but fail-safe).
			ungranted = append(ungranted, id)
			continue
		}
		if !store.IsGranted(cap.Fingerprint) {
			if store.State(cap.Fingerprint) == grant.GrantExpired {
				// T8/S7: refuse with the named expiry before spawning anything.
				expired = append(expired, ExpiredGrantItem{ID: id, Fingerprint: cap.Fingerprint, ExpiresAt: store.Expiry(cap.Fingerprint)})
			} else {
				ungranted = append(ungranted, id)
			}
		}
	}

	if len(expired) > 0 {
		return h.GrantExpiredExit("up", expired)
	}

	if len(ungranted) > 0 {
		msg := fmt.Sprintf("ungranted service(s): %s", strings.Join(ungranted, ", "))
		// S28.1: the JSON refusal asks the human with the capability named and
		// no runnable command — a refusal must not hand the agent the door it
		// was just refused, and never names `jai_faust grant --all`, which would
		// grant every capability the repository resolves. The narrow
		// `jai_faust grant --allow <id>` line lives in the human text below only.
		next := make([]NextEntry, 0, len(ungranted))
		for _, id := range ungranted {
			next = append(next, NextEntry{By: "user", Command: nil,
				Description: "a human has to grant " + id + " on this machine before `jai_faust up` can run it"})
		}
		if f.JSON {
			WriteJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "up", OK: false,
				// The envelope shape never varies (cli.go): a refusal carries
				// an empty warnings array, never null.
				Warnings: []string{},
				Error:    &EnvelopeError{Code: "capability_not_granted", Message: msg, Retryable: false},
				Meta:     Meta{ExitCode: 5},
				Next:     next,
			})
		} else {
			fmt.Fprintf(stdout, "up: %s\n", msg)
			for _, id := range ungranted {
				fmt.Fprintf(stdout, "run 'jai_faust grant --allow %s' to grant it\n", id)
			}
		}
		return 5
	}

	return 0
}

// checkSetupValidationGrant verifies the declared setup validation command set
// is granted before any effect (T78/S41, S42). The set resolves as the
// capability `setup/validation` (suite.SetupSet) and its fingerprint is
// compared against the grant store exactly the way a service grant is.
// Without a matching grant: exit 5, no service started, no pidfile written, no
// command executed. The refusal names the capability and the narrow command
// that grants it — `jai_faust grant --allow setup/validation`, never
// `jai_faust grant --all` (S28.1) — and the full fingerprint travels only in
// error.details.fingerprint (S27.3).
func checkSetupValidationGrant(h Host, m *manifest.Manifest) int {
	f := h.Flags()
	stdout := h.Stdout()
	setupSet := suite.SetupSet(m)
	if setupSet == nil {
		// No declared setup validation commands: nothing to gate.
		return 0
	}

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		// A grants file the machine cannot load is a config error (exit 2),
		// never a silent "no grants" (exit 5): the same config-invalid path
		// plan serves (finding 2.4). A missing file loads clean and keeps the
		// exit-5 path below.
		return grantsLoadRefusal(h, "up", err)
	}

	if store.State(setupSet.Fingerprint) == grant.GrantActive {
		return 0
	}
	if store.State(setupSet.Fingerprint) == grant.GrantExpired {
		// T8/S7: an expired setup-validation grant refuses with the named
		// expiry before any service starts or any command runs.
		return h.GrantExpiredExit("up", []ExpiredGrantItem{
			{ID: setupSet.ID, Fingerprint: setupSet.Fingerprint, ExpiresAt: store.Expiry(setupSet.Fingerprint)},
		})
	}

	grantCommand := "jai_faust grant --allow " + setupSet.ID
	msg := fmt.Sprintf("nothing was executed: %d declared setup validation command(s) would run, but the setup validation capability is not granted: %s; `%s` grants it, then re-run `jai_faust up`",
		len(m.Setup.ValidationCommands), setupSet.ID, grantCommand)
	if f.JSON {
		WriteJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "up", OK: false,
			// The envelope shape never varies (cli.go): the setup/validation
			// refusal carries an empty warnings array, never null — the same
			// shape as the sibling ungranted-service refusal and the
			// baseline exit-5 refusals.
			Warnings: []string{},
			Error: &EnvelopeError{Code: "capability_not_granted", Message: msg, Retryable: false,
				Details: map[string]any{"fingerprint": setupSet.Fingerprint}},
			Meta: Meta{ExitCode: 5},
			// S28.1: an ask-the-human entry, with the capability named and no
			// runnable command — a refusal must not hand the agent the door it
			// was just refused. The narrow command lives in the message a human
			// reads.
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: fmt.Sprintf("a human has to grant %s on this machine before `jai_faust up` can run the declared setup validation commands", setupSet.ID),
			}},
		})
		return 5
	}
	fmt.Fprintf(stdout, "up: capability_not_granted: %s\n", msg)
	return 5
}

package cli

// migrate implements `jai_faust migrate check|plan|apply` (SPEC §8 migration
// boundary, odd/tasks/faust-migrate-mechanism.md S3): the capability-
// fingerprint re-keying mechanism across canonicalization changes.
//
// check and plan are pure reads (invariant 9): they re-resolve the manifest's
// capabilities and compare them against grants.yml, faust.lock and the pending
// proposals, reporting drift with the additive grant_drift/lock_drift codes
// (the registry already serves them; no new code). plan adds the exact old→new
// mapping and the writes apply would perform.
//
// apply is the sole exception to "never writes grants implicitly" (SPEC §5):
// an explicit human authorization act (--confirm, or --dry-run to preview)
// equivalent to `grant --allow --confirm`. It re-keys grants preserving
// granted_at/expires_at/granted_by, regenerates faust.lock via suite.Lock, and
// writes atomically (invariant 3) with a grants.yml.bak backup. It never
// grants a new capability, so exit 5 is unreachable. Key collisions (two old
// keys mapping to the same new key) fail closed, never overwrite. Grants are
// machine-wide: only entries of this repo root are re-keyed.
//
// Idempotency (invariant 5): check and plan are byte-identical on repeat with
// the same exit code; a second apply after a successful apply is a converged
// no-op (changed:false, exit 0, byte-identical state).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// runMigrate dispatches the migrate subcommand. positional[0] is "migrate".
func runMigrate(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) < 2 {
		return usageError(prog, f, "migrate requires a subcommand: check, plan or apply", "migrate", stdout, stderr)
	}
	sub := positional[1]
	if len(positional) > 2 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[2:], " "), "migrate "+sub, stdout, stderr)
	}
	switch sub {
	case "check":
		return runMigrateCheck(f, prog, stdout, stderr)
	case "plan":
		return runMigratePlan(f, prog, stdout, stderr)
	case "apply":
		return runMigrateApply(f, prog, stdout, stderr)
	}
	return usageError(prog, f, fmt.Sprintf("unknown migrate subcommand %q: must be check, plan or apply", sub), "migrate", stdout, stderr)
}

// ---- shared drift computation ------------------------------------------------

// migrateTN is the grant-entry identity key: capability type + name.
type migrateTN struct{ typ, name string }

// migrateDriftRow is one drifted persisted identity: the capability it belongs
// to, its old and new fingerprint and the changed document fields. Kind is
// "grant" (a grants.yml entry) or "proposal" (a pending proposal pinning a
// stale fingerprint).
type migrateDriftRow struct {
	ID             string   `json:"id"`
	Type           string   `json:"type"`
	Name           string   `json:"name"`
	Kind           string   `json:"kind"`
	OldFingerprint string   `json:"old_fingerprint"`
	NewFingerprint string   `json:"new_fingerprint"`
	Fields         []string `json:"fields,omitempty"`
}

// migrateLockDriftRow is one faust.lock drift row: the capability id, the diff
// state, the old (locked) and new (declared) fingerprints and the changed
// fields. OldFingerprint is empty for an added capability (not locked);
// NewFingerprint is empty for a removed one (no longer declared).
type migrateLockDriftRow struct {
	ID             string   `json:"id"`
	State          string   `json:"state"`
	OldFingerprint string   `json:"old_fingerprint,omitempty"`
	NewFingerprint string   `json:"new_fingerprint,omitempty"`
	Fields         []string `json:"fields,omitempty"`
}

// migrateRekeyRow is one entry of the exact old→new mapping apply performs.
type migrateRekeyRow struct {
	ID             string   `json:"id"`
	OldFingerprint string   `json:"old_fingerprint"`
	NewFingerprint string   `json:"new_fingerprint"`
	Fields         []string `json:"fields,omitempty"`
}

// migrateRekey is one stale grant of this repo, resolved old→new.
type migrateRekey struct {
	id, typ, name        string
	oldFP, newFP         string
	fields               []string
	grantedAt, expiresAt string
	grantedBy            string
	capDoc               map[string]any
}

// migrateCollision is a fail-closed refusal: two old keys map to the same new
// key, so the re-key would overwrite a grant.
type migrateCollision struct {
	newFP  string
	oldFPs []string
}

// migrateAnalysis is the shared computation of check/plan/apply.
type migrateAnalysis struct {
	rekeys     []migrateRekey
	drops      []string // stale old fingerprints whose new key is already granted
	collisions []migrateCollision
	grantDrift []migrateDriftRow
	propDrift  []migrateDriftRow
	lockDrift  []migrateLockDriftRow
	lockIssues []manifest.Issue
}

// migrateAnalyze re-resolves the capabilities and diffs them against the
// grants store, the pending proposals and faust.lock. It is a pure computation:
// no write, no spawn (invariant 9).
func migrateAnalyze(ctx *suiteContext, caps []suite.Capability, store *grant.Store, pstore *grant.ProposalStore, plan *suite.Plan) *migrateAnalysis {
	st := &migrateAnalysis{}

	byTN := map[migrateTN]suite.Capability{}
	byID := map[string]suite.Capability{}
	for _, c := range caps {
		byTN[migrateTN{c.Type, c.Name}] = c
		byID[c.ID] = c
	}

	// grants.yml: stale entries of this repo. The file is machine-wide, so
	// other repos' entries are never touched (repo_root filtering).
	list, listErr := store.List(grantChecker{})
	if listErr == nil {
		for _, e := range list.Grants {
			if e.RepoRoot != ctx.repoRoot {
				continue
			}
			c, ok := byTN[migrateTN{e.CapabilityType, e.CapabilityName}]
			if !ok || c.Fingerprint == e.Fingerprint {
				continue // orphaned (no longer declared) or already current
			}
			fields := migrateDiffFields(e.CapabilityDoc, c.Doc)
			st.rekeys = append(st.rekeys, migrateRekey{
				id: c.ID, typ: c.Type, name: c.Name,
				oldFP: e.Fingerprint, newFP: c.Fingerprint, fields: fields,
				grantedAt: e.GrantedAt, expiresAt: e.ExpiresAt, grantedBy: e.GrantedBy,
				capDoc: c.Doc,
			})
			st.grantDrift = append(st.grantDrift, migrateDriftRow{
				ID: c.ID, Type: c.Type, Name: c.Name, Kind: "grant",
				OldFingerprint: e.Fingerprint, NewFingerprint: c.Fingerprint, Fields: fields,
			})
		}
	}

	// pending proposals: a proposal pins the fingerprint it saw; a stale one is
	// drift. It is reported, never rewritten — apply does not touch proposals
	// (a proposal is the agent's request; it fails closed at disposition and
	// the agent re-proposes).
	for _, p := range pstore.List() {
		c, ok := byID[p.Capability]
		if !ok || c.Fingerprint == p.Fingerprint {
			continue
		}
		st.propDrift = append(st.propDrift, migrateDriftRow{
			ID: p.Capability, Type: p.CapabilityType, Name: p.CapabilityName, Kind: "proposal",
			OldFingerprint: p.Fingerprint, NewFingerprint: c.Fingerprint,
		})
	}

	// faust.lock: the suite plan diff, carrying the old (locked) fingerprint.
	lockFP := map[string]string{}
	if plan.HasLock {
		if lf, err := suite.ReadLock(ctx.lockPath); err == nil {
			for _, e := range lf.Capabilities {
				lockFP[e.ID] = e.Fingerprint
			}
		}
	}
	for _, d := range plan.Capabilities {
		if d.State == suite.StateUnchanged {
			continue
		}
		row := migrateLockDriftRow{ID: d.ID, State: string(d.State)}
		switch d.State {
		case suite.StateAdded:
			row.NewFingerprint = d.Fingerprint
		case suite.StateChanged:
			row.OldFingerprint = lockFP[d.ID]
			row.NewFingerprint = d.Fingerprint
			row.Fields = d.Fields
		case suite.StateRemoved:
			row.OldFingerprint = d.Fingerprint
		}
		st.lockDrift = append(st.lockDrift, row)
	}
	if !plan.HasLock {
		st.lockIssues = append(st.lockIssues, manifest.Issue{
			Code: "lock_drift", Message: "faust.lock not found; run jai_faust suite lock", Field: ctx.lockPath,
		})
	}
	for _, d := range plan.Capabilities {
		switch d.State {
		case suite.StateAdded:
			st.lockIssues = append(st.lockIssues, manifest.Issue{Code: "lock_drift", Message: d.ID + " is declared but not locked", Field: d.ID})
		case suite.StateChanged:
			st.lockIssues = append(st.lockIssues, manifest.Issue{
				Code: "lock_drift",
				Message: fmt.Sprintf("%s fingerprint differs (old %s, new %s, changed fields: %s)",
					d.ID, lockFP[d.ID], d.Fingerprint, strings.Join(d.Fields, ", ")),
				Field: d.ID,
			})
		case suite.StateRemoved:
			st.lockIssues = append(st.lockIssues, manifest.Issue{Code: "lock_drift", Message: d.ID + " is locked but no longer declared", Field: d.ID})
		}
	}

	// collisions: two old keys mapping to the same new key fail closed. A new
	// key already granted (and not itself a stale old key) is a drop: the stale
	// old entry goes, the existing entry is never overwritten.
	staleOld := map[string]bool{}
	for _, r := range st.rekeys {
		staleOld[r.oldFP] = true
	}
	byNew := map[string][]string{}
	for _, r := range st.rekeys {
		byNew[r.newFP] = append(byNew[r.newFP], r.oldFP)
	}
	for newFP, olds := range byNew {
		if len(olds) > 1 {
			sort.Strings(olds)
			st.collisions = append(st.collisions, migrateCollision{newFP: newFP, oldFPs: olds})
		}
	}
	sort.Slice(st.collisions, func(i, j int) bool { return st.collisions[i].newFP < st.collisions[j].newFP })

	if listErr == nil {
		allFP := map[string]bool{}
		for _, e := range list.Grants {
			allFP[e.Fingerprint] = true
		}
		for _, r := range st.rekeys {
			if allFP[r.newFP] && !staleOld[r.newFP] {
				st.drops = append(st.drops, r.oldFP)
			}
		}
		sort.Strings(st.drops)
	}

	sort.Slice(st.rekeys, func(i, j int) bool {
		if st.rekeys[i].id != st.rekeys[j].id {
			return st.rekeys[i].id < st.rekeys[j].id
		}
		return st.rekeys[i].oldFP < st.rekeys[j].oldFP
	})
	sort.Slice(st.grantDrift, func(i, j int) bool {
		if st.grantDrift[i].ID != st.grantDrift[j].ID {
			return st.grantDrift[i].ID < st.grantDrift[j].ID
		}
		return st.grantDrift[i].OldFingerprint < st.grantDrift[j].OldFingerprint
	})
	sort.Slice(st.propDrift, func(i, j int) bool { return st.propDrift[i].ID < st.propDrift[j].ID })
	return st
}

// migrateDiffFields names the top-level document keys whose values differ
// (sorted), mirroring the suite plan's changed-field naming for the grant doc.
func migrateDiffFields(old, updated map[string]any) []string {
	var fields []string
	for k, nv := range updated {
		ov, ok := old[k]
		if !ok || !migrateJSONEqual(ov, nv) {
			fields = append(fields, k)
		}
	}
	for k := range old {
		if _, ok := updated[k]; !ok {
			fields = append(fields, k)
		}
	}
	sort.Strings(fields)
	return fields
}

// migrateJSONEqual compares two capability-doc values by their canonical JSON
// encoding (map keys sorted by encoding/json), the same comparison the suite
// plan uses to name changed fields.
func migrateJSONEqual(a, b any) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return bytes.Equal(ab, bb)
}

// ---- migrate check -----------------------------------------------------------

type migrateCheckData struct {
	ManifestPath  string                `json:"manifest_path"`
	LockPath      string                `json:"lock_path"`
	GrantsPath    string                `json:"grants_path"`
	ProposalsPath string                `json:"proposals_path"`
	Clean         bool                  `json:"clean"`
	Capabilities  int                   `json:"capabilities_checked"`
	GrantDrift    []migrateDriftRow     `json:"grant_drift"`
	ProposalDrift []migrateDriftRow     `json:"proposal_drift"`
	LockDrift     []migrateLockDriftRow `json:"lock_drift"`
	// Rekey and Writes ride only on `migrate plan` (the exact old→new mapping
	// and the writes apply would perform); they are absent on check, so a
	// check envelope is byte-identical to before the mapping existed.
	Rekey  []migrateRekeyRow `json:"rekey,omitempty"`
	Writes *migrateWrites    `json:"writes,omitempty"`
}

// migrateWrites describes the writes apply would perform (dry-run semantics).
type migrateWrites struct {
	GrantsChanged bool   `json:"grants_changed"`
	Rekeyed       int    `json:"rekeyed"`
	Dropped       int    `json:"dropped"`
	BackupPath    string `json:"backup_path"`
	LockChanged   bool   `json:"lock_changed"`
}

// migrateLoad loads the manifest, the grants store, the proposals and the lock
// plan shared by the three subcommands. It returns the exit code when the gate
// fails.
func migrateLoad(f flags, cmdName string, stdout io.Writer) (*suiteContext, []suite.Capability, *grant.Store, *grant.ProposalStore, *suite.Plan, int) {
	ctx, code := loadSuite(f, cmdName, stdout)
	if code != 0 {
		return nil, nil, nil, nil, nil, code
	}
	caps := withAcpCapability(withMemoryCapability(suite.Resolve(ctx.m, ctx.repoRoot), ctx.m), ctx.m)
	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		if code, handled := mcpGrantsLoadError(f, cmdName, err, stdout); handled {
			return nil, nil, nil, nil, nil, code
		}
		return nil, nil, nil, nil, nil, grantLoadError(f, cmdName, err, stdout)
	}
	pstore := grant.NewProposalStore(grant.ProposalsPath())
	if err := pstore.Load(); err != nil {
		return nil, nil, nil, nil, nil, grantLoadError(f, cmdName, err, stdout)
	}
	plan, err := suite.Compute(ctx.m, ctx.repoRoot, ctx.manifestPath, ctx.lockPath)
	if err != nil {
		return nil, nil, nil, nil, nil, suiteLockfileFailure(f, cmdName, err, stdout)
	}
	return ctx, caps, store, pstore, plan, 0
}

func runMigrateCheck(f flags, prog string, stdout, stderr io.Writer) int {
	ctx, caps, store, pstore, plan, code := migrateLoad(f, "migrate check", stdout)
	if code != 0 {
		return code
	}
	st := migrateAnalyze(ctx, caps, store, pstore, plan)
	drift := len(st.grantDrift) + len(st.propDrift) + len(st.lockDrift)
	data := migrateCheckData{
		ManifestPath:  ctx.manifestPath,
		LockPath:      ctx.lockPath,
		GrantsPath:    grant.GrantsPath(),
		ProposalsPath: grant.ProposalsPath(),
		Clean:         drift == 0,
		Capabilities:  len(caps),
		GrantDrift:    nonNilRows(st.grantDrift),
		ProposalDrift: nonNilRows(st.propDrift),
		LockDrift:     nonNilLockRows(st.lockDrift),
	}
	if drift == 0 {
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "migrate check", OK: true,
				Data: data, Warnings: ctx.warnings, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
			})
			return 0
		}
		fmt.Fprintf(stdout, "migrate check: OK (%d capabilities, no drift)\n", data.Capabilities)
		return 0
	}
	violations := migrateViolations(st)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "migrate check", OK: false,
			Data: data, Warnings: ctx.warnings,
			Error: &EnvelopeError{
				Code: "config_invalid",
				Message: fmt.Sprintf("migration drift: %d grant, %d proposal, %d lock",
					len(st.grantDrift), len(st.propDrift), len(st.lockDrift)),
				Path: ctx.manifestPath, Retryable: false, Violations: violations,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By: "user", Command: strPtr("jai_faust migrate plan"),
				Description: "print the exact re-key mapping and the writes apply would perform",
			}},
		})
		return 2
	}
	fmt.Fprintln(stdout, "migrate check: DRIFT")
	for _, v := range violations {
		fmt.Fprintf(stdout, "  %s: %s\n", v.Code, v.Message)
	}
	fmt.Fprintln(stdout, "run jai_faust migrate plan to see the re-key mapping")
	return 2
}

// ---- migrate plan -------------------------------------------------------------

func runMigratePlan(f flags, prog string, stdout, stderr io.Writer) int {
	ctx, caps, store, pstore, plan, code := migrateLoad(f, "migrate plan", stdout)
	if code != 0 {
		return code
	}
	st := migrateAnalyze(ctx, caps, store, pstore, plan)
	drift := len(st.grantDrift) + len(st.propDrift) + len(st.lockDrift)
	rekey := make([]migrateRekeyRow, 0, len(st.rekeys))
	for _, r := range st.rekeys {
		rekey = append(rekey, migrateRekeyRow{
			ID: r.id, OldFingerprint: r.oldFP, NewFingerprint: r.newFP, Fields: r.fields,
		})
	}
	writes := &migrateWrites{
		GrantsChanged: len(st.rekeys) > 0,
		Rekeyed:       len(st.rekeys) - len(st.drops),
		Dropped:       len(st.drops),
		BackupPath:    "",
		LockChanged:   plan.Pending(),
	}
	if writes.GrantsChanged {
		writes.BackupPath = grant.GrantsPath() + ".bak"
	}
	data := migrateCheckData{
		ManifestPath:  ctx.manifestPath,
		LockPath:      ctx.lockPath,
		GrantsPath:    grant.GrantsPath(),
		ProposalsPath: grant.ProposalsPath(),
		Clean:         drift == 0,
		Capabilities:  len(caps),
		GrantDrift:    nonNilRows(st.grantDrift),
		ProposalDrift: nonNilRows(st.propDrift),
		LockDrift:     nonNilLockRows(st.lockDrift),
		Rekey:         rekey,
		Writes:        writes,
	}
	if drift == 0 {
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "migrate plan", OK: true,
				Data: data, Warnings: ctx.warnings, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
			})
			return 0
		}
		fmt.Fprintf(stdout, "migrate plan: clean (%d capabilities, no drift)\n", data.Capabilities)
		return 0
	}
	violations := migrateViolations(st)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "migrate plan", OK: false,
			Data: data, Warnings: ctx.warnings,
			Error: &EnvelopeError{
				Code: "config_invalid",
				Message: fmt.Sprintf("migration drift: %d grant, %d proposal, %d lock",
					len(st.grantDrift), len(st.propDrift), len(st.lockDrift)),
				Path: ctx.manifestPath, Retryable: false, Violations: violations,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By: "user", Command: nil,
				Description: "a human has to authorize the re-key with `jai_faust migrate apply --confirm` (the sole exception to never-writes-grants-implicitly, SPEC §5)",
			}},
		})
		return 2
	}
	fmt.Fprintf(stdout, "migrate plan: %d drift row(s)\n", drift)
	if len(rekey) > 0 {
		fmt.Fprintln(stdout, "re-key mapping:")
		for _, r := range rekey {
			fmt.Fprintf(stdout, "  %s: %s -> %s (changed fields: %s)\n",
				r.ID, r.OldFingerprint, r.NewFingerprint, strings.Join(r.Fields, ", "))
		}
	}
	fmt.Fprintln(stdout, "writes apply would perform:")
	if writes.GrantsChanged {
		fmt.Fprintf(stdout, "  grants.yml: re-key %d grant(s), backup %s\n", writes.Rekeyed+writes.Dropped, writes.BackupPath)
	} else {
		fmt.Fprintln(stdout, "  grants.yml: no write")
	}
	if writes.LockChanged {
		fmt.Fprintln(stdout, "  faust.lock: regenerate")
	} else {
		fmt.Fprintln(stdout, "  faust.lock: up to date")
	}
	return 2
}

// ---- migrate apply -----------------------------------------------------------

type migrateApplyData struct {
	ManifestPath string `json:"manifest_path"`
	LockPath     string `json:"lock_path"`
	GrantsPath   string `json:"grants_path"`
	BackupPath   string `json:"backup_path"`
	Changed      bool   `json:"changed"`
	Wrote        bool   `json:"wrote"`
	DryRun       bool   `json:"dry_run"`
	Rekeyed      int    `json:"rekeyed"`
	Dropped      int    `json:"dropped"`
	LockChanged  bool   `json:"lock_changed"`
	LockWrote    bool   `json:"lock_wrote"`
}

func runMigrateApply(f flags, prog string, stdout, stderr io.Writer) int {
	if !f.MigrateConfirm && !f.DryRun {
		return usageError(prog, f, "migrate apply requires --confirm (or --dry-run to preview)", "migrate apply", stdout, stderr)
	}
	ctx, caps, store, pstore, plan, code := migrateLoad(f, "migrate apply", stdout)
	if code != 0 {
		return code
	}
	st := migrateAnalyze(ctx, caps, store, pstore, plan)

	if len(st.collisions) > 0 {
		return migrateCollisionExit(f, ctx, st, stdout)
	}

	grantsPath := grant.GrantsPath()
	backupPath := grantsPath + ".bak"
	grantsChanged := len(st.rekeys) > 0

	// Build the re-keyed grants map from the raw file so untouched entries keep
	// every stored field (the machine-wide file changes only where the re-key
	// requires). The store's Load already validated the file before this read.
	var wrote bool
	if grantsChanged && !f.DryRun {
		grants, err := migrateLoadRawGrants(grantsPath)
		if err != nil {
			return grantLoadError(f, "migrate apply", err, stdout)
		}
		migrateApplyRekey(grants, st, ctx)
		// Backup the prior file before the atomic write (same dir, 0600).
		if prior, err := os.ReadFile(grantsPath); err == nil {
			if err := atomicfs.Write(backupPath, prior, 0o600, func(staged string) error {
				b, rerr := os.ReadFile(staged)
				if rerr != nil {
					return rerr
				}
				var raw struct {
					Version int                     `yaml:"version"`
					Grants  map[string]*grant.Entry `yaml:"grants"`
				}
				return yaml.Unmarshal(b, &raw)
			}); err != nil {
				return grantWriteError(f, "migrate apply", err, stdout)
			}
		}
		store.SetGrants(grants)
		if err := store.Save(); err != nil {
			return grantWriteError(f, "migrate apply", err, stdout)
		}
		wrote = true
	}

	// Regenerate faust.lock via the existing suite machinery (idempotent).
	lockRes, err := suite.Lock(ctx.m, ctx.repoRoot, ctx.lockPath, f.DryRun)
	if err != nil {
		return suiteWriteFailure(f, "migrate apply", ctx.lockPath, err, stdout)
	}

	changed := grantsChanged || lockRes.Changed
	data := migrateApplyData{
		ManifestPath: ctx.manifestPath,
		LockPath:     ctx.lockPath,
		GrantsPath:   grantsPath,
		BackupPath:   backupPath,
		Changed:      changed,
		Wrote:        wrote || lockRes.Wrote,
		DryRun:       f.DryRun,
		Rekeyed:      len(st.rekeys) - len(st.drops),
		Dropped:      len(st.drops),
		LockChanged:  lockRes.Changed,
		LockWrote:    lockRes.Wrote,
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "migrate apply", OK: true,
			Data: data, Warnings: ctx.warnings, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	switch {
	case f.DryRun && changed:
		fmt.Fprintf(stdout, "migrate apply: would re-key %d grant(s) and regenerate faust.lock (no write)\n", len(st.rekeys))
	case changed:
		fmt.Fprintf(stdout, "migrate apply: WRITTEN (re-keyed %d grant(s), faust.lock %s)\n",
			len(st.rekeys), map[bool]string{true: "regenerated", false: "up to date"}[lockRes.Changed])
	default:
		fmt.Fprintln(stdout, "migrate apply: no-op (no drift)")
	}
	return 0
}

// migrateLoadRawGrants reads the grants file into the store's entry map for a
// faithful re-key: untouched entries keep every stored field (including the
// write-time status), so the machine-wide file changes only where the re-key
// requires. A missing file is an empty map (no grants, no drift).
func migrateLoadRawGrants(path string) (map[string]*grant.Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]*grant.Entry{}, nil
		}
		return nil, err
	}
	var raw struct {
		Version int                     `yaml:"version"`
		Grants  map[string]*grant.Entry `yaml:"grants"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	if raw.Grants == nil {
		raw.Grants = map[string]*grant.Entry{}
	}
	return raw.Grants, nil
}

// migrateApplyRekey moves each stale old key to its new key, preserving
// granted_at/expires_at/granted_by (the Store.Add preservation pattern) and
// carrying the current capability doc. A new key already granted is never
// overwritten: the stale old entry is dropped and the existing entry kept.
func migrateApplyRekey(grants map[string]*grant.Entry, st *migrateAnalysis, ctx *suiteContext) {
	for _, r := range st.rekeys {
		old := grants[r.oldFP]
		if old == nil {
			continue
		}
		delete(grants, r.oldFP)
		if _, exists := grants[r.newFP]; exists {
			continue // already granted under the new key: never overwrite (drop case)
		}
		grants[r.newFP] = &grant.Entry{
			GrantedAt: old.GrantedAt, ExpiresAt: old.ExpiresAt, GrantedBy: old.GrantedBy,
			Status: "active", Short: ctx.m.Short, RepoRoot: ctx.repoRoot,
			CapabilityType: r.typ, CapabilityName: r.name, CapabilityDoc: r.capDoc,
		}
	}
}

// migrateCollisionExit is the fail-closed exit 2 for a key collision: two old
// keys map to the same new key, so the re-key would overwrite a grant. Nothing
// is written.
func migrateCollisionExit(f flags, ctx *suiteContext, st *migrateAnalysis, stdout io.Writer) int {
	var violations []manifest.Issue
	var msgs []string
	for _, c := range st.collisions {
		msgs = append(msgs, fmt.Sprintf("%s <- %s", c.newFP, strings.Join(c.oldFPs, ", ")))
		violations = append(violations, manifest.Issue{
			Code: "grant_drift",
			Message: fmt.Sprintf("key collision: old key(s) %s map to the same new fingerprint %s; refusing to overwrite",
				strings.Join(c.oldFPs, ", "), c.newFP),
			Field: c.newFP,
		})
	}
	msg := "migrate apply: key collision, refusing to overwrite: " + strings.Join(msgs, "; ")
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "migrate apply", OK: false,
			Data: nil, Warnings: ctx.warnings,
			Error: &EnvelopeError{
				Code: "config_invalid", Message: msg, Path: ctx.lockPath,
				Retryable: false, Violations: violations,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By: "user", Command: nil,
				Description: "a human has to resolve the colliding grants (revoke one of each colliding old key) before re-running migrate apply --confirm",
			}},
		})
		return 2
	}
	fmt.Fprintln(stdout, msg)
	return 2
}

// migrateViolations builds the additive grant_drift/lock_drift violation list
// (suite check is the output model): grant and proposal drift as grant_drift,
// lock drift as lock_drift, each naming the old→new fingerprint and changed
// fields.
func migrateViolations(st *migrateAnalysis) []manifest.Issue {
	out := make([]manifest.Issue, 0, len(st.grantDrift)+len(st.propDrift)+len(st.lockIssues))
	for _, g := range st.grantDrift {
		out = append(out, manifest.Issue{
			Code: "grant_drift",
			Message: fmt.Sprintf("%s grant drift: %s -> %s (changed fields: %s)",
				g.ID, g.OldFingerprint, g.NewFingerprint, strings.Join(g.Fields, ", ")),
			Field: g.ID,
		})
	}
	for _, p := range st.propDrift {
		out = append(out, manifest.Issue{
			Code: "grant_drift",
			Message: fmt.Sprintf("pending proposal for %s is stale: %s -> %s",
				p.ID, p.OldFingerprint, p.NewFingerprint),
			Field: p.ID,
		})
	}
	out = append(out, st.lockIssues...)
	return out
}

func nonNilRows(rows []migrateDriftRow) []migrateDriftRow {
	if rows == nil {
		return []migrateDriftRow{}
	}
	return rows
}

func nonNilLockRows(rows []migrateLockDriftRow) []migrateLockDriftRow {
	if rows == nil {
		return []migrateLockDriftRow{}
	}
	return rows
}

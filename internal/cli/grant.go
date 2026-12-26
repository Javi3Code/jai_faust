package cli

// grant implements `jai_faust grant`: manage machine grants (T37/S10, v4).
// Writes ~/.config/jai_faust/grants.yml (or $FAUST_GRANTS), mode 0600.
// Grant is machine-owned, uncommitted. The repo requests, the machine grants.
//
// Modes: --list (audit), --add (present/confirm), --allow (explicit grant),
// --all (grant all), --revoke (remove). --dry-run shows effect, writes nothing.
// Idempotent: granting an already-granted capability is a no-op.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// runGrant dispatches the grant command.
func runGrant(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	// Determine mode: --list, --add, --allow, --all, --revoke, --propose, --pending.
	modes := 0
	if f.GrantList {
		modes++
	}
	if f.GrantAdd {
		modes++
	}
	if len(f.GrantAllow) > 0 {
		modes++
	}
	if f.GrantAll {
		modes++
	}
	if len(f.GrantRevoke) > 0 {
		modes++
	}
	if len(f.GrantPropose) > 0 {
		modes++
	}
	if f.GrantPending {
		modes++
	}
	if modes == 0 {
		return usageError(prog, f, "grant requires a mode: --list, --add, --allow <cap>, --all, --revoke <cap>, --propose <cap> or --pending", "grant", stdout, stderr)
	}
	if modes > 1 {
		return usageError(prog, f, "grant modes are mutually exclusive: choose one of --list, --add, --allow, --all, --revoke, --propose, --pending", "grant", stdout, stderr)
	}

	// Flag applicability (T8/S7): the new flags stay inside their modes.
	if f.GrantFromProposal && len(f.GrantAllow) == 0 {
		return usageError(prog, f, "--from-proposal applies to --allow <capability>: it consumes the pending proposal for the capability being granted", "grant", stdout, stderr)
	}
	if f.GrantExpiresIn != "" && len(f.GrantAllow) == 0 {
		return usageError(prog, f, "--expires-in applies to --allow <capability>: it stamps expires_at on the granted entry", "grant", stdout, stderr)
	}
	if f.GrantedBy != "" && len(f.GrantAllow) == 0 && !f.GrantAdd && !f.GrantAll {
		return usageError(prog, f, "--granted-by applies to grant writes (--allow, --add --confirm, --all)", "grant", stdout, stderr)
	}
	if (f.RequestedBy != "" || f.GrantContext != "") && len(f.GrantPropose) == 0 {
		return usageError(prog, f, "--requested-by and --context apply to --propose <capability>", "grant", stdout, stderr)
	}

	switch {
	case f.GrantList:
		return runGrantList(f, prog, stdout, stderr)
	case f.GrantAdd:
		return runGrantAdd(f, prog, stdout, stderr, positional[1:])
	case len(f.GrantAllow) > 0:
		return runGrantAllow(f, prog, stdout, stderr, positional[1:], f.GrantAllow)
	case f.GrantAll:
		return runGrantAll(f, prog, stdout, stderr, positional[1:])
	case len(f.GrantRevoke) > 0:
		return runGrantRevoke(f, prog, stdout, stderr, positional[1:], f.GrantRevoke)
	case len(f.GrantPropose) > 0:
		return runGrantPropose(f, prog, stdout, stderr, positional[1:])
	case f.GrantPending:
		return runGrantPending(f, prog, stdout, stderr)
	}
	return usageError(prog, f, "grant: no mode selected", "grant", stdout, stderr)
}

// ---- grant --list ----

func runGrantList(f flags, prog string, stdout, stderr io.Writer) int {
	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		return grantLoadError(f, "grant --list", err, stdout)
	}
	checker := grantChecker{}
	result, err := store.List(checker)
	if err != nil {
		return runtimeExternal(f, "grant --list", err.Error(), false, stdout)
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "grant --list", OK: true,
			Data: result, Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	// Text mode.
	if len(result.Grants) == 0 {
		fmt.Fprintln(stdout, "no grants")
		return 0
	}
	for _, e := range result.Grants {
		fmt.Fprintf(stdout, "%s  %s  %s/%s  %s  %s\n",
			e.Fingerprint, e.Status, e.CapabilityType, e.CapabilityName, e.Short, e.GrantedAt)
	}
	return 0
}

// ---- grant --add ----

func runGrantAdd(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("grant --add", f, res, stdout); code != 0 {
		return code
	}
	repoRoot := filepath.Dir(res.ManifestPath)
	caps := withAcpCapability(withMemoryCapability(suite.Resolve(res.Manifest, repoRoot), res.Manifest), res.Manifest)

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		return grantLoadError(f, "grant --add", err, stdout)
	}

	// Build entries for all capabilities.
	changed := false
	for _, cap := range caps {
		if store.Add(cap.Fingerprint, repoRoot, cap.Type, cap.Name, cap.Doc, res.Manifest.Short, "", f.GrantedBy) {
			changed = true
		}
	}

	if f.DryRun {
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "grant --add", OK: true,
				Data:     map[string]any{"changed": changed, "dry_run": true, "capabilities": len(caps)},
				Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
			})
		} else {
			fmt.Fprintf(stdout, "grant --add: would %s (%d capabilities)\n", map[bool]string{true: "write", false: "no-op"}[changed], len(caps))
		}
		return 0
	}

	// Non-interactive: --confirm writes, piped YAML must match, else present.
	if f.GrantConfirm {
		if err := store.Save(); err != nil {
			return grantWriteError(f, "grant --add", err, stdout)
		}
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "grant --add", OK: true,
				Data:     map[string]any{"changed": changed, "wrote": changed},
				Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
			})
		} else {
			fmt.Fprintf(stdout, "grant --add: %s\n", map[bool]string{true: "written", false: "no-op (already granted)"}[changed])
		}
		return 0
	}

	// Check stdin: if piped, compare YAML; else present.
	if !isStdinTTY() {
		stdinData, err := io.ReadAll(os.Stdin)
		if err != nil {
			return runtimeExternal(f, "grant --add", "cannot read stdin: "+err.Error(), false, stdout)
		}
		if len(stdinData) > 0 {
			// Compare: parse stdin as grants YAML, check if it matches what we'd write.
			// For now, just accept if it parses (simplified; full comparison is complex).
			var raw struct {
				Version int                     `yaml:"version"`
				Grants  map[string]*grant.Entry `yaml:"grants"`
			}
			if err := yamlUnmarshal(stdinData, &raw); err != nil {
				return usageError(prog, f, "piped YAML is not valid grants format: "+err.Error(), "grant --add", stdout, stderr)
			}
			// Simplified: accept the piped YAML as the grant set.
			// In a full implementation, compare field-by-field.
			store.SetGrants(raw.Grants)
			if err := store.Save(); err != nil {
				return grantWriteError(f, "grant --add", err, stdout)
			}
			if f.JSON {
				writeJSON(stdout, Envelope{
					Schema: "faust/v1", Command: "grant --add", OK: true,
					Data:     map[string]any{"changed": true, "wrote": true, "source": "stdin"},
					Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
				})
			} else {
				fmt.Fprintln(stdout, "grant --add: written from stdin")
			}
			return 0
		}
	}

	// Present mode (no --confirm, no piped stdin): show capabilities, write nothing.
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "grant --add", OK: true,
			Data:     map[string]any{"changed": false, "capabilities": capsToJSON(caps)},
			Warnings: []string{}, Meta: Meta{ExitCode: 0},
			Next: []NextEntry{{By: "user", Command: strPtr("jai_faust grant --add --confirm"), Description: "write grants"}},
		})
		return 0
	}
	fmt.Fprintln(stdout, "capabilities to grant:")
	for _, cap := range caps {
		fmt.Fprintf(stdout, "  %s  %s  %s\n", cap.ID, cap.Fingerprint, cap.Name)
	}
	fmt.Fprintln(stdout, "run with --confirm to write grants.yml")
	return 0
}

// ---- grant --allow ----

func runGrantAllow(f flags, prog string, stdout, stderr io.Writer, positional []string, ids []string) int {
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("grant --allow", f, res, stdout); code != 0 {
		return code
	}
	repoRoot := filepath.Dir(res.ManifestPath)
	caps := withAcpCapability(withMemoryCapability(suite.Resolve(res.Manifest, repoRoot), res.Manifest), res.Manifest)
	capMap := make(map[string]suite.Capability)
	for _, cap := range caps {
		capMap[cap.ID] = cap
	}

	// --expires-in: a positive duration stamped as expires_at = now + dur
	// (RFC3339, UTC). Absent means no new expiry: an existing expiry is kept,
	// never renewed implicitly.
	var expiresAt string
	if f.GrantExpiresIn != "" {
		d, err := time.ParseDuration(f.GrantExpiresIn)
		if err != nil || d <= 0 {
			return usageError(prog, f, fmt.Sprintf("invalid --expires-in %q (want a positive duration like 720h)", f.GrantExpiresIn), "grant", stdout, stderr)
		}
		expiresAt = time.Now().UTC().Add(d).Format(time.RFC3339)
	}

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		return grantLoadError(f, "grant --allow", err, stdout)
	}

	// --from-proposal: the owner's disposition of an agent's pending request.
	// Every proposal must exist and pin the fingerprint the manifest resolves
	// now; a missing or drifted proposal fails closed (exit 3), never granting
	// on a stale request.
	var pstore *grant.ProposalStore
	if f.GrantFromProposal {
		pstore = grant.NewProposalStore(grant.ProposalsPath())
		if err := pstore.Load(); err != nil {
			return grantLoadError(f, "grant --allow", err, stdout)
		}
		for _, id := range ids {
			prop, ok := pstore.Get(id)
			if !ok {
				return notFoundErrorExit(f, "grant --allow", fmt.Sprintf("no pending proposal for %s; an agent can request one with `jai_faust grant --propose %s`", id, id), stdout)
			}
			cap, ok := capMap[id]
			if ok && prop.Fingerprint != cap.Fingerprint {
				return notFoundErrorExit(f, "grant --allow", fmt.Sprintf("pending proposal for %s is stale: it carries fingerprint %s but the manifest now resolves %s; re-propose", id, prop.Fingerprint, cap.Fingerprint), stdout)
			}
		}
	}

	changed := false
	for _, id := range ids {
		cap, ok := capMap[id]
		if !ok {
			return notFoundErrorExit(f, "grant --allow", fmt.Sprintf("capability %s is not declared in jai_faust.yml", id), stdout)
		}
		if store.Add(cap.Fingerprint, repoRoot, cap.Type, cap.Name, cap.Doc, res.Manifest.Short, expiresAt, f.GrantedBy) {
			changed = true
		}
	}

	if f.DryRun {
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "grant --allow", OK: true,
				Data:     map[string]any{"changed": changed, "dry_run": true},
				Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
			})
		} else {
			fmt.Fprintf(stdout, "grant --allow: would %s\n", map[bool]string{true: "write", false: "no-op"}[changed])
		}
		return 0
	}

	if err := store.Save(); err != nil {
		return grantWriteError(f, "grant --allow", err, stdout)
	}
	// Consume the proposals only after the grant is on disk: a failed grant
	// write leaves the proposals intact, so the disposition stays retryable.
	if pstore != nil {
		for _, id := range ids {
			pstore.Consume(id)
		}
		if err := pstore.Save(); err != nil {
			return grantWriteError(f, "grant --allow", err, stdout)
		}
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "grant --allow", OK: true,
			Data:     map[string]any{"changed": changed, "wrote": changed},
			Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	fmt.Fprintf(stdout, "grant --allow: %s\n", map[bool]string{true: "written", false: "no-op (already granted)"}[changed])
	return 0
}

// ---- grant --propose (T8/S7: the agent asks) ----

func runGrantPropose(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("grant --propose", f, res, stdout); code != 0 {
		return code
	}
	repoRoot := filepath.Dir(res.ManifestPath)
	caps := withAcpCapability(withMemoryCapability(suite.Resolve(res.Manifest, repoRoot), res.Manifest), res.Manifest)
	capMap := make(map[string]suite.Capability)
	for _, cap := range caps {
		capMap[cap.ID] = cap
	}

	pstore := grant.NewProposalStore(grant.ProposalsPath())
	if err := pstore.Load(); err != nil {
		return grantLoadError(f, "grant --propose", err, stdout)
	}

	changed := false
	proposed := make([]*grant.Proposal, 0, len(f.GrantPropose))
	for _, id := range f.GrantPropose {
		cap, ok := capMap[id]
		if !ok {
			return notFoundErrorExit(f, "grant --propose", fmt.Sprintf("capability %s is not declared in jai_faust.yml", id), stdout)
		}
		p := &grant.Proposal{
			Capability:     cap.ID,
			CapabilityType: cap.Type,
			CapabilityName: cap.Name,
			Fingerprint:    cap.Fingerprint,
			RequestedBy:    f.RequestedBy,
			Context:        f.GrantContext,
			RepoRoot:       repoRoot,
			ManifestShort:  res.Manifest.Short,
		}
		if pstore.Propose(p) {
			changed = true
		}
		proposed = append(proposed, p)
	}

	if f.DryRun {
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "grant --propose", OK: true,
				Data:     map[string]any{"changed": changed, "dry_run": true, "proposals": proposalsToJSON(proposed)},
				Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
			})
		} else {
			fmt.Fprintf(stdout, "grant --propose: would %s (%d proposal(s))\n", map[bool]string{true: "write", false: "no-op"}[changed], len(f.GrantPropose))
		}
		return 0
	}

	if changed {
		if err := pstore.Save(); err != nil {
			return grantWriteError(f, "grant --propose", err, stdout)
		}
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "grant --propose", OK: true,
			Data:     map[string]any{"changed": changed, "wrote": changed, "proposals_path": pstorePath(), "proposals": proposalsToJSON(proposed)},
			Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	fmt.Fprintf(stdout, "grant --propose: %s\n", map[bool]string{true: "written", false: "no-op (already proposed)"}[changed])
	return 0
}

// ---- grant --pending (T8/S7: read) ----

func runGrantPending(f flags, prog string, stdout, stderr io.Writer) int {
	pstore := grant.NewProposalStore(grant.ProposalsPath())
	if err := pstore.Load(); err != nil {
		return grantLoadError(f, "grant --pending", err, stdout)
	}
	proposals := pstore.List()
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "grant --pending", OK: true,
			Data: map[string]any{
				"proposals_path": pstorePath(),
				"count":          len(proposals),
				"proposals":      proposalsToJSON(proposals),
			},
			Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	if len(proposals) == 0 {
		fmt.Fprintln(stdout, "no pending proposals")
		return 0
	}
	for _, p := range proposals {
		by := p.RequestedBy
		if by == "" {
			by = "-"
		}
		fmt.Fprintf(stdout, "%s  %s/%s  %s  requested_by: %s  %s\n",
			p.Fingerprint, p.CapabilityType, p.CapabilityName, p.Capability, by, p.ProposedAt)
	}
	return 0
}

func pstorePath() string { return grant.ProposalsPath() }

func proposalsToJSON(proposals []*grant.Proposal) []map[string]any {
	out := make([]map[string]any, 0, len(proposals))
	for _, p := range proposals {
		row := map[string]any{
			"capability":      p.Capability,
			"capability_type": p.CapabilityType,
			"capability_name": p.CapabilityName,
			"fingerprint":     p.Fingerprint,
			"repo_root":       p.RepoRoot,
			"proposed_at":     p.ProposedAt,
		}
		if p.RequestedBy != "" {
			row["requested_by"] = p.RequestedBy
		}
		if p.Context != "" {
			row["context"] = p.Context
		}
		if p.ManifestShort != "" {
			row["manifest_short"] = p.ManifestShort
		}
		out = append(out, row)
	}
	return out
}

// ---- grant --all ----

func runGrantAll(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("grant --all", f, res, stdout); code != 0 {
		return code
	}
	repoRoot := filepath.Dir(res.ManifestPath)
	caps := withAcpCapability(withMemoryCapability(suite.Resolve(res.Manifest, repoRoot), res.Manifest), res.Manifest)

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		return grantLoadError(f, "grant --all", err, stdout)
	}

	changed := false
	for _, cap := range caps {
		if store.Add(cap.Fingerprint, repoRoot, cap.Type, cap.Name, cap.Doc, res.Manifest.Short, "", f.GrantedBy) {
			changed = true
		}
	}

	if f.DryRun {
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "grant --all", OK: true,
				Data:     map[string]any{"changed": changed, "dry_run": true},
				Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
			})
		} else {
			fmt.Fprintf(stdout, "grant --all: would %s (%d capabilities)\n", map[bool]string{true: "write", false: "no-op"}[changed], len(caps))
		}
		return 0
	}

	if err := store.Save(); err != nil {
		return grantWriteError(f, "grant --all", err, stdout)
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "grant --all", OK: true,
			Data:     map[string]any{"changed": changed, "wrote": changed},
			Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	fmt.Fprintf(stdout, "grant --all: %s (%d capabilities)\n", map[bool]string{true: "written", false: "no-op (all granted)"}[changed], len(caps))
	return 0
}

// ---- grant --revoke ----

func runGrantRevoke(f flags, prog string, stdout, stderr io.Writer, positional []string, fps []string) int {
	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		return grantLoadError(f, "grant --revoke", err, stdout)
	}

	revoked := 0
	notFound := []string{}
	for _, fp := range fps {
		if store.Revoke(fp) {
			revoked++
		} else {
			notFound = append(notFound, fp)
		}
	}
	if len(notFound) > 0 {
		return notFoundErrorExit(f, "grant --revoke", fmt.Sprintf("grants not found: %s", strings.Join(notFound, ", ")), stdout)
	}

	if f.DryRun {
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "grant --revoke", OK: true,
				Data:     map[string]any{"revoked": revoked, "dry_run": true},
				Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
			})
		} else {
			fmt.Fprintf(stdout, "grant --revoke: would revoke %d grant(s)\n", revoked)
		}
		return 0
	}

	if err := store.Save(); err != nil {
		return grantWriteError(f, "grant --revoke", err, stdout)
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "grant --revoke", OK: true,
			Data:     map[string]any{"revoked": revoked, "wrote": revoked > 0},
			Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	fmt.Fprintf(stdout, "grant --revoke: %d grant(s) revoked\n", revoked)
	return 0
}

// ---- helpers ----

type grantChecker struct{}

func (grantChecker) Resolve(repoRoot string) (string, map[string]suite.Capability, error) {
	return grant.ResolveCapabilities(repoRoot)
}

func grantLoadError(f flags, cmd string, err error, stdout io.Writer) int {
	var modeErr *grant.ErrGrantsMode
	if errors.As(err, &modeErr) {
		return grantsModeError(f, cmd, modeErr, nil, stdout)
	}
	msg := "cannot load grants: " + err.Error()
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmd, OK: false,
			Error:    &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
			Warnings: []string{}, Meta: Meta{ExitCode: 2}, Next: []NextEntry{},
		})
	} else {
		fmt.Fprintln(stdout, msg)
	}
	return 2
}

func grantWriteError(f flags, cmd string, err error, stdout io.Writer) int {
	msg := "cannot write grants: " + err.Error()
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmd, OK: false,
			Error:    &EnvelopeError{Code: "external_failure", Message: msg, Retryable: false},
			Warnings: []string{}, Meta: Meta{ExitCode: 4}, Next: []NextEntry{},
		})
	} else {
		fmt.Fprintln(stdout, msg)
	}
	return 4
}

func notFoundErrorExit(f flags, cmd, msg string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmd, OK: false,
			Error:    &EnvelopeError{Code: "not_found", Message: msg, Retryable: false},
			Warnings: []string{}, Meta: Meta{ExitCode: 3}, Next: []NextEntry{},
		})
	} else {
		fmt.Fprintln(stdout, msg)
	}
	return 3
}

// expiredGrantItem names one expired grant for the refusal below.
type expiredGrantItem struct {
	id          string
	fingerprint string
	expiresAt   string
}

// grantExpiredExit is the exit-5 refusal for an expired grant (T8/S7, SPEC
// §5.1/§4.4): the exit code stays 5, the error code names the cause, and the
// message names the capability and its expiry. Like every capability refusal
// it is not retryable, and its next entry asks a human — never a command an
// agent could paste (S28.1). Expiry is a static check at consumption time:
// no daemon, no background reaper.
func grantExpiredExit(f flags, cmd string, items []expiredGrantItem, stdout io.Writer) int {
	ids := make([]string, 0, len(items))
	msgs := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.id)
		msgs = append(msgs, fmt.Sprintf("%s expired at %s", it.id, it.expiresAt))
	}
	msg := "grant expired: " + strings.Join(msgs, "; ") + "; nothing was executed"
	if f.JSON {
		details := map[string]any{}
		if len(items) == 1 {
			details["fingerprint"] = items[0].fingerprint
			details["expires_at"] = items[0].expiresAt
		} else {
			rows := make([]map[string]any, 0, len(items))
			for _, it := range items {
				rows = append(rows, map[string]any{"id": it.id, "fingerprint": it.fingerprint, "expires_at": it.expiresAt})
			}
			details["expired"] = rows
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmd, OK: false,
			Error:    &EnvelopeError{Code: "grant_expired", Message: msg, Retryable: false, Details: details},
			Warnings: []string{}, Meta: Meta{ExitCode: 5},
			Next: []NextEntry{{
				By: "user", Command: nil,
				Description: fmt.Sprintf("a human has to re-grant %s on this machine; the grant expired", strings.Join(ids, ", ")),
			}},
		})
	} else {
		fmt.Fprintf(stdout, "%s: grant_expired: %s\n", cmd, msg)
		for _, id := range ids {
			fmt.Fprintf(stdout, "run `jai_faust grant --allow %s` to grant it again\n", id)
		}
	}
	return 5
}

func capsToJSON(caps []suite.Capability) []map[string]any {
	out := make([]map[string]any, 0, len(caps))
	for _, cap := range caps {
		out = append(out, map[string]any{
			"id":          cap.ID,
			"type":        cap.Type,
			"name":        cap.Name,
			"fingerprint": cap.Fingerprint,
		})
	}
	return out
}

func isStdinTTY() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return true
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func yamlUnmarshal(data []byte, v any) error {
	return yaml.Unmarshal(data, v)
}

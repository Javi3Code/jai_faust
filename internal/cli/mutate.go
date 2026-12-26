package cli

// add / edit / rm mutate the committed jai_faust.yml (SPEC §4.3 rows, T33/S10).
// Every mutation goes through internal/atomicfs (invariant 3: temp + fsync +
// re-read + validate + rename, serialized by an advisory lock) and the staged
// bytes are re-validated in full before the rename: a mutation that would
// produce an invalid manifest fails with exit 2 (config_invalid) and leaves
// the original byte-identical.
//
// Entries are addressed by section and name/short/key, never by list position
// ("No indices as identity"). The one documented exception: nameless lists
// (stack, boundaries lists, skills, docs, permission lists) are addressed by
// integer position for edit, because they carry no name to address them by;
// add and rm address them by token/value. SPEC is silent there; recorded in
// T33.
//
// Idempotency (invariant 5, SPEC §4.3/§4.5): adding an entry identical to an
// existing one is a no-op (changed:false, exit 0); editing a field to its
// current value is a no-op; removing an absent key writes nothing (exit 3,
// or 0 with --if-exists). A mutation is only written when the encoded bytes
// differ from the bytes on disk, so a converged run never touches the file.
//
// Invariant 12 (stable handles): renaming `short` requires --force. It is
// reported as short_changed (text and envelope data) and marks existing
// grants stale — recorded as the data.grants_stale marker plus a warning and
// a next hint for T37 consumption; grants do not exist before v4, so no
// grants file is ever read or written here.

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

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
	"github.com/Javi3Code/jai_faust/v2/internal/index"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
	"gopkg.in/yaml.v3"
)

// mutationCmdKeys mirrors internal/validate's command-key rule (the map is
// unexported there; keeping add's check identical means a bad key fails as
// usage before anything is staged).
var mutationCmdKeys = map[string]bool{"build": true, "test": true, "lint": true, "run": true}

// mutationData is the data payload of the add/edit/rm envelopes. field is the
// addressed manifest field (e.g. "commands.build", "boundaries.deny_paths");
// dry_run appears only under --dry-run; short_changed and grants_stale appear
// only on an edit that renamed short with --force (invariant 12).
type mutationData struct {
	Path         string `json:"path"`
	Changed      bool   `json:"changed"`
	Field        string `json:"field"`
	DryRun       bool   `json:"dry_run,omitempty"`
	ShortChanged *bool  `json:"short_changed,omitempty"`
	GrantsStale  *bool  `json:"grants_stale,omitempty"`
}

// mutationCtx locates the manifest under mutation.
type mutationCtx struct {
	mp       string // absolute manifest path
	repoRoot string // directory containing it
}

// mutationResult is what one mutation produced: the addressed field, an
// optional detail (the token/value added or removed), the verb for the text
// report (added|set|unset|removed|absent|unchanged), and the encoded bytes to
// write (nil = no write: no-op, absent, or converged).
type mutationResult struct {
	field   string
	detail  string
	action  string
	encoded []byte
	short   *shortChange
}

// shortChange reports a short rename detected against the machine index
// (invariant 12): the index records the short of this repo root; a rename
// away from the recorded value is short_changed.
type shortChange struct {
	recorded string // short the index records for this repo root
	own      string // short the mutated manifest declares
}

// mutation error taxonomy: each maps to one documented exit code.
type notFoundError struct{ msg string }

func (e *notFoundError) Error() string { return e.msg }

type usageErrorValue struct{ msg string }

func (e *usageErrorValue) Error() string { return e.msg }

type configInvalidError struct {
	issues   []manifest.Issue
	warnings []string
}

func (e *configInvalidError) Error() string {
	return fmt.Sprintf("%d violation(s)", len(e.issues))
}

// runMutation is the shared pipeline of add/edit/rm: load and validate the
// existing manifest, mutate it in memory, decide the write by comparing the
// encoded bytes with the bytes on disk, commit atomically with a staged
// re-validation, and report. mutate receives the parsed manifest and the
// mutation context.
func runMutation(f flags, cmdName, prog string, stdout, stderr io.Writer,
	mutate func(ctx *mutationCtx, m *manifest.Manifest) (*mutationResult, error)) int {

	ctx, m, code := loadMutation(f, cmdName, stdout)
	if code != 0 {
		return code
	}
	// Canonical encoding of the manifest as loaded: the no-op decision is
	// semantic (canonical vs canonical), never byte-for-byte against a
	// hand-written file — yaml.v3 re-quotes scalars ("." -> .), so raw-byte
	// comparison would turn every converged run into a write.
	origEncoded, origEncErr := manifest.Encode(m)
	if origEncErr != nil {
		return mutationWriteFailure(f, cmdName, ctx.mp, origEncErr, stdout)
	}
	res, err := mutate(ctx, m)
	if err != nil {
		return mutationError(f, cmdName, prog, ctx, err, stdout, stderr)
	}

	changed := res.encoded != nil && !bytes.Equal(origEncoded, res.encoded)
	if !changed {
		// Converged no-op: never touch the file (invariant 5). The reported
		// verb becomes "unchanged" ("absent" stays: rm --if-exists).
		if res.action != "absent" {
			res.action = "unchanged"
		}
		res.encoded = nil
	}

	if f.DryRun {
		// Dry-run performs no write: the effect is checked in memory (structural
		// decode, ${VAR} grammar, path shape, index uniqueness) and printed.
		// Full §3.5 semantic checks run in the staged validation of the real
		// write; recorded in T33 as the dry-run limitation.
		issues, warnings := dryRunCheck(f, ctx, res.encoded)
		if len(issues) > 0 {
			return manifestFailure(cmdName, f, &validate.Result{
				ManifestPath: ctx.mp,
				Violations:   issues,
				Warnings:     warnings,
			}, stdout)
		}
		writeMutationSuccess(f, cmdName, ctx.mp, res, changed, f.DryRun, warnings, stdout)
		return 0
	}
	if !changed {
		writeMutationSuccess(f, cmdName, ctx.mp, res, false, false, nil, stdout)
		return 0
	}

	// ── real write: atomicfs stages the bytes, re-reads them, re-validates
	// the full manifest against the staged file, and only then renames
	// (invariant 3). A rejection leaves the original byte-identical. ──────
	var stagedIssues []manifest.Issue
	var stagedWarnings []string
	err = atomicfs.Write(ctx.mp, res.encoded, 0o644, func(staged string) error {
		vres := validate.Run(validate.Options{ManifestPath: staged, ConfigPath: f.Config})
		if vres.NotFound {
			return errors.New("staged manifest unreadable")
		}
		applyIndexUniqueness(f, vres)
		stagedIssues, stagedWarnings = vres.Violations, vres.Warnings
		if len(vres.Violations) > 0 {
			return errors.New("mutated manifest is invalid")
		}
		return nil
	})
	if err != nil {
		if len(stagedIssues) > 0 {
			// The staged re-validation rejected the mutation: config_invalid,
			// the original stays byte-identical (failure injection target).
			return manifestFailure(cmdName, f, &validate.Result{
				ManifestPath: ctx.mp,
				Violations:   stagedIssues,
				Warnings:     stagedWarnings,
			}, stdout)
		}
		return mutationWriteFailure(f, cmdName, ctx.mp, err, stdout)
	}
	writeMutationSuccess(f, cmdName, ctx.mp, res, true, false, stagedWarnings, stdout)
	return 0
}

// mutationError maps a mutation failure onto the documented exit codes.
func mutationError(f flags, cmdName, prog string, ctx *mutationCtx, err error, stdout, stderr io.Writer) int {
	var nf *notFoundError
	if errors.As(err, &nf) {
		return mutationNotFound(f, cmdName, nf.msg, stdout)
	}
	var ue *usageErrorValue
	if errors.As(err, &ue) {
		return usageError(prog, f, ue.msg, cmdName, stdout, stderr)
	}
	var ci *configInvalidError
	if errors.As(err, &ci) {
		return manifestFailure(cmdName, f, &validate.Result{
			ManifestPath: ctx.mp,
			Violations:   ci.issues,
			Warnings:     ci.warnings,
		}, stdout)
	}
	return mutationWriteFailure(f, cmdName, ctx.mp, err, stdout)
}

// loadMutation reads and validates the manifest before any mutation runs. An
// absent manifest is not_found (exit 3); an invalid one is config_invalid
// (exit 2) and is never mutated.
func loadMutation(f flags, cmdName string, stdout io.Writer) (*mutationCtx, *manifest.Manifest, int) {
	mp := resolveManifestPath(f, nil)
	absMP, err := filepath.Abs(mp)
	if err != nil {
		return nil, nil, mutationWriteFailure(f, cmdName, absMP, err, stdout)
	}
	repoRoot := filepath.Dir(absMP)
	res := validate.Run(validate.Options{ManifestPath: absMP, ConfigPath: f.Config})
	if code := manifestFailure(cmdName, f, res, stdout); code != 0 {
		return nil, nil, code
	}
	applyIndexUniqueness(f, res)
	if code := manifestFailure(cmdName, f, res, stdout); code != 0 {
		return nil, nil, code
	}
	return &mutationCtx{mp: absMP, repoRoot: repoRoot}, res.Manifest, 0
}

// dryRunCheck checks the encoded mutation in memory without touching the
// filesystem: strict decode, ${VAR} grammar and path shape (the same checks
// init runs under --dry-run), and index uniqueness.
func dryRunCheck(f flags, ctx *mutationCtx, encoded []byte) ([]manifest.Issue, []string) {
	if encoded == nil {
		return nil, nil
	}
	m2, pissues := manifest.Parse(encoded)
	if m2 == nil {
		return pissues, nil
	}
	issues, warnings := generatedManifestIssues(m2, ctx.repoRoot, f.Config)
	res := &validate.Result{ManifestPath: ctx.mp, Manifest: m2}
	applyIndexUniqueness(f, res)
	issues = append(issues, res.Violations...)
	warnings = append(warnings, res.Warnings...)
	return issues, warnings
}

// shortWarning is the invariant-12 warning carried in the envelope and text.
func (r *mutationResult) shortWarning() []string {
	if r.short == nil {
		return nil
	}
	return []string{fmt.Sprintf(
		"short_changed: short %q -> %q; existing grants for this workspace are stale and must be re-granted",
		r.short.recorded, r.short.own)}
}

// writeMutationSuccess emits the success envelope or the text report.
func writeMutationSuccess(f flags, cmdName string, mp string, res *mutationResult,
	changed, dryRun bool, warnings []string, stdout io.Writer) {
	if f.JSON {
		data := mutationData{Path: mp, Changed: changed, Field: res.field, DryRun: dryRun}
		if res.short != nil {
			t := true
			data.ShortChanged = &t
			data.GrantsStale = &t
		}
		allWarnings := append(append([]string{}, nonNil(warnings)...), res.shortWarning()...)
		next := []NextEntry{}
		if res.short != nil {
			next = append(next, NextEntry{
				By: "user", Command: nil,
				Description: "review the grants that reference the old short; they are marked stale and never silently retargeted",
			})
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: true,
			Data: data, Warnings: allWarnings, Meta: Meta{ExitCode: 0}, Next: next,
		})
		return
	}
	// Text mode: <field>: <verb>, or "would <verb> <field>" under --dry-run.
	verb := map[string]string{"added": "add", "set": "set", "unset": "unset", "removed": "remove"}[res.action]
	switch {
	case dryRun && changed:
		if res.detail != "" {
			fmt.Fprintf(stdout, "would %s %s %s\n", verb, res.field, res.detail)
		} else {
			fmt.Fprintf(stdout, "would %s %s\n", verb, res.field)
		}
	case changed:
		if res.detail != "" {
			fmt.Fprintf(stdout, "%s: %s %s\n", res.field, res.action, res.detail)
		} else {
			fmt.Fprintf(stdout, "%s: %s\n", res.field, res.action)
		}
	default:
		fmt.Fprintf(stdout, "%s: %s\n", res.field, res.action)
	}
	for _, w := range warnings {
		fmt.Fprintf(stdout, "warning: %s\n", w)
	}
	for _, w := range res.shortWarning() {
		fmt.Fprintf(stdout, "%s\n", w)
		fmt.Fprintln(stdout, "existing grants for this workspace are stale; they are never silently retargeted")
	}
}

// mutationNotFound is exit 3: the addressed object does not exist.
func mutationNotFound(f flags, cmdName, msg string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  cmdName,
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      "not_found",
				Message:   msg,
				Retryable: false,
			},
			Meta: Meta{ExitCode: 3},
			Next: []NextEntry{{
				By:          "agent",
				Command:     nil,
				Description: "inspect the manifest (jai_faust ls / jai_faust show) to find the right address, or pass --if-exists on rm",
			}},
		})
		return 3
	}
	fmt.Fprintf(stdout, "not_found: %s\n", msg)
	return 3
}

// mutationWriteFailure is exit 4: the atomic write itself failed. The
// original target is byte-identical and no temp litter remains (atomicfs).
func mutationWriteFailure(f flags, cmdName, path string, err error, stdout io.Writer) int {
	msg := fmt.Sprintf("cannot write %s: %v", path, err)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  cmdName,
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code: "external_failure", Message: msg, Path: path, Retryable: false,
			},
			Meta: Meta{ExitCode: 4},
			Next: []NextEntry{{
				By: "user", Command: nil,
				Description: "fix the filesystem error, then re-run the command",
			}},
		})
		return 4
	}
	fmt.Fprintln(stdout, filepath.Base(path)+": WRITE FAILED")
	fmt.Fprintln(stdout, err)
	return 4
}

// detectShortChange compares the mutated manifest's short against the value
// the machine index records for this repo root (invariant 12). No index (or
// no entry for this root) means nothing is recorded: the rename is an
// ordinary edit (invariant 10: the index is a cache).
func detectShortChange(f flags, ctx *mutationCtx, m *manifest.Manifest) *shortChange {
	idxPath := f.Index
	if idxPath == "" {
		idxPath = index.DefaultIndexPath()
	}
	idx, err := index.Load(idxPath)
	if err != nil || idx == nil {
		return nil
	}
	ownRoot := filepath.Dir(ctx.mp)
	if resolved, rerr := filepath.EvalSymlinks(ownRoot); rerr == nil {
		ownRoot = resolved
	}
	for _, e := range idx.Entries {
		if e.Path != ownRoot {
			continue
		}
		if e.Short != m.Short {
			return &shortChange{recorded: e.Short, own: m.Short}
		}
		return nil
	}
	return nil
}

// ── add ──────────────────────────────────────────────────────────────────

// runAdd implements `jai_faust add <section> ...` (SPEC §4.3): an entry is
// addressed by section and name/short/key/token, never by list position.
// Adding an entry identical to an existing one is a no-op (changed:false,
// exit 0). Structured entries (services, mcp, subagents, links) take one
// JSON payload; the manifest itself stays YAML.
func runAdd(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	args := positional[1:]
	if len(args) == 0 {
		return usageError(prog, f, "add: a section is required (commands, services, boundaries, stack, tooling, context)", "add", stdout, stderr)
	}
	section := args[0]
	rest := args[1:]
	switch section {
	case "commands", "services", "boundaries", "stack", "tooling", "context":
	default:
		return usageError(prog, f, fmt.Sprintf("add: unknown section %q (commands, services, boundaries, stack, tooling, context)", section), "add", stdout, stderr)
	}

	return runMutation(f, "add", prog, stdout, stderr,
		func(ctx *mutationCtx, m *manifest.Manifest) (*mutationResult, error) {
			var (
				field  string
				detail string
				err    error
			)
			switch section {
			case "commands":
				field, detail, err = addCommand(m, rest)
			case "services":
				field, detail, err = addService(m, rest)
			case "boundaries":
				field, detail, err = addBoundary(m, rest)
			case "stack":
				field, detail, err = addStackToken(m, rest)
			case "tooling":
				field, detail, err = addTooling(m, rest)
			case "context":
				field, detail, err = addContext(m, rest)
			}
			if err != nil {
				return nil, err
			}
			// An identical entry is a no-op: the add functions leave the manifest
			// unchanged, so the canonical comparison in runMutation reports
			// changed:false (SPEC §4.3 add row).
			encoded, encErr := manifest.Encode(m)
			if encErr != nil {
				return nil, encErr
			}
			return &mutationResult{field: field, detail: detail, action: "added", encoded: encoded}, nil
		})
}

// addCommand adds commands.<key> as a shorthand command. A key that already
// exists with the same value is a no-op; with a different value the add is
// refused (use jai_faust edit) — overwriting a command silently is destructive.
func addCommand(m *manifest.Manifest, rest []string) (field, detail string, err error) {
	if len(rest) == 0 {
		return "", "", &usageErrorValue{msg: "add commands: the command key is required"}
	}
	if len(rest) > 2 {
		return "", "", &usageErrorValue{msg: "add commands: too many arguments"}
	}
	key := rest[0]
	if !mutationCmdKeys[key] && !strings.HasPrefix(key, "x-") {
		return "", "", &usageErrorValue{msg: fmt.Sprintf("add commands: key %q is not build/test/lint/run and does not start with x-", key)}
	}
	if len(rest) < 2 {
		return "", "", &usageErrorValue{msg: "add commands: the command value is required"}
	}
	value := rest[1]
	if m.Commands == nil {
		m.Commands = map[string]*manifest.Command{}
	}
	if existing, ok := m.Commands[key]; ok {
		if commandValue(existing) == value {
			return "commands." + key, "", nil // identical entry: no-op
		}
		return "", "", &usageErrorValue{msg: fmt.Sprintf("add commands: commands.%s already exists with a different value; use jai_faust edit to change it", key)}
	}
	m.Commands[key] = &manifest.Command{Shorthand: value}
	return "commands." + key, "", nil
}

func commandValue(c *manifest.Command) string {
	if c.Shorthand != "" {
		return c.Shorthand
	}
	return c.Cmd
}

// addService appends a service. An identical service (same name, same
// definition) is a no-op; a different service under the same name is applied
// and then rejected by the staged validation with service_name_dup (exit 2,
// no write) — the stable §3.5 code does the reporting, not add.
func addService(m *manifest.Manifest, rest []string) (field, detail string, err error) {
	if len(rest) != 1 {
		return "", "", &usageErrorValue{msg: "add services: exactly one JSON entry payload is required"}
	}
	svc, derr := decodeEntry[manifest.Service](rest[0])
	if derr != nil {
		return "", "", &usageErrorValue{msg: "add services: invalid entry payload: " + derr.Error()}
	}
	if svc.Name == "" {
		return "", "", &usageErrorValue{msg: "add services: the entry requires a name"}
	}
	if svc.Cmd == "" {
		return "", "", &usageErrorValue{msg: "add services: the entry requires a cmd"}
	}
	for _, existing := range m.Services {
		if existing.Name == svc.Name && sameEntry(existing, svc) {
			return "services." + svc.Name, "", nil // identical entry: no-op
		}
	}
	m.Services = append(m.Services, svc)
	return "services." + svc.Name, "", nil
}

func addBoundary(m *manifest.Manifest, rest []string) (field, detail string, err error) {
	if len(rest) != 2 {
		return "", "", &usageErrorValue{msg: "add boundaries: a field (deny_paths, deny_commands) and one token are required"}
	}
	fieldName, token := rest[0], rest[1]
	var list *[]string
	switch fieldName {
	case "deny_paths":
		if m.Boundaries == nil {
			m.Boundaries = &manifest.Boundaries{}
		}
		list = &m.Boundaries.DenyPaths
	case "deny_commands":
		if m.Boundaries == nil {
			m.Boundaries = &manifest.Boundaries{}
		}
		list = &m.Boundaries.DenyCommands
	default:
		return "", "", &usageErrorValue{msg: fmt.Sprintf("add boundaries: field %q is not deny_paths or deny_commands", fieldName)}
	}
	for _, existing := range *list {
		if existing == token {
			return "boundaries." + fieldName, "", nil // identical entry: no-op
		}
	}
	*list = append(*list, token)
	return "boundaries." + fieldName, token, nil
}

func addStackToken(m *manifest.Manifest, rest []string) (field, detail string, err error) {
	if len(rest) != 1 {
		return "", "", &usageErrorValue{msg: "add stack: the stack token is required"}
	}
	token := rest[0]
	for _, existing := range m.Stack {
		if existing == token {
			return "stack", "", nil // identical entry: no-op
		}
	}
	m.Stack = append(m.Stack, token)
	return "stack", token, nil
}

func addTooling(m *manifest.Manifest, rest []string) (field, detail string, err error) {
	if len(rest) == 0 {
		return "", "", &usageErrorValue{msg: "add tooling: a field (mcp, skills, subagents, permissions, model) is required"}
	}
	fieldName := rest[0]
	sub := rest[1:]
	switch fieldName {
	case "mcp":
		if len(sub) != 1 {
			return "", "", &usageErrorValue{msg: "add tooling mcp: exactly one JSON entry payload is required"}
		}
		srv, derr := decodeEntry[manifest.MCPServer](rest[1])
		if derr != nil {
			return "", "", &usageErrorValue{msg: "add tooling mcp: invalid entry payload: " + derr.Error()}
		}
		if srv.Name == "" {
			return "", "", &usageErrorValue{msg: "add tooling mcp: the entry requires a name"}
		}
		if m.Tooling == nil {
			m.Tooling = &manifest.Tooling{}
		}
		for _, existing := range m.Tooling.MCP {
			if existing.Name == srv.Name && sameEntry(existing, srv) {
				return "tooling.mcp", "", nil
			}
		}
		m.Tooling.MCP = append(m.Tooling.MCP, srv)
		return "tooling.mcp", srv.Name, nil
	case "skills":
		if len(sub) != 1 {
			return "", "", &usageErrorValue{msg: "add tooling skills: one repo-relative path is required"}
		}
		path := sub[0]
		if m.Tooling == nil {
			m.Tooling = &manifest.Tooling{}
		}
		for _, existing := range m.Tooling.Skills {
			if existing == path {
				return "tooling.skills", "", nil
			}
		}
		m.Tooling.Skills = append(m.Tooling.Skills, path)
		return "tooling.skills", path, nil
	case "subagents":
		if len(sub) != 1 {
			return "", "", &usageErrorValue{msg: "add tooling subagents: exactly one JSON entry payload is required"}
		}
		sa, derr := decodeEntry[manifest.Subagent](rest[1])
		if derr != nil {
			return "", "", &usageErrorValue{msg: "add tooling subagents: invalid entry payload: " + derr.Error()}
		}
		if sa.Name == "" {
			return "", "", &usageErrorValue{msg: "add tooling subagents: the entry requires a name"}
		}
		if m.Tooling == nil {
			m.Tooling = &manifest.Tooling{}
		}
		for _, existing := range m.Tooling.Subagents {
			if existing.Name == sa.Name {
				// No §3.5 duplicate code exists for subagents: refuse instead
				// of creating a silent duplicate (recorded in T33).
				return "", "", &usageErrorValue{msg: fmt.Sprintf("add tooling subagents: subagent %q already exists; use jai_faust rm to replace it", sa.Name)}
			}
		}
		m.Tooling.Subagents = append(m.Tooling.Subagents, sa)
		return "tooling.subagents", sa.Name, nil
	case "permissions":
		if len(sub) != 2 {
			return "", "", &usageErrorValue{msg: "add tooling permissions: an allow|deny field and one token are required"}
		}
		permField, token := sub[0], sub[1]
		if m.Tooling == nil {
			m.Tooling = &manifest.Tooling{}
		}
		if m.Tooling.Permissions == nil {
			m.Tooling.Permissions = &manifest.Permissions{}
		}
		var list *[]string
		switch permField {
		case "allow":
			list = &m.Tooling.Permissions.Allow
		case "deny":
			list = &m.Tooling.Permissions.Deny
		default:
			return "", "", &usageErrorValue{msg: fmt.Sprintf("add tooling permissions: field %q is not allow or deny", permField)}
		}
		for _, existing := range *list {
			if existing == token {
				return "tooling.permissions." + permField, "", nil
			}
		}
		*list = append(*list, token)
		return "tooling.permissions." + permField, token, nil
	case "model":
		if len(sub) != 2 {
			return "", "", &usageErrorValue{msg: "add tooling model: a hint and a reason are required"}
		}
		hint, reason := sub[0], sub[1]
		if m.Tooling == nil {
			m.Tooling = &manifest.Tooling{}
		}
		if m.Tooling.Model != nil && m.Tooling.Model.Hint == hint {
			return "tooling.model", "", nil
		}
		m.Tooling.Model = &manifest.Model{Hint: hint, Reason: reason}
		return "tooling.model", hint, nil
	default:
		return "", "", &usageErrorValue{msg: fmt.Sprintf("add tooling: field %q is not mcp/skills/subagents/permissions/model", fieldName)}
	}
}

func addContext(m *manifest.Manifest, rest []string) (field, detail string, err error) {
	if len(rest) == 0 {
		return "", "", &usageErrorValue{msg: "add context: a field (links, docs) is required"}
	}
	fieldName := rest[0]
	sub := rest[1:]
	switch fieldName {
	case "links":
		if len(sub) != 1 {
			return "", "", &usageErrorValue{msg: "add context links: exactly one JSON entry payload is required"}
		}
		link, derr := decodeEntry[manifest.Link](rest[1])
		if derr != nil {
			return "", "", &usageErrorValue{msg: "add context links: invalid entry payload: " + derr.Error()}
		}
		if link.Title == "" {
			return "", "", &usageErrorValue{msg: "add context links: the entry requires a title"}
		}
		if m.Context == nil {
			m.Context = &manifest.Context{}
		}
		for _, existing := range m.Context.Links {
			if existing.Title == link.Title {
				if existing.URL == link.URL {
					return "context.links", "", nil
				}
				// No §3.5 duplicate code for links: refuse (recorded in T33).
				return "", "", &usageErrorValue{msg: fmt.Sprintf("add context links: link %q already exists with a different url; use jai_faust edit to change it", link.Title)}
			}
		}
		m.Context.Links = append(m.Context.Links, link)
		return "context.links", link.Title, nil
	case "docs":
		if len(sub) != 1 {
			return "", "", &usageErrorValue{msg: "add context docs: one repo-relative path is required"}
		}
		doc := sub[0]
		if m.Context == nil {
			m.Context = &manifest.Context{}
		}
		for _, existing := range m.Context.Docs {
			if existing == doc {
				return "context.docs", "", nil
			}
		}
		m.Context.Docs = append(m.Context.Docs, doc)
		return "context.docs", doc, nil
	default:
		return "", "", &usageErrorValue{msg: fmt.Sprintf("add context: field %q is not links or docs", fieldName)}
	}
}

// decodeEntry strictly decodes a JSON entry payload (the envelope language is
// JSON; the manifest itself stays YAML).
func decodeEntry[T any](payload string) (T, error) {
	var v T
	dec := json.NewDecoder(strings.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, err
	}
	if dec.More() {
		return v, errors.New("trailing data after the entry payload")
	}
	return v, nil
}

// sameEntry compares two structured entries by their canonical YAML encoding
// (deterministic key order, no timestamps — internal/manifest guarantees).
func sameEntry(a, b any) bool {
	ab, err1 := yaml.Marshal(a)
	bb, err2 := yaml.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(ab, bb)
}

// ── edit ─────────────────────────────────────────────────────────────────

// keyRef is a parsed edit address: a section, an optional entry key (command
// key, service name, deny field, subagent/mcp name, links/docs), an optional
// sub-field (permissions allow|deny), an optional field within the entry, and
// an optional integer position for nameless lists.
type keyRef struct {
	section string
	key     string // entry identifier within the section
	sub     string // permissions allow|deny
	field   string // field within the entry ("" = address the entry itself)
	index   int    // integer position for nameless lists (-1 = not used)
}

func parseKey(key string) (keyRef, error) {
	parts := strings.Split(key, ".")
	switch parts[0] {
	case "version", "name", "short", "purpose", "path":
		if len(parts) != 1 {
			return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit: %q has no sub-fields", key)}
		}
		return keyRef{section: parts[0]}, nil
	case "stack":
		if len(parts) != 2 {
			return keyRef{}, &usageErrorValue{msg: "edit stack: the integer position is required (stack.<index>)"}
		}
		i, cerr := strconv.Atoi(parts[1])
		if cerr != nil || i < 0 {
			return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit stack: %q is not a non-negative integer position", parts[1])}
		}
		return keyRef{section: "stack", index: i}, nil
	case "commands":
		if len(parts) != 2 && len(parts) != 3 {
			return keyRef{}, &usageErrorValue{msg: "edit commands: the key is required (commands.<key>[.<field>])"}
		}
		ref := keyRef{section: "commands", key: parts[1]}
		if len(parts) == 3 {
			ref.field = parts[2]
		}
		return ref, nil
	case "services":
		if len(parts) != 2 && len(parts) != 3 {
			return keyRef{}, &usageErrorValue{msg: "edit services: the name is required (services.<name>[.<field>])"}
		}
		ref := keyRef{section: "services", key: parts[1]}
		if len(parts) == 3 {
			ref.field = parts[2]
		}
		return ref, nil
	case "boundaries":
		if len(parts) != 2 && len(parts) != 3 {
			return keyRef{}, &usageErrorValue{msg: "edit boundaries: the field is required (boundaries.<field>[.<index>])"}
		}
		switch parts[1] {
		case "deny_paths", "deny_commands":
		default:
			return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit boundaries: field %q is not deny_paths or deny_commands", parts[1])}
		}
		ref := keyRef{section: "boundaries", key: parts[1]}
		if len(parts) == 3 {
			i, cerr := strconv.Atoi(parts[2])
			if cerr != nil || i < 0 {
				return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit boundaries: %q is not a non-negative integer position", parts[2])}
			}
			ref.index = i
		}
		return ref, nil
	case "tooling":
		if len(parts) < 2 {
			return keyRef{}, &usageErrorValue{msg: "edit tooling: the field is required (tooling.<field>...)"}
		}
		switch parts[1] {
		case "mcp", "skills", "subagents", "permissions", "model":
		default:
			return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit tooling: field %q is not mcp/skills/subagents/permissions/model", parts[1])}
		}
		ref := keyRef{section: "tooling", key: parts[1]}
		switch parts[1] {
		case "model":
			if len(parts) != 3 {
				return keyRef{}, &usageErrorValue{msg: "edit tooling model: the field is required (tooling.model.<hint|reason>)"}
			}
			switch parts[2] {
			case "hint", "reason":
			default:
				return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit tooling model: field %q is not hint or reason", parts[2])}
			}
			ref.field = parts[2]
			return ref, nil
		case "permissions":
			if len(parts) != 3 && len(parts) != 4 {
				return keyRef{}, &usageErrorValue{msg: "edit tooling permissions: the allow|deny field is required (tooling.permissions.<allow|deny>[.<index>])"}
			}
			switch parts[2] {
			case "allow", "deny":
			default:
				return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit tooling permissions: field %q is not allow or deny", parts[2])}
			}
			ref.sub = parts[2]
			if len(parts) == 4 {
				i, cerr := strconv.Atoi(parts[3])
				if cerr != nil || i < 0 {
					return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit tooling permissions: %q is not a non-negative integer position", parts[3])}
				}
				ref.index = i
			}
			return ref, nil
		case "skills":
			if len(parts) == 3 {
				i, cerr := strconv.Atoi(parts[2])
				if cerr != nil || i < 0 {
					return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit tooling skills: %q is not a non-negative integer position", parts[2])}
				}
				ref.index = i
			}
			return ref, nil
		default:
			// subagents, mcp: optional entry name + field.
			if len(parts) > 3 {
				return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit tooling %s: too many parts", parts[1])}
			}
			if len(parts) == 3 {
				ref.field = parts[2]
			}
			return ref, nil
		}
	case "context":
		if len(parts) < 2 {
			return keyRef{}, &usageErrorValue{msg: "edit context: the field is required (context.<field>...)"}
		}
		switch parts[1] {
		case "links", "docs":
		default:
			return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit context: field %q is not links or docs", parts[1])}
		}
		ref := keyRef{section: "context", key: parts[1]}
		if len(parts) > 3 {
			return keyRef{}, &usageErrorValue{msg: "edit context: too many parts"}
		}
		if len(parts) == 3 {
			i, cerr := strconv.Atoi(parts[2])
			if cerr != nil || i < 0 {
				return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit context: %q is not a non-negative integer position", parts[2])}
			}
			ref.index = i
		}
		if len(parts) == 4 {
			ref.field = parts[3]
		}
		return ref, nil
	default:
		return keyRef{}, &usageErrorValue{msg: fmt.Sprintf("edit: unknown section %q (version, name, short, purpose, path, stack, commands, services, boundaries, tooling, context)", parts[0])}
	}
}

func runEdit(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) < 2 {
		return usageError(prog, f, "edit: the key is required (jai_faust edit <key> --set k=v / --unset k)", "edit", stdout, stderr)
	}
	key := positional[1]
	ref, perr := parseKey(key)
	if perr != nil {
		var ue *usageErrorValue
		if errors.As(perr, &ue) {
			return usageError(prog, f, ue.msg, "edit", stdout, stderr)
		}
		return usageError(prog, f, perr.Error(), "edit", stdout, stderr)
	}
	if len(f.EditSet) == 0 && len(f.EditUnset) == 0 {
		return usageError(prog, f, "edit: at least one --set or --unset is required", "edit", stdout, stderr)
	}
	for _, s := range f.EditSet {
		if !strings.Contains(s, "=") {
			return usageError(prog, f, fmt.Sprintf("edit: --set requires k=v, got %q", s), "edit", stdout, stderr)
		}
	}

	return runMutation(f, "edit", prog, stdout, stderr,
		func(ctx *mutationCtx, m *manifest.Manifest) (*mutationResult, error) {
			oldShort := m.Short
			field := editField(ref, "")
			action := "set"
			for _, s := range f.EditSet {
				k, v, _ := strings.Cut(s, "=")
				if err := applySet(m, ref, k, v); err != nil {
					return nil, err
				}
				field = editField(ref, k)
				action = "set"
			}
			for _, u := range f.EditUnset {
				if err := applyUnset(m, ref, u); err != nil {
					return nil, err
				}
				field = editField(ref, u)
				action = "unset"
			}
			encoded, encErr := manifest.Encode(m)
			if encErr != nil {
				return nil, encErr
			}
			var sc *shortChange
			if ref.section == "short" && m.Short != oldShort {
				sc = detectShortChange(f, ctx, m)
				if sc != nil && !f.Force {
					// Invariant 12: a short rename requires --force; without it
					// the mutation is refused as a short_changed violation
					// (SPEC §3.5) and nothing is written.
					return nil, &configInvalidError{issues: []manifest.Issue{{
						Code:    "short_changed",
						Message: fmt.Sprintf("short %q -> %q renames the stable handle; --force is required (invariant 12); existing grants are marked stale and never silently retargeted", sc.recorded, sc.own),
						Field:   "short",
					}}}
				}
			}
			return &mutationResult{field: field, action: action, encoded: encoded, short: sc}, nil
		})
}

// editField is the reported field of an edit address. k is the --set/--unset
// field name when the address carries one (commands, services, entries);
// "" reports the address alone.
func editField(ref keyRef, k string) string {
	switch ref.section {
	case "version", "name", "short", "purpose", "path":
		return ref.section
	case "stack":
		return "stack"
	case "commands", "services":
		if k != "" {
			return ref.section + "." + ref.key + "." + k
		}
		return ref.section + "." + ref.key
	case "boundaries":
		return "boundaries." + ref.key
	case "tooling":
		switch ref.key {
		case "model":
			return "tooling.model." + ref.field
		case "permissions":
			return "tooling.permissions." + ref.sub
		case "skills":
			return "tooling.skills"
		default:
			// subagents, mcp: ref.field holds the entry name.
			if k != "" {
				return "tooling." + ref.key + "." + ref.field + "." + k
			}
			return "tooling." + ref.key + "." + ref.field
		}
	case "context":
		switch ref.key {
		case "docs":
			return "context.docs"
		case "links":
			if k != "" {
				return fmt.Sprintf("context.links.%d.%s", ref.index, k)
			}
			return fmt.Sprintf("context.links.%d", ref.index)
		}
	}
	return ref.section
}

// applySet sets one field of the addressed entry. k is the field name; v the
// new value. Types follow SPEC §3.3: integers for timeout_s,
// max_output_bytes, readiness.port and stop.timeout_s; strings elsewhere.
func applySet(m *manifest.Manifest, ref keyRef, k, v string) error {
	switch ref.section {
	case "version":
		if k != "version" {
			return &usageErrorValue{msg: "edit version: the --set field must be version"}
		}
		n, err := strconv.Atoi(v)
		if err != nil || n != 1 {
			return &usageErrorValue{msg: "edit version: the only supported version is 1"}
		}
		m.Version = n
		return nil
	case "name":
		if k != "name" {
			return &usageErrorValue{msg: "edit name: the --set field must be name"}
		}
		m.Name = v
		return nil
	case "short":
		if k != "short" {
			return &usageErrorValue{msg: "edit short: the --set field must be short"}
		}
		m.Short = v
		return nil
	case "purpose":
		if k != "purpose" {
			return &usageErrorValue{msg: "edit purpose: the --set field must be purpose"}
		}
		m.Purpose = v
		return nil
	case "path":
		if k != "path" {
			return &usageErrorValue{msg: "edit path: the --set field must be path"}
		}
		m.Path = v
		return nil
	case "stack":
		if k != strconv.Itoa(ref.index) {
			return &usageErrorValue{msg: fmt.Sprintf("edit stack: the --set field must be the position %d", ref.index)}
		}
		if ref.index >= len(m.Stack) {
			return &notFoundError{msg: fmt.Sprintf("stack.%d does not exist (stack has %d entries)", ref.index, len(m.Stack))}
		}
		m.Stack[ref.index] = v
		return nil
	case "commands":
		cmd, ok := m.Commands[ref.key]
		if !ok {
			return &notFoundError{msg: "commands." + ref.key + " does not exist"}
		}
		switch k {
		case "cmd":
			cmd.Cmd = v
			cmd.Shorthand = ""
		case "cwd":
			cmd.Cwd = v
		case "timeout_s":
			n, err := strconv.Atoi(v)
			if err != nil {
				return &usageErrorValue{msg: fmt.Sprintf("edit: timeout_s requires an integer, got %q", v)}
			}
			cmd.TimeoutS = &n
		case "stdin_mode":
			cmd.StdinMode = v
		case "max_output_bytes":
			n, err := strconv.Atoi(v)
			if err != nil {
				return &usageErrorValue{msg: fmt.Sprintf("edit: max_output_bytes requires an integer, got %q", v)}
			}
			cmd.MaxOutputBytes = &n
		case "require_tools":
			cmd.RequireTools = splitList(v)
		default:
			if strings.HasPrefix(k, "env.") {
				envKey := strings.TrimPrefix(k, "env.")
				if cmd.Env == nil {
					cmd.Env = map[string]string{}
				}
				cmd.Env[envKey] = v
				return nil
			}
			return &usageErrorValue{msg: fmt.Sprintf("commands.%s has no field %q", ref.key, k)}
		}
		return nil
	case "services":
		svc := findService(m, ref.key)
		if svc == nil {
			return &notFoundError{msg: "services." + ref.key + " does not exist"}
		}
		return setServiceField(svc, k, v)
	case "boundaries":
		if m.Boundaries == nil {
			return &notFoundError{msg: "boundaries does not exist"}
		}
		var list *[]string
		if ref.key == "deny_paths" {
			list = &m.Boundaries.DenyPaths
		} else {
			list = &m.Boundaries.DenyCommands
		}
		if k != strconv.Itoa(ref.index) {
			return &usageErrorValue{msg: fmt.Sprintf("edit boundaries: the --set field must be the position %d", ref.index)}
		}
		if ref.index >= len(*list) {
			return &notFoundError{msg: fmt.Sprintf("boundaries.%s.%d does not exist", ref.key, ref.index)}
		}
		(*list)[ref.index] = v
		return nil
	case "tooling":
		return setToolingField(m, ref, k, v)
	case "context":
		return setContextField(m, ref, k, v)
	}
	return &usageErrorValue{msg: "edit: unknown section " + ref.section}
}

func setServiceField(svc *manifest.Service, k, v string) error {
	switch k {
	case "cmd":
		svc.Cmd = v
	case "cwd":
		svc.Cwd = v
	case "readiness.port":
		n, err := strconv.Atoi(v)
		if err != nil {
			return &usageErrorValue{msg: fmt.Sprintf("edit: readiness.port requires an integer, got %q", v)}
		}
		svc.Readiness = manifest.Readiness{Port: &n}
	case "readiness.http":
		svc.Readiness = manifest.Readiness{HTTP: &manifest.HTTPProbe{URL: v}}
	case "readiness.log":
		svc.Readiness = manifest.Readiness{Log: &manifest.LogProbe{Pattern: v}}
	case "stop.signal":
		if svc.Stop == nil {
			svc.Stop = &manifest.Stop{}
		}
		svc.Stop.Signal = v
	case "stop.timeout_s":
		n, err := strconv.Atoi(v)
		if err != nil {
			return &usageErrorValue{msg: fmt.Sprintf("edit: stop.timeout_s requires an integer, got %q", v)}
		}
		if svc.Stop == nil {
			svc.Stop = &manifest.Stop{}
		}
		svc.Stop.TimeoutS = &n
	default:
		if strings.HasPrefix(k, "env.") {
			envKey := strings.TrimPrefix(k, "env.")
			if svc.Env == nil {
				svc.Env = map[string]string{}
			}
			svc.Env[envKey] = v
			return nil
		}
		return &usageErrorValue{msg: fmt.Sprintf("services.%s has no field %q", svc.Name, k)}
	}
	return nil
}

func setToolingField(m *manifest.Manifest, ref keyRef, k, v string) error {
	if m.Tooling == nil {
		return &notFoundError{msg: "tooling does not exist"}
	}
	switch ref.key {
	case "skills":
		if k != strconv.Itoa(ref.index) {
			return &usageErrorValue{msg: fmt.Sprintf("edit tooling skills: the --set field must be the position %d", ref.index)}
		}
		if ref.index >= len(m.Tooling.Skills) {
			return &notFoundError{msg: fmt.Sprintf("tooling.skills.%d does not exist", ref.index)}
		}
		m.Tooling.Skills[ref.index] = v
		return nil
	case "subagents":
		if ref.field == "" {
			return &usageErrorValue{msg: "edit tooling subagents: the field is required (tooling.subagents.<name>.<path|description>)"}
		}
		sa := findSubagent(m, ref.field)
		if sa == nil {
			return &notFoundError{msg: "subagent " + ref.field + " does not exist"}
		}
		switch k {
		case "path":
			sa.Path = v
		case "description":
			sa.Description = v
		default:
			return &usageErrorValue{msg: fmt.Sprintf("tooling.subagents has no field %q", k)}
		}
		return nil
	case "mcp":
		if ref.field == "" {
			return &usageErrorValue{msg: "edit tooling mcp: the field is required (tooling.mcp.<name>.<command|url|transport>)"}
		}
		srv := findMCP(m, ref.field)
		if srv == nil {
			return &notFoundError{msg: "mcp server " + ref.field + " does not exist"}
		}
		switch k {
		case "command":
			srv.Command = v
		case "url":
			srv.URL = v
		case "transport":
			srv.Transport = v
		default:
			return &usageErrorValue{msg: fmt.Sprintf("tooling.mcp has no field %q", k)}
		}
		return nil
	case "permissions":
		if m.Tooling.Permissions == nil {
			return &notFoundError{msg: "tooling.permissions does not exist"}
		}
		var list *[]string
		if ref.sub == "allow" {
			list = &m.Tooling.Permissions.Allow
		} else {
			list = &m.Tooling.Permissions.Deny
		}
		if k != strconv.Itoa(ref.index) {
			return &usageErrorValue{msg: fmt.Sprintf("edit tooling permissions: the --set field must be the position %d", ref.index)}
		}
		if ref.index >= len(*list) {
			return &notFoundError{msg: fmt.Sprintf("tooling.permissions.%s.%d does not exist", ref.sub, ref.index)}
		}
		(*list)[ref.index] = v
		return nil
	case "model":
		if k != ref.field {
			return &usageErrorValue{msg: fmt.Sprintf("edit tooling model: the --set field must be %s", ref.field)}
		}
		if m.Tooling.Model == nil {
			m.Tooling.Model = &manifest.Model{}
		}
		switch ref.field {
		case "hint":
			m.Tooling.Model.Hint = v
		case "reason":
			m.Tooling.Model.Reason = v
		}
		return nil
	}
	return &usageErrorValue{msg: "edit tooling: unknown field " + ref.key}
}

func setContextField(m *manifest.Manifest, ref keyRef, k, v string) error {
	if m.Context == nil {
		return &notFoundError{msg: "context does not exist"}
	}
	switch ref.key {
	case "docs":
		if k != strconv.Itoa(ref.index) {
			return &usageErrorValue{msg: fmt.Sprintf("edit context docs: the --set field must be the position %d", ref.index)}
		}
		if ref.index >= len(m.Context.Docs) {
			return &notFoundError{msg: fmt.Sprintf("context.docs.%d does not exist", ref.index)}
		}
		m.Context.Docs[ref.index] = v
		return nil
	case "links":
		if ref.field == "" {
			if k != "title" && k != "url" {
				return &usageErrorValue{msg: "edit context links: the --set field must be title or url"}
			}
		} else if k != ref.field {
			return &usageErrorValue{msg: fmt.Sprintf("edit context links: the --set field must be %s", ref.field)}
		}
		if ref.index >= len(m.Context.Links) {
			return &notFoundError{msg: fmt.Sprintf("context.links.%d does not exist", ref.index)}
		}
		link := &m.Context.Links[ref.index]
		switch k {
		case "title":
			link.Title = v
		case "url":
			link.URL = v
		}
		return nil
	}
	return &usageErrorValue{msg: "edit context: unknown field " + ref.key}
}

// applyUnset removes one field of the addressed entry. An absent key is
// not_found (exit 3) and writes nothing (SPEC §4.3 edit row).
func applyUnset(m *manifest.Manifest, ref keyRef, k string) error {
	switch ref.section {
	case "version", "name", "short", "purpose", "path":
		return &usageErrorValue{msg: "edit: the field " + ref.section + " is required and cannot be unset"}
	case "stack":
		if k != strconv.Itoa(ref.index) {
			return &usageErrorValue{msg: fmt.Sprintf("edit stack: the --unset key must be the position %d", ref.index)}
		}
		if ref.index >= len(m.Stack) {
			return &notFoundError{msg: fmt.Sprintf("stack.%d does not exist (stack has %d entries)", ref.index, len(m.Stack))}
		}
		m.Stack = append(m.Stack[:ref.index], m.Stack[ref.index+1:]...)
		return nil
	case "commands":
		cmd, ok := m.Commands[ref.key]
		if !ok {
			return &notFoundError{msg: "commands." + ref.key + " does not exist"}
		}
		switch k {
		case "cmd":
			if cmd.Cmd == "" && cmd.Shorthand == "" {
				return &notFoundError{msg: "commands." + ref.key + ".cmd does not exist"}
			}
			cmd.Cmd = ""
			cmd.Shorthand = ""
		case "cwd":
			if cmd.Cwd == "" {
				return &notFoundError{msg: "commands." + ref.key + ".cwd does not exist"}
			}
			cmd.Cwd = ""
		case "timeout_s":
			if cmd.TimeoutS == nil {
				return &notFoundError{msg: "commands." + ref.key + ".timeout_s does not exist"}
			}
			cmd.TimeoutS = nil
		case "stdin_mode":
			if cmd.StdinMode == "" {
				return &notFoundError{msg: "commands." + ref.key + ".stdin_mode does not exist"}
			}
			cmd.StdinMode = ""
		case "max_output_bytes":
			if cmd.MaxOutputBytes == nil {
				return &notFoundError{msg: "commands." + ref.key + ".max_output_bytes does not exist"}
			}
			cmd.MaxOutputBytes = nil
		case "require_tools":
			if len(cmd.RequireTools) == 0 {
				return &notFoundError{msg: "commands." + ref.key + ".require_tools does not exist"}
			}
			cmd.RequireTools = nil
		default:
			if strings.HasPrefix(k, "env.") {
				envKey := strings.TrimPrefix(k, "env.")
				if _, ok := cmd.Env[envKey]; !ok {
					return &notFoundError{msg: fmt.Sprintf("commands.%s.env.%s does not exist", ref.key, envKey)}
				}
				delete(cmd.Env, envKey)
				return nil
			}
			return &usageErrorValue{msg: fmt.Sprintf("commands.%s has no field %q", ref.key, k)}
		}
		return nil
	case "services":
		svc := findService(m, ref.key)
		if svc == nil {
			return &notFoundError{msg: "services." + ref.key + " does not exist"}
		}
		return unsetServiceField(svc, k)
	case "boundaries":
		if m.Boundaries == nil {
			return &notFoundError{msg: "boundaries does not exist"}
		}
		var list *[]string
		if ref.key == "deny_paths" {
			list = &m.Boundaries.DenyPaths
		} else {
			list = &m.Boundaries.DenyCommands
		}
		i, cerr := strconv.Atoi(k)
		if cerr != nil || i < 0 {
			return &usageErrorValue{msg: fmt.Sprintf("edit boundaries: the --unset key must be the integer position, got %q", k)}
		}
		if i >= len(*list) {
			return &notFoundError{msg: fmt.Sprintf("boundaries.%s.%d does not exist", ref.key, i)}
		}
		*list = append((*list)[:i], (*list)[i+1:]...)
		return nil
	case "tooling":
		return unsetToolingField(m, ref, k)
	case "context":
		return unsetContextField(m, ref, k)
	}
	return &usageErrorValue{msg: "edit: unknown section " + ref.section}
}

func unsetServiceField(svc *manifest.Service, k string) error {
	switch k {
	case "cmd":
		if svc.Cmd == "" {
			return &notFoundError{msg: "services." + svc.Name + ".cmd does not exist"}
		}
		svc.Cmd = ""
	case "cwd":
		if svc.Cwd == "" {
			return &notFoundError{msg: "services." + svc.Name + ".cwd does not exist"}
		}
		svc.Cwd = ""
	case "readiness.port":
		if svc.Readiness.Port == nil {
			return &notFoundError{msg: "the service has no readiness.port"}
		}
		svc.Readiness = manifest.Readiness{}
	case "readiness.http":
		if svc.Readiness.HTTP == nil {
			return &notFoundError{msg: "the service has no readiness.http"}
		}
		svc.Readiness = manifest.Readiness{}
	case "readiness.log":
		if svc.Readiness.Log == nil {
			return &notFoundError{msg: "the service has no readiness.log"}
		}
		svc.Readiness = manifest.Readiness{}
	case "stop.signal":
		if svc.Stop == nil || svc.Stop.Signal == "" {
			return &notFoundError{msg: "the service has no stop.signal"}
		}
		svc.Stop.Signal = ""
	case "stop.timeout_s":
		if svc.Stop == nil || svc.Stop.TimeoutS == nil {
			return &notFoundError{msg: "the service has no stop.timeout_s"}
		}
		svc.Stop.TimeoutS = nil
	default:
		if strings.HasPrefix(k, "env.") {
			envKey := strings.TrimPrefix(k, "env.")
			if _, ok := svc.Env[envKey]; !ok {
				return &notFoundError{msg: fmt.Sprintf("services.%s.env.%s does not exist", svc.Name, envKey)}
			}
			delete(svc.Env, envKey)
			return nil
		}
		return &usageErrorValue{msg: fmt.Sprintf("services.%s has no field %q", svc.Name, k)}
	}
	return nil
}

func unsetToolingField(m *manifest.Manifest, ref keyRef, k string) error {
	if m.Tooling == nil {
		return &notFoundError{msg: "tooling does not exist"}
	}
	switch ref.key {
	case "skills":
		i, cerr := strconv.Atoi(k)
		if cerr != nil || i < 0 {
			return &usageErrorValue{msg: fmt.Sprintf("edit tooling skills: the --unset key must be the integer position, got %q", k)}
		}
		if i >= len(m.Tooling.Skills) {
			return &notFoundError{msg: fmt.Sprintf("tooling.skills.%d does not exist", i)}
		}
		m.Tooling.Skills = append(m.Tooling.Skills[:i], m.Tooling.Skills[i+1:]...)
		return nil
	case "subagents":
		if ref.field == "" {
			return &usageErrorValue{msg: "edit tooling subagents: the field is required (tooling.subagents.<name>.<path|description>)"}
		}
		sa := findSubagent(m, ref.field)
		if sa == nil {
			return &notFoundError{msg: "subagent " + ref.field + " does not exist"}
		}
		switch k {
		case "path":
			if sa.Path == "" {
				return &notFoundError{msg: "the subagent has no path"}
			}
			sa.Path = ""
		case "description":
			if sa.Description == "" {
				return &notFoundError{msg: "the subagent has no description"}
			}
			sa.Description = ""
		default:
			return &usageErrorValue{msg: fmt.Sprintf("tooling.subagents has no field %q", k)}
		}
		return nil
	case "mcp":
		if ref.field == "" {
			return &usageErrorValue{msg: "edit tooling mcp: the field is required (tooling.mcp.<name>.<command|url|transport>)"}
		}
		srv := findMCP(m, ref.field)
		if srv == nil {
			return &notFoundError{msg: "mcp server " + ref.field + " does not exist"}
		}
		switch k {
		case "command":
			if srv.Command == "" {
				return &notFoundError{msg: "the mcp server has no command"}
			}
			srv.Command = ""
		case "url":
			if srv.URL == "" {
				return &notFoundError{msg: "the mcp server has no url"}
			}
			srv.URL = ""
		case "transport":
			if srv.Transport == "" {
				return &notFoundError{msg: "the mcp server has no transport"}
			}
			srv.Transport = ""
		default:
			return &usageErrorValue{msg: fmt.Sprintf("tooling.mcp has no field %q", k)}
		}
		return nil
	case "permissions":
		if m.Tooling.Permissions == nil {
			return &notFoundError{msg: "tooling.permissions does not exist"}
		}
		var list *[]string
		if ref.sub == "allow" {
			list = &m.Tooling.Permissions.Allow
		} else {
			list = &m.Tooling.Permissions.Deny
		}
		i, cerr := strconv.Atoi(k)
		if cerr != nil || i < 0 {
			return &usageErrorValue{msg: fmt.Sprintf("edit tooling permissions: the --unset key must be the integer position, got %q", k)}
		}
		if i >= len(*list) {
			return &notFoundError{msg: fmt.Sprintf("tooling.permissions.%s.%d does not exist", ref.sub, i)}
		}
		*list = append((*list)[:i], (*list)[i+1:]...)
		return nil
	case "model":
		if m.Tooling.Model == nil {
			return &notFoundError{msg: "tooling.model does not exist"}
		}
		switch k {
		case "hint":
			if m.Tooling.Model.Hint == "" {
				return &notFoundError{msg: "tooling.model.hint does not exist"}
			}
			m.Tooling.Model.Hint = ""
		case "reason":
			if m.Tooling.Model.Reason == "" {
				return &notFoundError{msg: "tooling.model.reason does not exist"}
			}
			m.Tooling.Model.Reason = ""
		default:
			return &usageErrorValue{msg: "edit tooling model: --unset requires hint or reason"}
		}
		return nil
	}
	return &usageErrorValue{msg: "edit tooling: unknown field " + ref.key}
}

func unsetContextField(m *manifest.Manifest, ref keyRef, k string) error {
	if m.Context == nil {
		return &notFoundError{msg: "context does not exist"}
	}
	switch ref.key {
	case "docs":
		i, cerr := strconv.Atoi(k)
		if cerr != nil || i < 0 {
			return &usageErrorValue{msg: fmt.Sprintf("edit context docs: the --unset key must be the integer position, got %q", k)}
		}
		if i >= len(m.Context.Docs) {
			return &notFoundError{msg: fmt.Sprintf("context.docs.%d does not exist", i)}
		}
		m.Context.Docs = append(m.Context.Docs[:i], m.Context.Docs[i+1:]...)
		return nil
	case "links":
		if ref.field != "title" && ref.field != "url" {
			return &usageErrorValue{msg: "edit context links: the field is required (context.links.<index>.<title|url>)"}
		}
		if k != ref.field {
			return &usageErrorValue{msg: fmt.Sprintf("edit context links: the --unset key must be %s", ref.field)}
		}
		i, cerr := strconv.Atoi(strconv.Itoa(ref.index))
		if cerr != nil || i < 0 || i >= len(m.Context.Links) {
			return &notFoundError{msg: fmt.Sprintf("context.links.%d does not exist", ref.index)}
		}
		if ref.field == "title" {
			m.Context.Links[i].Title = ""
		} else {
			m.Context.Links[i].URL = ""
		}
		return nil
	}
	return &usageErrorValue{msg: "edit context: unknown field " + ref.key}
}

func findService(m *manifest.Manifest, name string) *manifest.Service {
	for i := range m.Services {
		if m.Services[i].Name == name {
			return &m.Services[i]
		}
	}
	return nil
}

func findMCP(m *manifest.Manifest, name string) *manifest.MCPServer {
	if m.Tooling == nil {
		return nil
	}
	for i := range m.Tooling.MCP {
		if m.Tooling.MCP[i].Name == name {
			return &m.Tooling.MCP[i]
		}
	}
	return nil
}

func findSubagent(m *manifest.Manifest, name string) *manifest.Subagent {
	if m.Tooling == nil {
		return nil
	}
	for i := range m.Tooling.Subagents {
		if m.Tooling.Subagents[i].Name == name {
			return &m.Tooling.Subagents[i]
		}
	}
	return nil
}

// splitList parses a comma-separated list value.
func splitList(v string) []string {
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ── rm ───────────────────────────────────────────────────────────────────

// runRm implements `jai_faust rm <section>[.<name>]` (SPEC §4.3): removing an
// absent key writes nothing (exit 3, or 0 with --if-exists); the manifest
// itself is never deleted; removing a whole section requires --yes.
func runRm(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	args := positional[1:]
	if len(args) == 0 {
		return usageError(prog, f, "rm: a section is required (commands, services, boundaries, stack, tooling, context)", "rm", stdout, stderr)
	}
	section := args[0]
	rest := args[1:]
	switch section {
	case "commands", "services", "boundaries", "stack", "tooling", "context":
	case "version", "name", "short", "purpose", "path":
		return usageError(prog, f, fmt.Sprintf("rm: %s is a required field of the manifest and cannot be removed; the manifest itself is never deleted", section), "rm", stdout, stderr)
	default:
		return usageError(prog, f, fmt.Sprintf("rm: unknown section %q (commands, services, boundaries, stack, tooling, context)", section), "rm", stdout, stderr)
	}

	// --if-exists on a missing manifest: everything is absent, exit 0 with no
	// write (the minimal reversible reading of SPEC §4.3; recorded in T33).
	mp := resolveManifestPath(f, nil)
	if _, statErr := os.Stat(mp); statErr != nil && f.RmIfExists {
		writeMutationSuccess(f, "rm", mp, &mutationResult{
			field:  rmFieldLabel(section, rest),
			action: "absent",
		}, false, false, nil, stdout)
		return 0
	}

	return runMutation(f, "rm", prog, stdout, stderr,
		func(ctx *mutationCtx, m *manifest.Manifest) (*mutationResult, error) {
			var (
				field  string
				detail string
				err    error
			)
			if len(rest) == 0 {
				// A whole-section removal is destructive: it requires --yes.
				if !f.RmYes {
					return nil, &usageErrorValue{msg: fmt.Sprintf("rm: removing the whole %s section requires --yes", section)}
				}
				if err = removeWholeSection(m, section); err != nil {
					return nil, err
				}
				field = section
			} else {
				field, detail, err = removeEntry(m, section, rest)
			}
			if err != nil {
				if _, ok := err.(*notFoundError); ok && f.RmIfExists {
					return &mutationResult{field: rmFieldLabel(section, rest), action: "absent"}, nil
				}
				return nil, err
			}
			encoded, encErr := manifest.Encode(m)
			if encErr != nil {
				return nil, encErr
			}
			return &mutationResult{field: field, detail: detail, action: "removed", encoded: encoded}, nil
		})
}

// rmFieldLabel is the reported field of an rm address.
func rmFieldLabel(section string, rest []string) string {
	switch section {
	case "commands", "services":
		if len(rest) >= 1 {
			return section + "." + rest[0]
		}
		return section
	case "boundaries", "tooling", "context":
		if len(rest) >= 1 {
			return section + "." + rest[0]
		}
		return section
	case "stack":
		return "stack"
	}
	return section
}

func removeWholeSection(m *manifest.Manifest, section string) error {
	switch section {
	case "commands":
		if len(m.Commands) == 0 {
			return &notFoundError{msg: "commands does not exist"}
		}
		m.Commands = map[string]*manifest.Command{}
	case "services":
		if len(m.Services) == 0 {
			return &notFoundError{msg: "services does not exist"}
		}
		m.Services = nil
	case "boundaries":
		if m.Boundaries == nil {
			return &notFoundError{msg: "boundaries does not exist"}
		}
		m.Boundaries = nil
	case "stack":
		if len(m.Stack) == 0 {
			return &notFoundError{msg: "stack does not exist"}
		}
		m.Stack = nil
	case "tooling":
		if m.Tooling == nil {
			return &notFoundError{msg: "tooling does not exist"}
		}
		m.Tooling = nil
	case "context":
		if m.Context == nil {
			return &notFoundError{msg: "context does not exist"}
		}
		m.Context = nil
	}
	return nil
}

func removeEntry(m *manifest.Manifest, section string, rest []string) (field, detail string, err error) {
	switch section {
	case "commands":
		if len(rest) != 1 {
			return "", "", &usageErrorValue{msg: "rm commands: the command key is required"}
		}
		key := rest[0]
		if _, ok := m.Commands[key]; !ok {
			return "", "", &notFoundError{msg: "commands." + key + " does not exist"}
		}
		delete(m.Commands, key)
		return "commands." + key, "", nil
	case "services":
		if len(rest) != 1 {
			return "", "", &usageErrorValue{msg: "rm services: the service name is required"}
		}
		name := rest[0]
		found := false
		for i := range m.Services {
			if m.Services[i].Name == name {
				m.Services = append(m.Services[:i], m.Services[i+1:]...)
				found = true
				break
			}
		}
		if !found {
			return "", "", &notFoundError{msg: "services." + name + " does not exist"}
		}
		return "services." + name, "", nil
	case "boundaries":
		if len(rest) != 2 {
			return "", "", &usageErrorValue{msg: "rm boundaries: a field (deny_paths, deny_commands) and one token are required"}
		}
		fieldName, token := rest[0], rest[1]
		switch fieldName {
		case "deny_paths", "deny_commands":
		default:
			return "", "", &usageErrorValue{msg: fmt.Sprintf("rm boundaries: field %q is not deny_paths or deny_commands", fieldName)}
		}
		if m.Boundaries == nil {
			return "", "", &notFoundError{msg: "boundaries does not exist"}
		}
		var list *[]string
		switch fieldName {
		case "deny_paths":
			list = &m.Boundaries.DenyPaths
		case "deny_commands":
			list = &m.Boundaries.DenyCommands
		}
		for i, existing := range *list {
			if existing == token {
				*list = append((*list)[:i], (*list)[i+1:]...)
				return "boundaries." + fieldName, token, nil
			}
		}
		return "", "", &notFoundError{msg: fmt.Sprintf("boundaries.%s does not contain %q", fieldName, token)}
	case "stack":
		if len(rest) != 1 {
			return "", "", &usageErrorValue{msg: "rm stack: the stack token is required"}
		}
		token := rest[0]
		for i, existing := range m.Stack {
			if existing == token {
				m.Stack = append(m.Stack[:i], m.Stack[i+1:]...)
				return "stack", token, nil
			}
		}
		return "", "", &notFoundError{msg: "stack does not contain " + token}
	case "tooling":
		if len(rest) == 0 {
			return "", "", &usageErrorValue{msg: "rm tooling: a field (mcp, skills, subagents, permissions, model) is required"}
		}
		fieldName := rest[0]
		sub := rest[1:]
		if m.Tooling == nil {
			return "", "", &notFoundError{msg: "tooling does not exist"}
		}
		switch fieldName {
		case "mcp":
			if len(sub) != 1 {
				return "", "", &usageErrorValue{msg: "rm tooling mcp: the server name is required"}
			}
			name := sub[0]
			for i := range m.Tooling.MCP {
				if m.Tooling.MCP[i].Name == name {
					m.Tooling.MCP = append(m.Tooling.MCP[:i], m.Tooling.MCP[i+1:]...)
					return "tooling.mcp", name, nil
				}
			}
			return "", "", &notFoundError{msg: "mcp server " + name + " does not exist"}
		case "skills":
			if len(sub) != 1 {
				return "", "", &usageErrorValue{msg: "rm tooling skills: one repo-relative path is required"}
			}
			path := sub[0]
			for i, existing := range m.Tooling.Skills {
				if existing == path {
					m.Tooling.Skills = append(m.Tooling.Skills[:i], m.Tooling.Skills[i+1:]...)
					return "tooling.skills", path, nil
				}
			}
			return "", "", &notFoundError{msg: "tooling.skills does not contain " + path}
		case "subagents":
			if len(sub) != 1 {
				return "", "", &usageErrorValue{msg: "rm tooling subagents: the agent name is required"}
			}
			name := sub[0]
			for i := range m.Tooling.Subagents {
				if m.Tooling.Subagents[i].Name == name {
					m.Tooling.Subagents = append(m.Tooling.Subagents[:i], m.Tooling.Subagents[i+1:]...)
					return "tooling.subagents", name, nil
				}
			}
			return "", "", &notFoundError{msg: "subagent " + name + " does not exist"}
		case "permissions":
			if len(sub) != 2 {
				return "", "", &usageErrorValue{msg: "rm tooling permissions: an allow|deny field and one token are required"}
			}
			permField, token := sub[0], sub[1]
			if m.Tooling.Permissions == nil {
				return "", "", &notFoundError{msg: "tooling.permissions does not exist"}
			}
			var list *[]string
			switch permField {
			case "allow":
				list = &m.Tooling.Permissions.Allow
			case "deny":
				list = &m.Tooling.Permissions.Deny
			default:
				return "", "", &usageErrorValue{msg: fmt.Sprintf("rm tooling permissions: field %q is not allow or deny", permField)}
			}
			for i, existing := range *list {
				if existing == token {
					*list = append((*list)[:i], (*list)[i+1:]...)
					return "tooling.permissions." + permField, token, nil
				}
			}
			return "", "", &notFoundError{msg: fmt.Sprintf("tooling.permissions.%s does not contain %q", permField, token)}
		case "model":
			if m.Tooling.Model == nil {
				return "", "", &notFoundError{msg: "tooling.model does not exist"}
			}
			m.Tooling.Model = nil
			return "tooling.model", "", nil
		default:
			return "", "", &usageErrorValue{msg: fmt.Sprintf("rm tooling: field %q is not mcp/skills/subagents/permissions/model", fieldName)}
		}
	case "context":
		if len(rest) == 0 {
			return "", "", &usageErrorValue{msg: "rm context: a field (links, docs) is required"}
		}
		fieldName := rest[0]
		sub := rest[1:]
		if m.Context == nil {
			return "", "", &notFoundError{msg: "context does not exist"}
		}
		switch fieldName {
		case "docs":
			if len(sub) != 1 {
				return "", "", &usageErrorValue{msg: "rm context docs: one repo-relative path is required"}
			}
			doc := sub[0]
			for i, existing := range m.Context.Docs {
				if existing == doc {
					m.Context.Docs = append(m.Context.Docs[:i], m.Context.Docs[i+1:]...)
					return "context.docs", doc, nil
				}
			}
			return "", "", &notFoundError{msg: "context.docs does not contain " + doc}
		case "links":
			if len(sub) != 1 {
				return "", "", &usageErrorValue{msg: "rm context links: the link title is required"}
			}
			title := sub[0]
			for i := range m.Context.Links {
				if m.Context.Links[i].Title == title {
					m.Context.Links = append(m.Context.Links[:i], m.Context.Links[i+1:]...)
					return "context.links", title, nil
				}
			}
			return "", "", &notFoundError{msg: "context.links does not contain a link titled " + title}
		default:
			return "", "", &usageErrorValue{msg: fmt.Sprintf("rm context: field %q is not links or docs", fieldName)}
		}
	}
	return "", "", &usageErrorValue{msg: "rm: unknown section " + section}
}

package cli

// hooks implements `jai_faust hooks emit` (harness-major T2 of
// odd/tasks/faust-harness-major.md, Spec S2): the read-only generator that
// wires the manifest's declarative hooks surface ({pre_commit, pre_push, ci})
// through the existing internal/hook/ generator. It emits the declared hooks
// as deterministic installable artifacts — a POSIX sh pre-commit/pre-push
// script, a CI pre-job fragment — and never executes a hook, never writes
// into .git/ and spawns nothing (invariant 9): installation is the user's
// explicit step, printed in every artifact header. Hooks are knowledge/config,
// never an activation surface: no capability, no fingerprint, no grant
// interaction, no exit-code change, no spawn behavior.
//
// Exit codes come from the existing six (SPEC §4.4): 0 ok (an empty hooks
// list when the manifest declares none), 1 usage (a missing or unknown
// subcommand, extra arguments), 2 config_invalid (invalid manifest — unknown
// key under hooks, containment violation, empty entry), 3 not_found (no
// manifest). Idempotency: same inputs, byte-identical artifacts, two runs are
// identical and the repository tree never changes.

import (
	"fmt"
	"io"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/hook"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// hooksEntry is the JSON face of one declared hooks entry: Form the entry
// form (path | cmd), Value the declared repo-relative script path or inline
// command. Shared by the show and session faces.
type hooksEntry struct {
	Form  string `json:"form"`
	Value string `json:"value"`
}

// hooksFace is the JSON face of the whole hooks surface: the three optional
// keys in the canonical HookOrder, omitted per key when the manifest declares
// no entry for it. The whole key is omitted when the manifest declares no
// hooks at all, so an undeclared manifest's envelope is byte-identical.
type hooksFace struct {
	PreCommit *hooksEntry `json:"pre_commit,omitempty"`
	PrePush   *hooksEntry `json:"pre_push,omitempty"`
	Ci        *hooksEntry `json:"ci,omitempty"`
}

// hooksFaceFrom maps the decoded manifest hooks surface to its JSON face;
// nil when the manifest declares no hooks (the key is absent, not empty).
func hooksFaceFrom(m *manifest.Manifest) *hooksFace {
	if m == nil || m.Hooks == nil {
		return nil
	}
	entry := func(e *manifest.HookEntry) *hooksEntry {
		if e == nil {
			return nil
		}
		if e.Cmd != "" {
			return &hooksEntry{Form: hook.FormCmd, Value: e.Cmd}
		}
		return &hooksEntry{Form: hook.FormPath, Value: e.Shorthand}
	}
	return &hooksFace{
		PreCommit: entry(m.Hooks.PreCommit),
		PrePush:   entry(m.Hooks.PrePush),
		Ci:        entry(m.Hooks.Ci),
	}
}

// hooksLine renders the declared hooks surface as one compact session-text
// line: key=form per declared entry in the canonical order, "-" when the
// surface is declared but empty.
func hooksLine(h *hooksFace) string {
	if h == nil {
		return "-"
	}
	var parts []string
	add := func(key string, e *hooksEntry) {
		if e != nil {
			parts = append(parts, key+"="+e.Form)
		}
	}
	add("pre_commit", h.PreCommit)
	add("pre_push", h.PrePush)
	add("ci", h.Ci)
	return joinOrDash(parts)
}

// hooksEmitArtifact is one row of the `hooks emit --json` data: the emitted
// artifact (hook, kind, form, value, body).
type hooksEmitArtifact struct {
	Hook  string `json:"hook"`
	Kind  string `json:"kind"`
	Form  string `json:"form"`
	Value string `json:"value"`
	Body  string `json:"body"`
}

// hooksEmitData is the data payload of the `hooks emit` envelope: the
// emitted artifacts in the canonical order — an empty array (never null)
// when the manifest declares no hooks.
type hooksEmitData struct {
	Hooks []hooksEmitArtifact `json:"hooks"`
}

// runHooks dispatches the hooks subcommands. The only subcommand is emit;
// anything else is a usage error (exit 1).
func runHooks(f flags, prog string, positional []string, stdout, stderr io.Writer) int {
	if len(positional) < 2 {
		return usageError(prog, f, "hooks requires the emit subcommand: jai_faust hooks emit", "hooks", stdout, stderr)
	}
	if positional[1] != "emit" {
		return usageError(prog, f, fmt.Sprintf("unknown hooks subcommand %q: must be emit", positional[1]), "hooks", stdout, stderr)
	}
	if len(positional) > 2 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[2:], " "), "hooks", stdout, stderr)
	}
	return runHooksEmit(f, prog, stdout, stderr)
}

// runHooksEmit implements `jai_faust hooks emit`: the manifest must exist and
// validate (exit 3 / 2) — the surface is declared in it — then the declared
// hooks are emitted as deterministic artifacts. Text mode prints the artifact
// bodies in the canonical order (pre_commit, pre_push, ci), each ending in a
// newline and separated by one blank line, or the one-line face when the
// manifest declares none. --json wraps them in data.hooks[].
func runHooksEmit(f flags, prog string, stdout, stderr io.Writer) int {
	mp := resolveManifestPath(f, nil)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("hooks", f, res, stdout); code != 0 {
		return code
	}
	m := res.Manifest
	if m == nil {
		return usageError(prog, f, "internal: manifest is nil after validation", "hooks", stdout, stderr)
	}
	arts, err := hook.GenerateDeclared(declaredHookEntries(m))
	if err != nil {
		// R1-004: a generator fault is config_invalid (2), never usage (1) —
		// the CLI only feeds the generator entries decoded from a validated
		// manifest in the canonical order, so an unknown hook name/form is a
		// fail-closed internal condition, not a caller mistake.
		return hooksGeneratorFailure(f, err, stdout)
	}
	if f.JSON {
		rows := make([]hooksEmitArtifact, 0, len(arts))
		for _, a := range arts {
			rows = append(rows, hooksEmitArtifact{
				Hook: a.Hook, Kind: a.Kind, Form: a.Form, Value: a.Value, Body: a.Body,
			})
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "hooks", OK: true,
			Data:     hooksEmitData{Hooks: rows},
			Warnings: []string{},
			Meta:     Meta{ExitCode: 0},
			Next: []NextEntry{{
				By:      "user",
				Command: nil,
				Description: "install the emitted hooks: wire each script into git " +
					"(.git/hooks/pre-commit, .git/hooks/pre-push) or your CI workflow; " +
					"jai_faust never installs or executes them (invariant 9)",
			}},
		})
		return 0
	}
	if len(arts) == 0 {
		fmt.Fprintln(stdout, "hooks: none declared")
		return 0
	}
	for i, a := range arts {
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		io.WriteString(stdout, a.Body)
	}
	return 0
}

// hooksGeneratorFailure classifies a hook.GenerateDeclared fault as
// config_invalid (2), never usage (1) (R1-004): the CLI only feeds the
// generator entries decoded from a validated manifest in the canonical
// order, so an unknown hook name or form is a fail-closed internal condition
// — a jai_faust fault, not a caller mistake. The envelope carries the
// generator's error text so the fault stays observable.
func hooksGeneratorFailure(f flags, err error, stdout io.Writer) int {
	msg := "hooks: " + err.Error()
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "hooks",
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      "config_invalid",
				Message:   msg,
				Retryable: false,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:      "user",
				Command: nil,
				Description: "the manifest decoded and validated, but the hooks generator " +
					"rejected a declared entry; this is a jai_faust fault, not a manifest " +
					"violation — report it with this output",
			}},
		})
		return 2
	}
	fmt.Fprintln(stdout, msg)
	return 2
}

// declaredHookEntries maps the manifest hooks surface to the generator input
// in the canonical HookOrder: only the declared entries, path form first
// class (the bare-string script path), cmd form for the {cmd} object.
func declaredHookEntries(m *manifest.Manifest) []hook.DeclaredEntry {
	if m.Hooks == nil {
		return nil
	}
	var entries []hook.DeclaredEntry
	add := func(hookName string, e *manifest.HookEntry) {
		if e == nil {
			return
		}
		if e.Cmd != "" {
			entries = append(entries, hook.DeclaredEntry{Hook: hookName, Form: hook.FormCmd, Value: e.Cmd})
			return
		}
		entries = append(entries, hook.DeclaredEntry{Hook: hookName, Form: hook.FormPath, Value: e.Shorthand})
	}
	add(hook.DeclaredPreCommit, m.Hooks.PreCommit)
	add(hook.DeclaredPrePush, m.Hooks.PrePush)
	add(hook.DeclaredCi, m.Hooks.Ci)
	return entries
}

package baseline

// Declared checks (S16). The check set is what faust.yml already declares:
// verification.checks[] as plain command strings, and commands.*.cmd with its
// cwd, env, timeout_s and stdin_mode. Nothing is authored for this feature and
// no argv form is introduced: each command runs through `sh -c` exactly as
// declared, which is why execution is gated by a grant and printable with
// --dry-run (S21/S22).
//
// Order (S25.8): verification.checks[] is a list, so it is enumerated in
// declaration order; commands is a map in the manifest model, so its
// declaration order does not survive decoding and commands.* follow the
// sorted key order. The contract says exactly that.

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Javi3Code/faust/internal/manifest"
)

const (
	// DefaultTimeoutS bounds a check that declares no timeout_s. A check that
	// does not finish in time is not_measured, never a pass (requirement 9).
	DefaultTimeoutS = 300

	// DefaultMaxOutputBytes caps each captured stream. Only the digest leaves
	// this package; the cap keeps memory bounded for a chatty check. The real
	// default is 4 MiB per stream (not the commands.* default of 65536), and
	// the SPEC says so (S25.6).
	DefaultMaxOutputBytes = 4 << 20
)

// Kind is where a check came from, so a report can say which declaration it
// measured.
type Kind string

const (
	KindVerification Kind = "verification"
	KindCommand      Kind = "command"
)

// Check is one declared check, resolved against the repository.
type Check struct {
	// Name addresses the declaration: "verification.checks[0]" or
	// "commands.build". --only matches this name or Cmd as a substring.
	Name string
	// Kind is the declaring section.
	Kind Kind
	// Cmd is the command string, verbatim from the manifest (for a commands.*
	// shorthand, the shorthand string is the command).
	Cmd string
	// Cwd is the declared cwd made absolute against the repository root and
	// lexically cleaned. It is containment-checked lexically and nothing more:
	// symlinks are not resolved here, so a declared path that leaves the
	// repository through a symlink is not detected by resolveCwd (S25.10).
	Cwd string
	// DeclaredCwd is the cwd exactly as declared (empty means the repo root).
	// It is what the capability document carries: a fingerprint over the
	// resolved absolute path would differ on every machine and every clone,
	// and the declared form already determines the resolved one (S24).
	DeclaredCwd string
	// CwdError is set when the declared cwd escapes the repository root; the
	// check is then not_measured instead of running outside the repo.
	CwdError string
	// Env is the declared environment, passed verbatim (no expansion).
	Env map[string]string
	// EnvKeys is Env's sorted key list: the only env information that is ever
	// printed or recorded (values may be secrets).
	EnvKeys []string
	// TimeoutS is the declared timeout_s, or DefaultTimeoutS.
	TimeoutS int
	// MaxOutputBytes is the declared max_output_bytes, or
	// DefaultMaxOutputBytes.
	MaxOutputBytes int
	// StdinMode is the declared stdin_mode. No stdin is ever supplied: the
	// child reads an empty stdin, because attribution runs unattended.
	StdinMode string
}

// Enumerate lists the checks the manifest already declares: verification.checks[]
// first, in declaration order (S16), then commands.* in the manifest model's
// stable sorted-key order — commands are a map, so their declaration order is
// not preserved by the decoder; sorted keys are the deterministic order
// (S25.8).
func Enumerate(m *manifest.Manifest, repoRoot string) []Check {
	checks := make([]Check, 0, len(m.Commands))
	if m.Verification != nil {
		for i, cmd := range m.Verification.Checks {
			checks = append(checks, Check{
				Name:           fmt.Sprintf("verification.checks[%d]", i),
				Kind:           KindVerification,
				Cmd:            cmd,
				Cwd:            repoRoot,
				EnvKeys:        []string{},
				TimeoutS:       DefaultTimeoutS,
				MaxOutputBytes: DefaultMaxOutputBytes,
			})
		}
	}

	keys := make([]string, 0, len(m.Commands))
	for key := range m.Commands {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		c := m.Commands[key]
		if c == nil {
			continue
		}
		cmd := c.Cmd
		if cmd == "" {
			cmd = c.Shorthand // SPEC §3.3 shorthand form
		}
		cwd, cwdErr := resolveCwd(repoRoot, c.Cwd)
		timeout := DefaultTimeoutS
		if c.TimeoutS != nil && *c.TimeoutS > 0 {
			timeout = *c.TimeoutS
		}
		maxOut := DefaultMaxOutputBytes
		if c.MaxOutputBytes != nil && *c.MaxOutputBytes >= 1024 {
			maxOut = *c.MaxOutputBytes
		}
		checks = append(checks, Check{
			Name:           "commands." + key,
			Kind:           KindCommand,
			Cmd:            cmd,
			Cwd:            cwd,
			DeclaredCwd:    c.Cwd,
			CwdError:       cwdErr,
			Env:            c.Env,
			EnvKeys:        sortedKeys(c.Env),
			TimeoutS:       timeout,
			MaxOutputBytes: maxOut,
			StdinMode:      c.StdinMode,
		})
	}
	return checks
}

// resolveCwd makes a declared cwd absolute against the repo root and refuses
// one that escapes it lexically: a check must run inside the repository it
// belongs to. Clean + Rel is all it does — the path is not resolved through
// symlinks, so a declared cwd that leaves the repo via a symlink is not
// detected here (S25.10).
func resolveCwd(repoRoot, cwd string) (string, string) {
	if cwd == "" {
		return repoRoot, ""
	}
	path := cwd
	if !filepath.IsAbs(path) {
		path = filepath.Join(repoRoot, cwd)
	}
	path = filepath.Clean(path)
	rel, err := filepath.Rel(repoRoot, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path, fmt.Sprintf("declared cwd %q escapes the repository root", cwd)
	}
	return path, ""
}

// Filter narrows the check set: only is matched as a substring of the check's
// name or its command. An empty only keeps everything.
func Filter(checks []Check, only string) []Check {
	if only == "" {
		return checks
	}
	out := make([]Check, 0, len(checks))
	for _, c := range checks {
		if strings.Contains(c.Name, only) || strings.Contains(c.Cmd, only) {
			out = append(out, c)
		}
	}
	return out
}

// ── the check set as a capability (S24) ────────────────────────────────────

// Executing the checks a manifest declares is a capability of its own, and it
// exists whether or not the repository declares anything else (S24): a cloned
// faust.yml that declares commands and no service must not be able to run
// arbitrary shell on the agent's machine with no grant. The resolved set is
// fingerprinted like every other capability and granted through the existing
// `faust grant`; no manifest field, grants file or key format is added.
const (
	// CheckSetID is the capability id of the declared check set
	// (<type>/<name>, SPEC §5.1).
	CheckSetID = "checks/declared"
	// CheckSetType is the capability type.
	CheckSetType = "checks"
	// CheckSetName is the capability name.
	CheckSetName = "declared"
)

// SetDoc is the canonical document of a resolved check set: every field that
// decides what would execute, so a change to any byte of the set yields a
// different fingerprint and therefore a different grant (fail-closed drift).
//
// The cwd is the declared string, never the resolved absolute path: the
// fingerprint is committed to faust.lock and must be identical on every
// machine and every clone (invariant 5, §5.1). env is carried verbatim, values
// included: changing a value the child would see is a change to the command
// that runs. An empty declared check set has no capability at all; callers
// decide that, this function does not invent one.
func SetDoc(checks []Check) map[string]any {
	items := make([]any, 0, len(checks))
	for _, c := range checks {
		env := make(map[string]any, len(c.Env))
		for k, v := range c.Env {
			env[k] = v
		}
		items = append(items, map[string]any{
			"name":             c.Name,
			"kind":             string(c.Kind),
			"cmd":              c.Cmd,
			"cwd":              c.DeclaredCwd,
			"env":              env,
			"timeout_s":        c.TimeoutS,
			"max_output_bytes": c.MaxOutputBytes,
			"stdin_mode":       c.StdinMode,
		})
	}
	return map[string]any{
		"type":   CheckSetType,
		"name":   CheckSetName,
		"checks": items,
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

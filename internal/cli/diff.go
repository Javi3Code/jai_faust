package cli

// diff implements `jai_faust diff check` (T5 of the agent-toolbox batch,
// S1-S3): the read-only judgment of the WORKING-TREE DIFF against the
// contract. It reads the tracked modifications (`git diff --name-only`) and
// the untracked paths (`git ls-files --others --exclude-standard`) — shelling
// out to git the way baseline/delta already do, never executing repository
// code — and reports every changed path that:
//
//   - falls in boundaries.deny_paths (the T1 rule/reason pair as guard gives
//     it);
//   - falls in a boundaries.deny_classes class, expanded to the class's
//     documented globs (git_hooks additionally resolves a configured
//     core.hooksPath, repo-relative);
//   - is declared as a protected/generated path in
//     boundaries.protected_paths;
//   - or is a changed package.json/deno.json file whose lifecycle script keys
//     (preinstall, install, postinstall, prepare, prepublish) were introduced
//     or modified — read statically from the JSON, never run.
//
// Every violation carries the T1 explainability pair (rule + reason) and the
// exact manifest field. Exit codes from the existing six: 0 clean, 1 usage,
// 2 invalid manifest, 3 not found (not a git repository), 5 when blocked
// paths are found. Pure read: no writes, no repository code executed,
// deterministic — two invocations against the same tree are byte-identical.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/guard"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// diffCheckData is the data payload of the diff check envelope: the manifest
// it judged against, every changed path the diff reported (sorted), the
// configured core.hooksPath when one is set ("" when not), and the violations.
type diffCheckData struct {
	Path       string            `json:"path"`
	Changed    []string          `json:"changed"`
	HooksPath  string            `json:"hooks_path"`
	Violations []guard.Violation `json:"violations"`
}

// lifecycleScriptKeys are the package-manager lifecycle keys a changed
// package.json/deno.json file must not introduce or modify without naming
// them: they execute automatically on install.
var lifecycleScriptKeys = []string{"preinstall", "install", "postinstall", "prepare", "prepublish"}

// lifecycleManifestNames are the static-manifest basenames judged for
// lifecycle script keys.
var lifecycleManifestNames = map[string]bool{
	"package.json": true,
	"deno.json":    true,
	"deno.jsonc":   true,
}

// runDiff dispatches the diff command family. Today the only subcommand is
// check.
func runDiff(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) < 2 {
		return usageError(prog, f, "diff requires a subcommand: check", "diff", stdout, stderr)
	}
	if positional[1] != "check" {
		return usageError(prog, f, fmt.Sprintf("unknown diff subcommand %q: must be check", positional[1]), "diff", stdout, stderr)
	}
	if len(positional) > 3 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[2:], " "), "diff", stdout, stderr)
	}
	return runDiffCheck(f, prog, positional, stdout, stderr)
}

// runDiffCheck implements `jai_faust diff check [path]`.
func runDiffCheck(f flags, prog string, positional []string, stdout, stderr io.Writer) int {
	const cmdName = "diff check"
	// Resolve the manifest (a directory argument names the repository) and
	// validate it: exit 3 not found, 2 invalid, exactly like every read that
	// judges against a manifest.
	rest := positional[2:]
	mp := resolveManifestPath(f, rest)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure(cmdName, f, res, stdout); code != 0 {
		return code
	}
	repoRoot, err := filepath.Abs(filepath.Dir(res.ManifestPath))
	if err != nil {
		repoRoot = filepath.Dir(res.ManifestPath)
	}

	// Not a git repository: there is no working-tree diff to judge (exit 3).
	if err := gitQuiet(repoRoot, "rev-parse", "--is-inside-work-tree"); err != nil {
		return diffNotRepo(f, cmdName, repoRoot, stdout)
	}

	// The working-tree diff: tracked modifications plus untracked paths.
	// -z keeps the path list exact (no quoting of unusual characters); both
	// calls only NAME paths, nothing in the repository is executed.
	tracked, err := gitLines(repoRoot, "diff", "--name-only", "-z")
	if err != nil {
		return diffGitFailure(f, cmdName, err, stdout)
	}
	untracked, err := gitLines(repoRoot, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return diffGitFailure(f, cmdName, err, stdout)
	}
	changed := dedupeSorted(append(tracked, untracked...))

	// The configured core.hooksPath, when set: git_hooks additionally
	// resolves to it, repo-relative (an absolute path outside the repository
	// cannot appear in the repo-relative diff, so it contributes nothing).
	hooksPath := ""
	if out, err := gitOutput(repoRoot, "config", "--get", "core.hooksPath"); err == nil {
		hp := strings.TrimSpace(out)
		if hp != "" {
			if filepath.IsAbs(hp) {
				if rel, rerr := filepath.Rel(repoRoot, hp); rerr == nil && !strings.HasPrefix(rel, "..") {
					hp = rel
				} else {
					hp = ""
				}
			}
			hooksPath = filepath.Clean(hp)
		}
	}

	boundaries := res.Manifest.Boundaries
	var violations []guard.Violation
	var warnings []string

	// deny_paths: the existing guard matcher, so the rule/reason pair and the
	// boundary field are exactly what guard --paths gives for the same path.
	// RulesFromBoundaries is nil-safe: a nil boundaries section yields empty
	// rule slices and CheckPaths reports nothing, so no nil guard is needed.
	_, denyPaths := guard.RulesFromBoundaries(boundaries)
	violations = append(violations, guard.CheckPaths(changed, denyPaths)...)

	// deny_classes: each declared class expands to its documented globs; the
	// first matching glob names the violation, one per (path, class).
	if boundaries != nil && len(boundaries.DenyClasses) > 0 {
		for _, p := range changed {
			for i, id := range boundaries.DenyClasses {
				globs := manifest.BoundaryClassGlobs(id)
				if id == "git_hooks" && hooksPath != "" {
					globs = append(globs, hooksPath+"/**")
				}
				for _, g := range globs {
					if manifest.MatchPathGlob(g, p) {
						boundary := fmt.Sprintf("boundaries.deny_classes[%d]", i)
						violations = append(violations, guard.Violation{
							Code:     "deny_class",
							Pattern:  g,
							Input:    p,
							Boundary: boundary,
							Rule:     fmt.Sprintf("deny_classes[%d]", i),
							Reason:   classReason(boundary, id),
						})
						break
					}
				}
			}
		}
	}

	// protected_paths: protected/generated paths, same entry union as
	// deny_paths; a changed path matching one is reported with its field.
	if boundaries != nil && len(boundaries.ProtectedPaths) > 0 {
		for _, p := range changed {
			for j, pattern := range boundaries.ProtectedPaths {
				if manifest.MatchPathGlob(pattern, p) {
					boundary := fmt.Sprintf("boundaries.protected_paths[%d]", j)
					violations = append(violations, guard.Violation{
						Code:     "protected_path",
						Pattern:  pattern,
						Input:    p,
						Boundary: boundary,
						Rule:     fmt.Sprintf("protected_paths[%d]", j),
						Reason:   protectedReason(boundary, boundaries.ProtectedPathWhys[pattern]),
					})
				}
			}
		}
	}

	// Lifecycle script keys: changed package.json/deno.json files are read
	// statically (the JSON is data, never a script) and every lifecycle key
	// introduced or modified is a violation naming the key.
	lv, w := checkLifecycleScripts(repoRoot, changed)
	violations = append(violations, lv...)
	warnings = append(warnings, w...)

	// Stable order: path, then rule, then pattern — deterministic and tight.
	sort.SliceStable(violations, func(a, b int) bool {
		va, vb := violations[a], violations[b]
		if va.Input != vb.Input {
			return va.Input < vb.Input
		}
		if va.Rule != vb.Rule {
			return va.Rule < vb.Rule
		}
		return va.Pattern < vb.Pattern
	})

	data := diffCheckData{
		Path:       res.ManifestPath,
		Changed:    nonNil(changed),
		HooksPath:  hooksPath,
		Violations: violations,
	}
	if len(violations) > 0 {
		writeDiffViolations(f, cmdName, data, warnings, stdout)
		return 5
	}
	writeDiffSuccess(f, cmdName, data, warnings, stdout)
	return 0
}

// classReason is the failure-as-instruction reason for a deny_classes
// violation: it names the class, the exact manifest field and what to do
// instead. Text, never a question (S2: the core never prompts).
func classReason(boundary, classID string) string {
	return fmt.Sprintf("this path is denied by boundary class %s (%s): %s files execute automatically — ask the repo owner before touching one",
		classID, boundary, classID)
}

// protectedReason is the failure-as-instruction reason for a
// protected_paths violation, carrying the entry's why when declared.
func protectedReason(boundary, why string) string {
	if why != "" {
		return fmt.Sprintf("this path is declared protected/generated by %s: %s; ask the repo owner or regenerate it through its declared generator", boundary, why)
	}
	return fmt.Sprintf("this path is declared protected/generated by %s; ask the repo owner or regenerate it through its declared generator", boundary)
}

// checkLifecycleScripts judges every changed package.json/deno.json file:
// the working-tree bytes are parsed statically (never executed) and a
// lifecycle key introduced or modified versus HEAD is a violation naming the
// key. A file HEAD cannot provide (untracked, deleted, no commit yet) is
// judged fail-closed: every lifecycle key present is reported as introduced.
// A file that exists but cannot be parsed is reported in warnings — its keys
// cannot be named, and the manifest itself is still valid.
func checkLifecycleScripts(repoRoot string, changed []string) ([]guard.Violation, []string) {
	var violations []guard.Violation
	var warnings []string
	for _, p := range changed {
		if !lifecycleManifestNames[filepath.Base(p)] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(repoRoot, p))
		if err != nil {
			if !os.IsNotExist(err) {
				warnings = append(warnings, fmt.Sprintf("%s: could not be read for the lifecycle check (%v); its lifecycle keys were not judged", p, err))
			}
			continue // deleted or unreadable: nothing to judge
		}
		newKeys, ok := lifecycleKeysForPath(p, data)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s: not valid JSON; its lifecycle keys could not be judged statically", p))
			continue
		}
		baseKeys, haveBase := headLifecycleKeys(repoRoot, p)
		for _, key := range lifecycleScriptKeys { // declaration order: deterministic
			v, present := newKeys[key]
			if !present {
				continue
			}
			if haveBase {
				if bv, ok := baseKeys[key]; ok && reflect.DeepEqual(bv, v) {
					continue // present in base and unchanged: not a change to it
				}
			}
			field := p + "#" + key
			if isPackageJSON(p) {
				field = p + "#scripts." + key
			}
			violations = append(violations, guard.Violation{
				Code:     "lifecycle_script",
				Pattern:  key,
				Input:    p,
				Boundary: field,
				Rule:     "lifecycle_scripts",
				Reason:   fmt.Sprintf("this change introduces or modifies the lifecycle script key %q (%s); lifecycle scripts execute automatically on install — ask the repo owner before adding or changing one", key, field),
			})
		}
	}
	return violations, warnings
}

// isPackageJSON reports whether p is a package.json (its lifecycle keys live
// under scripts; the deno manifests carry them at the top level).
func isPackageJSON(p string) bool {
	return filepath.Base(p) == "package.json"
}

// lifecycleKeysForPath extracts the lifecycle keys for one changed manifest
// path: package.json looks under "scripts", the deno manifests at the top
// level. Returns the present lifecycle keys mapped to their values (sorted
// iteration happens at the call site) and ok=false when the document is not
// valid JSON.
func lifecycleKeysForPath(p string, data []byte) (map[string]any, bool) {
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, false
	}
	source := doc
	if isPackageJSON(p) {
		scripts, ok := doc["scripts"].(map[string]any)
		if !ok {
			return map[string]any{}, true // no scripts object: no lifecycle keys
		}
		source = scripts
	}
	out := map[string]any{}
	for _, key := range lifecycleScriptKeys {
		if v, ok := source[key]; ok {
			out[key] = v
		}
	}
	return out, true
}

// headLifecycleKeys reads the HEAD version of p statically (git show, a read
// of committed data — never executed) and extracts its lifecycle keys.
// haveBase is false when HEAD cannot provide the file (untracked, deleted,
// no commit yet) or when it is not valid JSON: the caller then judges every
// present key as introduced (fail-closed).
func headLifecycleKeys(repoRoot, p string) (map[string]any, bool) {
	out, err := gitOutput(repoRoot, "show", "HEAD:"+p)
	if err != nil {
		return nil, false
	}
	keys, ok := lifecycleKeysForPath(p, []byte(out))
	if !ok {
		return nil, false
	}
	return keys, true
}

// diffNotRepo serves the exit-3 envelope (or one text line) for a directory
// that is not a git repository: there is no working-tree diff to judge.
func diffNotRepo(f flags, cmdName, repoRoot string, stdout io.Writer) int {
	msg := fmt.Sprintf("%s is not a git repository; diff check judges the working-tree diff", repoRoot)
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
				Path:      repoRoot,
				Retryable: false,
			},
			Meta: Meta{ExitCode: 3},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "run diff check inside a git repository; jai_faust never initializes one",
			}},
		})
		return 3
	}
	fmt.Fprintf(stdout, "%s\n", msg)
	return 3
}

// diffGitFailure serves the exit-4 envelope (or one text line) when a git
// call failed: the invoked tool failed, which is external_failure.
func diffGitFailure(f flags, cmdName string, err error, stdout io.Writer) int {
	msg := fmt.Sprintf("diff check: git call failed: %v", err)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  cmdName,
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      "external_failure",
				Message:   msg,
				Retryable: true,
			},
			Meta: Meta{ExitCode: 4},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "the git call failed; check the repository state and re-run",
			}},
		})
		return 4
	}
	fmt.Fprintf(stdout, "%s\n", msg)
	return 4
}

// writeDiffSuccess writes the clean envelope (exit 0) or the tight text.
func writeDiffSuccess(f flags, cmdName string, data diffCheckData, warnings []string, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: true,
			Data:     data,
			Warnings: nonNil(warnings),
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return
	}
	fmt.Fprintf(stdout, "diff check: OK (%d changed path(s), no violations)\n", len(data.Changed))
	for _, wmsg := range warnings {
		fmt.Fprintf(stdout, "warning: %s\n", wmsg)
	}
}

// writeDiffViolations writes the violation envelope (exit 5) or the tight
// text: one line per violation carrying rule, pattern, input and reason —
// never a dump (S4).
func writeDiffViolations(f flags, cmdName string, data diffCheckData, warnings []string, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Data:     data,
			Warnings: nonNil(warnings),
			Error: &EnvelopeError{
				Code:       "diff_violations",
				Message:    fmt.Sprintf("diff check: %d violation(s) detected (advisory)", len(data.Violations)),
				Path:       data.Path,
				Retryable:  false,
				Violations: guardViolationsToIssues(data.Violations),
			},
			Meta: Meta{ExitCode: 5},
			Next: []NextEntry{{
				By:      "agent",
				Command: nil,
				Description: "review the changed paths: every violation names the exact manifest field " +
					"(boundaries.deny_paths[i], boundaries.deny_classes[i], boundaries.protected_paths[i]) or the lifecycle key; " +
					"diff check is advisory — the real boundary is the grant (invariant 6)",
			}},
		})
		return
	}
	fmt.Fprintf(stdout, "diff check: %d violation(s) detected\n", len(data.Violations))
	for _, v := range data.Violations {
		fmt.Fprintln(stdout, v.TextLine())
	}
	for _, wmsg := range warnings {
		fmt.Fprintf(stdout, "warning: %s\n", wmsg)
	}
}

// ---- git helpers (reads only; the same tool baseline/delta already shell out to) ----

// gitOutput runs one git read command in repoRoot and returns its stdout.
func gitOutput(repoRoot string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", repoRoot}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// gitQuiet runs one git read command, discarding its output; used for the
// repository probe.
func gitQuiet(repoRoot string, args ...string) error {
	_, err := gitOutput(repoRoot, args...)
	return err
}

// gitLines runs one git read command and splits its NUL-separated output into
// non-empty lines (the -z form keeps paths with unusual characters exact).
func gitLines(repoRoot string, args ...string) ([]string, error) {
	out, err := gitOutput(repoRoot, args...)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\x00"), nil
}

// dedupeSorted returns the sorted unique members of paths.
func dedupeSorted(paths []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

package cli

// init creates the jai_faust.yml scaffold in the target repository and optionally
// installs the AGENTS.md delivery block (SPEC §4.3, §4.3.1). Writes go
// through internal/atomicfs (invariant 3: temp + fsync + re-read + validate +
// rename, serialized by an advisory lock). The scaffold is minimal,
// structural and factual (odd/tasks/faust-tool.md L21): required scalars,
// plus canonical command entries detectable from the repo (go.mod ->
// `go build ./...` / `go test ./...`). No prose, no timestamps.
//
// Idempotency (SPEC §4.3, §4.5): an existing valid manifest without --force
// is never written (exit 0, changed:false); a second run with identical
// inputs leaves the observable state byte-identical.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/pack"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// Flag-value grammar mirrors internal/validate's manifest rules (the regexes
// are unexported there; keeping init's pre-write check identical means a bad
// flag value fails as usage before anything is staged).
var (
	initNameRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}$`)
	initShortRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,15}$`)
	knownStack  = map[string]bool{"go": true, "node": true, "python": true, "postgres": true, "docker": true}
)

// initData is the data payload of the init envelope. changed reports whether
// the run wrote anything (SPEC §7 acceptance: second run exits 0 with
// changed:false). manifest carries the bytes init would write under
// --dry-run/--print; the agents_md members appear only with --agents-md.
type initData struct {
	Path            string  `json:"path"`
	Changed         bool    `json:"changed"`
	Manifest        string  `json:"manifest,omitempty"`
	Pack            string  `json:"pack,omitempty"`
	AgentsMDPath    *string `json:"agents_md_path,omitempty"`
	AgentsMDChanged *bool   `json:"agents_md_changed,omitempty"`
	AgentsMDBlock   string  `json:"agents_md_block,omitempty"`
	// AgentsMDTokensEstimate is the additive faust-context-budget S2 key: the
	// deterministic estimateTokens value of the block init installs, in the
	// same mode. Present and > 0 with --agents-md (including --dry-run),
	// absent without it. It rides last — after every pre-existing key — so no
	// key changes name, type, meaning or position.
	AgentsMDTokensEstimate *int `json:"agents_md_tokens_estimate,omitempty"`
}

func runInit(f flags, prog string, stdout, stderr io.Writer) int {
	if f.AgentsMD && f.Print {
		return usageError(prog, f, "init: flags --agents-md and --print are mutually exclusive", "init", stdout, stderr)
	}
	// S5.1: --mode belongs to --agents-md alone, in init as in show. Usage
	// fails before the manifest is read and before anything is written: a
	// mode without the block it governs, or a value outside the documented
	// pair, is exit 1 — never a guess.
	if f.HasMode {
		if !f.AgentsMD {
			return usageError(prog, f, "init: --mode applies to --agents-md only", "init", stdout, stderr)
		}
		if f.Mode != "pointer" && f.Mode != "compiled" {
			return usageError(prog, f, fmt.Sprintf("init: --mode must be pointer or compiled, got %q", f.Mode), "init", stdout, stderr)
		}
	}

	// Validate --pack early: unknown pack is usage error (exit 1).
	if f.InitPack != "" && !pack.Valid(f.InitPack) {
		validPacks := strings.Join(pack.Names(), ", ")
		return usageError(prog, f, fmt.Sprintf("init: unknown pack %q; valid packs: %s", f.InitPack, validPacks), "init", stdout, stderr)
	}

	mp := resolveManifestPath(f, nil)
	absMP, err := filepath.Abs(mp)
	if err != nil {
		return initWriteFailure(f, absMP, err, stdout)
	}
	repoRoot := filepath.Dir(absMP)
	agentsPath := filepath.Join(repoRoot, "AGENTS.md")

	// ── existing manifest state ───────────────────────────────────────────
	existingData, readErr := os.ReadFile(absMP)
	existingExists := readErr == nil
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return initWriteFailure(f, absMP, readErr, stdout)
	}
	var existingRes *validate.Result
	if existingExists {
		existingRes = validate.Run(validate.Options{ManifestPath: absMP, ConfigPath: f.Config})
		if existingRes.NotFound {
			return manifestFailure("init", f, &validate.Result{
				ManifestPath: absMP,
				Violations: []manifest.Issue{{
					Code:    "config_invalid",
					Message: "jai_faust.yml exists but is not a regular file",
				}},
			}, stdout)
		}
		if len(existingRes.Violations) > 0 && !f.Force {
			// SPEC §4.3: an existing valid manifest is the convergence point;
			// an invalid one is reported, never silently replaced.
			return manifestFailure("init", f, existingRes, stdout)
		}
	}
	existingValid := existingExists && existingRes != nil && len(existingRes.Violations) == 0

	// ── pack validation: marker files must exist (honest rule) ───────────
	// If --pack is given, check that the pack's marker files exist. This is
	// the honest rule: the pack must match observable repo evidence.
	if f.InitPack != "" {
		p := pack.Get(f.InitPack)
		if p != nil {
			foundMarker := pack.CheckMarkers(p, repoRoot)
			if foundMarker == "" {
				// No markers found: exit 2 with clear message.
				msg := pack.MarkerErrorMessage(p, repoRoot)
				return manifestFailure("init", f, &validate.Result{
					ManifestPath: absMP,
					Violations: []manifest.Issue{{
						Code:    "config_invalid",
						Message: msg,
					}},
				}, stdout)
			}
		}
	}

	// ── decide the manifest outcome ───────────────────────────────────────
	// needGenerated: absent manifest, or --force, or an invalid one under
	// --force. An existing valid manifest without --force is left untouched.
	needGenerated := !existingValid || f.Force
	var (
		genManifest *manifest.Manifest
		generated   []byte
		genIssues   []manifest.Issue
		genWarnings []string
	)
	if needGenerated {
		var missing []string
		if f.InitName == "" {
			missing = append(missing, "--name")
		}
		if f.InitShort == "" {
			missing = append(missing, "--short")
		}
		if f.InitPurpose == "" {
			missing = append(missing, "--purpose")
		}
		if len(missing) > 0 {
			return usageError(prog, f, "init: required flags missing: "+strings.Join(missing, " "), "init", stdout, stderr)
		}
		if !initNameRe.MatchString(f.InitName) {
			return usageError(prog, f, fmt.Sprintf("init: --name %q is invalid: must match %s", f.InitName, initNameRe.String()), "init", stdout, stderr)
		}
		if !initShortRe.MatchString(f.InitShort) {
			return usageError(prog, f, fmt.Sprintf("init: --short %q is invalid: must match %s", f.InitShort, initShortRe.String()), "init", stdout, stderr)
		}
		if utf8.RuneCountInString(f.InitPurpose) > 1000 {
			return usageError(prog, f, "init: --purpose is too long (max 1000 characters)", "init", stdout, stderr)
		}
		genManifest = buildInitManifest(f, repoRoot)
		genIssues, genWarnings = generatedManifestIssues(genManifest, repoRoot, f.Config)
		if len(genIssues) > 0 {
			// The scaffold would not validate: report every violation, write
			// nothing (exit 2, config_invalid).
			return manifestFailure("init", f, &validate.Result{
				ManifestPath: absMP,
				Violations:   genIssues,
				Warnings:     genWarnings,
			}, stdout)
		}
		generated, err = manifest.Encode(genManifest)
		if err != nil {
			return initWriteFailure(f, absMP, err, stdout)
		}
		if existingExists && bytes.Equal(existingData, generated) {
			// Identical bytes: even --force converges without a write.
			needGenerated = false
		}
	}
	manifestWrite := needGenerated

	// ── decide the AGENTS.md outcome (SPEC §4.3.1) ────────────────────────
	var (
		agentsBlock   string
		newAgents     []byte
		agentsWrite   bool
		agentsExisted bool
	)
	if f.AgentsMD {
		src := genManifest
		if src == nil {
			src = existingRes.Manifest
		}
		// S5.1: the installed block comes from the shared renderer for the
		// requested delivery mode, so `--mode pointer` installs exactly the
		// bytes `show --agents-md --mode pointer` reads and `--mode compiled`
		// (the default) keeps today's bytes unchanged.
		agentsBlock = agentsMDBlockMode(src, f.Mode, contractPathFor(repoRoot, absMP))
		agentsData, aErr := os.ReadFile(agentsPath)
		agentsExisted = aErr == nil
		if aErr != nil && !errors.Is(aErr, os.ErrNotExist) {
			return initWriteFailure(f, agentsPath, aErr, stdout)
		}
		s := string(agentsData)
		if !agentsExisted {
			newAgents = []byte(agentsBlock)
			agentsWrite = true
		} else {
			bi := strings.Index(s, agentsBeginMarker)
			if bi >= 0 {
				rest := s[bi:]
				ei := strings.Index(rest, agentsEndMarker)
				if ei < 0 {
					// SPEC §4.3.1: begin without end is invalid config.
					return agentsInvalid(f, agentsPath,
						"AGENTS.md has the jai_faust begin marker but no end marker", stdout)
				}
				regionEnd := bi + ei + len(agentsEndMarker)
				if regionEnd < len(s) && s[regionEnd] == '\n' {
					regionEnd++
				}
				newContent := s[:bi] + agentsBlock + s[regionEnd:]
				newAgents = []byte(newContent)
				agentsWrite = newContent != s
			} else {
				newContent := strings.TrimRight(s, "\n") + "\n\n" + agentsBlock
				newAgents = []byte(newContent)
				agentsWrite = newContent != s
			}
		}
	}

	// ── --dry-run / --print: no write, no spawn, no network ───────────────
	if f.DryRun || f.Print {
		if f.AgentsMD {
			if f.JSON {
				ap, ac := agentsPath, false
				est := estimateTokens(agentsBlock)
				writeJSON(stdout, Envelope{
					Schema: "faust/v1", Command: "init", OK: true,
					Data:     initData{Path: absMP, AgentsMDPath: &ap, AgentsMDChanged: &ac, AgentsMDBlock: agentsBlock, AgentsMDTokensEstimate: &est},
					Warnings: nonNil(genWarnings),
					Meta:     Meta{ExitCode: 0},
					Next:     []NextEntry{},
				})
			} else {
				fmt.Fprint(stdout, agentsBlock)
			}
			return 0
		}
		if f.JSON {
			data := initData{Path: absMP}
			if manifestWrite {
				data.Manifest = string(generated)
			} else if f.Print && existingExists {
				data.Manifest = string(existingData)
			}
			if f.InitPack != "" {
				data.Pack = f.InitPack
			}
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "init", OK: true,
				Data:     data,
				Warnings: nonNil(genWarnings),
				Meta:     Meta{ExitCode: 0},
				Next:     []NextEntry{},
			})
		} else {
			switch {
			case manifestWrite:
				fmt.Fprint(stdout, string(generated))
			case f.Print && existingExists:
				fmt.Fprint(stdout, string(existingData))
			default:
				fmt.Fprintln(stdout, "jai_faust.yml: unchanged")
			}
		}
		return 0
	}

	// ── real writes (atomic; failures leave the tree untouched) ───────────
	if manifestWrite {
		var stagedIssues []manifest.Issue
		var stagedWarnings []string
		validateFn := func(path string) error {
			data, rerr := os.ReadFile(path) // re-read the staged bytes
			if rerr != nil {
				return rerr
			}
			m2, pissues := manifest.Parse(data)
			if m2 == nil {
				stagedIssues = append(stagedIssues, pissues...)
				return errors.New("generated manifest did not decode")
			}
			issues, warnings := generatedManifestIssues(m2, repoRoot, f.Config)
			stagedIssues, stagedWarnings = issues, warnings
			if len(issues) > 0 {
				return errors.New("generated manifest is invalid")
			}
			return nil
		}
		if err := atomicfs.Write(absMP, generated, 0o644, validateFn); err != nil {
			if len(stagedIssues) > 0 {
				return manifestFailure("init", f, &validate.Result{
					ManifestPath: absMP,
					Violations:   stagedIssues,
					Warnings:     stagedWarnings,
				}, stdout)
			}
			return initWriteFailure(f, absMP, err, stdout)
		}
	}
	if f.AgentsMD && agentsWrite {
		if err := atomicfs.Write(agentsPath, newAgents, 0o644, nil); err != nil {
			return initWriteFailure(f, agentsPath, err, stdout)
		}
	}

	// ── report ────────────────────────────────────────────────────────────
	if f.JSON {
		data := initData{Path: absMP, Changed: manifestWrite}
		if f.AgentsMD {
			ap, ac := agentsPath, agentsWrite
			data.AgentsMDPath = &ap
			data.AgentsMDChanged = &ac
			est := estimateTokens(agentsBlock)
			data.AgentsMDTokensEstimate = &est
		}
		if f.InitPack != "" {
			data.Pack = f.InitPack
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "init", OK: true,
			Data:     data,
			Warnings: nonNil(genWarnings),
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	}
	if manifestWrite {
		if existingExists {
			fmt.Fprintln(stdout, "jai_faust.yml: replaced")
		} else {
			fmt.Fprintln(stdout, "jai_faust.yml: created")
		}
	} else {
		fmt.Fprintln(stdout, "jai_faust.yml: unchanged")
	}
	for _, wmsg := range genWarnings {
		fmt.Fprintf(stdout, "warning: %s\n", wmsg)
	}
	if f.AgentsMD {
		switch {
		case agentsWrite && !agentsExisted:
			fmt.Fprintln(stdout, "AGENTS.md: created")
		case agentsWrite:
			fmt.Fprintln(stdout, "AGENTS.md: updated")
		default:
			fmt.Fprintln(stdout, "AGENTS.md: unchanged")
		}
	}
	return 0
}

// buildInitManifest assembles the scaffold: required scalars, --stack when
// given, and the canonical go entries when go.mod is detectable in the repo
// (odd/tasks/faust-tool.md L21: concrete commands, no prose). When --pack is
// given, the pack's stack token and commands are used instead of auto-detection.
func buildInitManifest(f flags, repoRoot string) *manifest.Manifest {
	m := &manifest.Manifest{
		Version: 1,
		Name:    f.InitName,
		Short:   f.InitShort,
		Purpose: f.InitPurpose,
		Path:    ".",
	}
	if f.InitPath != "" {
		m.Path = f.InitPath
	}

	// If --pack is given, use the pack's definition.
	if f.InitPack != "" {
		p := pack.Get(f.InitPack)
		if p != nil {
			// Use the pack's stack token and commands.
			m.Stack = []string{p.Name}
			commands := map[string]*manifest.Command{}
			commands["build"] = &manifest.Command{Shorthand: p.Build}
			commands["test"] = &manifest.Command{Shorthand: p.Test}
			if p.Lint != "" {
				commands["lint"] = &manifest.Command{Shorthand: p.Lint}
			}
			m.Commands = commands
			return m
		}
	}

	// Otherwise, use auto-detection (existing behavior).
	stack := f.InitStack
	commands := map[string]*manifest.Command{}
	if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err == nil {
		if len(stack) == 0 {
			stack = []string{"go"}
		}
		commands["build"] = &manifest.Command{Shorthand: "go build ./..."}
		commands["test"] = &manifest.Command{Shorthand: "go test ./..."}
	}
	if len(stack) > 0 {
		m.Stack = stack
	}
	if len(commands) > 0 {
		m.Commands = commands
	}
	return m
}

// generatedManifestIssues checks the rules init's scaffold can trip, with the
// same stable codes and messages internal/validate reports (SPEC §3.5):
// ${VAR} grammar, path existence, directory-ness and repo-root shape, plus
// unknown-stack-token warnings. It runs both under --dry-run (in memory) and
// in the atomic writer's validate step (on the staged bytes), so dry-run and
// the real run reach the same verdict.
func generatedManifestIssues(m *manifest.Manifest, repoRoot, configPath string) ([]manifest.Issue, []string) {
	var issues []manifest.Issue
	var warnings []string

	allowed, werr := manifest.LoadWhitelist(configPath)
	if werr != nil {
		return append(issues, manifest.Issue{
			Code: "config_invalid", Message: "machine config: " + werr.Error(),
		}), warnings
	}
	for _, iss := range manifest.CheckVars(m.Path, allowed) {
		iss.Field = "path"
		issues = append(issues, iss)
	}
	if len(issues) > 0 {
		return issues, warnings
	}

	vars := map[string]string{}
	for name := range allowed {
		if name == "REPO_ROOT" {
			continue
		}
		if v, ok := os.LookupEnv(name); ok {
			vars[name] = v
		}
	}
	vars["REPO_ROOT"] = repoRoot
	resolved, unresolved := manifest.ResolveVars(m.Path, vars)
	if len(unresolved) > 0 {
		names := append([]string(nil), unresolved...)
		sort.Strings(names)
		for _, n := range names {
			warnings = append(warnings, fmt.Sprintf("env_var_unset: %s is not set; path checks were skipped", n))
		}
		return issues, warnings
	}
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(repoRoot, resolved)
	}
	sti, serr := os.Stat(resolved)
	switch {
	case serr != nil:
		issues = append(issues, manifest.Issue{
			Code: "path_missing", Message: fmt.Sprintf("path does not exist: %s", resolved), Field: "path",
		})
	case !sti.IsDir():
		issues = append(issues, manifest.Issue{
			Code: "path_not_dir", Message: fmt.Sprintf("path is not a directory: %s", resolved), Field: "path",
		})
	case !isInitRepoRootDir(resolved):
		issues = append(issues, manifest.Issue{
			Code:    "path_not_repo_root",
			Message: fmt.Sprintf("path does not look like a repository root (no .git, go.mod or jai_faust.yml): %s", resolved),
			Field:   "path",
		})
	}

	for _, tok := range m.Stack {
		if knownStack[tok] || strings.HasPrefix(tok, "x-") {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("unknown_stack_token: token %q is not a known stack token; prefix unknown tokens with x-", tok))
	}
	return issues, warnings
}

func isInitRepoRootDir(dir string) bool {
	for _, candidate := range []string{".git", "go.mod", "jai_faust.yml"} {
		if _, err := os.Stat(filepath.Join(dir, candidate)); err == nil {
			return true
		}
	}
	return false
}

// agentsInvalid reports the SPEC §4.3.1 broken-marker case: exit 2,
// config_invalid, nothing written.
func agentsInvalid(f flags, path, msg string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "init", OK: false,
			Data: nil, Warnings: []string{},
			Error: &EnvelopeError{
				Code: "config_invalid", Message: msg, Path: path, Retryable: false,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By: "user", Command: nil,
				Description: "repair the jai_faust block markers in AGENTS.md, then re-run jai_faust init --agents-md",
			}},
		})
	} else {
		fmt.Fprintln(stdout, "AGENTS.md: INVALID")
		fmt.Fprintf(stdout, "config_invalid: %s\n", msg)
	}
	return 2
}

// initWriteFailure reports a filesystem-level write failure: exit 4
// (external_failure — the atomic write operation itself failed). The original
// target is byte-identical and no temp litter remains (atomicfs guarantees).
func initWriteFailure(f flags, path string, err error, stdout io.Writer) int {
	msg := fmt.Sprintf("cannot write %s: %v", path, err)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "init", OK: false,
			Data: nil, Warnings: []string{},
			Error: &EnvelopeError{
				Code: "external_failure", Message: msg, Path: path, Retryable: false,
			},
			Meta: Meta{ExitCode: 4},
			Next: []NextEntry{{
				By: "user", Command: nil,
				Description: "fix the filesystem error, then re-run jai_faust init",
			}},
		})
	} else {
		fmt.Fprintln(stdout, filepath.Base(path)+": WRITE FAILED")
		fmt.Fprintln(stdout, err)
	}
	return 4
}

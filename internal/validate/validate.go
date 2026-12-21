// Package validate checks jai_faust.yml invariants (SPEC §3.5) on top of strict
// decode. It may import manifest; it imports no other internal package.
package validate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Javi3Code/jai_faust/internal/manifest"
)

var (
	nameRe       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}$`)
	shortRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,15}$`)
	stdinModes   = map[string]bool{"inherit": true, "close": true, "null": true}
	streams      = map[string]bool{"stdout": true, "stderr": true}
	knownStack   = map[string]bool{"go": true, "node": true, "python": true, "postgres": true, "docker": true}
	knownCmdKey  = map[string]bool{"build": true, "test": true, "lint": true, "run": true}
)

type Options struct {
	ManifestPath string
	Strict       bool
	ConfigPath   string
}

type Result struct {
	NotFound     bool
	ManifestPath string
	Manifest     *manifest.Manifest
	Violations   []manifest.Issue
	Warnings     []string
}

func Run(opts Options) *Result {
	res := &Result{}
	mp := opts.ManifestPath
	if mp == "" {
		mp = "jai_faust.yml"
	}
	if p, err := filepath.Abs(mp); err == nil {
		mp = p
	}
	res.ManifestPath = mp

	fi, lerr := os.Lstat(mp)
	if lerr != nil {
		res.NotFound = true
		return res
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		res.addViolation("symlinked_manifest",
			"jai_faust.yml is a symlink; the manifest must be a regular file inside the repository", "")
	}
	if fi.IsDir() {
		res.NotFound = true
		return res
	}

	data, rerr := os.ReadFile(mp)
	if rerr != nil {
		res.addViolation("decode_error", "cannot read manifest: "+rerr.Error(), "")
		return res
	}
	m, issues := manifest.Parse(data)
	res.Violations = append(res.Violations, issues...)
	if m == nil {
		sortResult(res)
		return res
	}
	res.Manifest = m

	repoRoot := filepath.Dir(mp)

	// Machine config (whitelist). A failure here blocks remaining checks:
	// the machine config is not jai_faust.yml and must be fixed by the operator.
	allowed, werr := manifest.LoadWhitelist(opts.ConfigPath)
	if werr != nil {
		res.addViolation("config_invalid", "machine config: "+werr.Error(), "")
		sortResult(res)
		return res
	}

	// ── Required scalar fields ────────────────────────────────────────────
	if m.Name == "" {
		res.addViolation("missing_field", "name is required", "name")
	} else if !nameRe.MatchString(m.Name) {
		res.addViolation("invalid_name", fmt.Sprintf("name %q does not match ^[a-z0-9][a-z0-9._-]{1,62}$", m.Name), "name")
	}
	if m.Short == "" {
		res.addViolation("missing_field", "short is required", "short")
	} else if !shortRe.MatchString(m.Short) {
		res.addViolation("invalid_short", fmt.Sprintf("short %q does not match ^[a-z0-9][a-z0-9-]{0,15}$", m.Short), "short")
	}
	if m.Purpose == "" {
		res.addViolation("missing_field", "purpose is required", "purpose")
	} else if utf8.RuneCountInString(m.Purpose) > 1000 {
		res.addViolation("invalid_purpose", "purpose must be 1-1000 characters", "purpose")
	}
	if m.Path == "" {
		res.addViolation("missing_field", "path is required", "path")
	}

	// ── ${VAR} grammar check ──────────────────────────────────────────────
	checkStr := func(s, field string) {
		for _, iss := range manifest.CheckVars(s, allowed) {
			iss.Field = field
			res.Violations = append(res.Violations, iss)
		}
	}
	pathVarIssues := manifest.CheckVars(m.Path, allowed)
	for _, iss := range pathVarIssues {
		iss.Field = "path"
		res.Violations = append(res.Violations, iss)
	}
	for key, cmd := range m.Commands {
		checkStr(cmd.Cwd, fmt.Sprintf("commands.%s.cwd", key))
		for k, v := range cmd.Env {
			checkStr(v, fmt.Sprintf("commands.%s.env.%s", key, k))
		}
	}
	for i, svc := range m.Services {
		checkStr(svc.Cwd, fmt.Sprintf("services[%d].cwd", i))
		for k, v := range svc.Env {
			checkStr(v, fmt.Sprintf("services[%d].env.%s", i, k))
		}
	}
	if m.Tooling != nil {
		for i, s := range m.Tooling.MCP {
			for j, a := range s.Args {
				checkStr(a, fmt.Sprintf("tooling.mcp[%d].args[%d]", i, j))
			}
		}
	}

	// ── Path resolution + existence ───────────────────────────────────────
	// Skipped when the ${VAR} grammar itself is invalid: the violations are
	// already reported and resolving would double-report.
	if m.Path != "" && len(pathVarIssues) == 0 {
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
			for _, n := range dedup(names) {
				res.Warnings = append(res.Warnings,
					fmt.Sprintf("env_var_unset: %s is not set; path checks were skipped", n))
			}
		} else {
			if !filepath.IsAbs(resolved) {
				resolved = filepath.Join(repoRoot, resolved)
			}
			sti, serr := os.Stat(resolved)
			switch {
			case serr != nil:
				res.addViolation("path_missing",
					fmt.Sprintf("path does not exist: %s", resolved), "path")
			case !sti.IsDir():
				res.addViolation("path_not_dir",
					fmt.Sprintf("path is not a directory: %s", resolved), "path")
			default:
				if !isRepoRootDir(resolved) {
					res.addViolation("path_not_repo_root",
						fmt.Sprintf("path does not look like a repository root (no .git, go.mod or jai_faust.yml): %s", resolved),
						"path")
				}
			}
		}
	}

	// ── Boundaries ────────────────────────────────────────────────────────
	if m.Boundaries != nil {
		for _, p := range m.Boundaries.DenyPaths {
			if filepath.IsAbs(p) {
				res.addViolation("deny_path_absolute",
					fmt.Sprintf("deny_path entry %q is absolute; globs must be repo-relative", p), "")
			} else {
				cleaned := filepath.Clean(p)
				if cleaned == ".." || strings.HasPrefix(cleaned, "../") || hasDotDotElement(p) {
					res.addViolation("deny_path_escape",
						fmt.Sprintf("deny_path entry %q escapes the repository root", p), "")
				}
			}
		}
	}

	// ── Commands ──────────────────────────────────────────────────────────
	keys := sortedKeys(m.Commands)
	for _, key := range keys {
		cmd := m.Commands[key]
		if !knownCmdKey[key] && !strings.HasPrefix(key, "x-") {
			res.addViolation("invalid_command_key",
				fmt.Sprintf("command key %q is not build/test/lint/run and does not start with x-", key),
				"commands."+key)
		}
		cmdStr := cmd.Shorthand
		if cmdStr == "" {
			cmdStr = cmd.Cmd
		}
		if cmdStr == "" {
			res.addViolation("missing_field", "command has no cmd", "commands."+key+".cmd")
		}
		if cmd.StdinMode != "" && !stdinModes[cmd.StdinMode] {
			res.addViolation("invalid_enum",
				fmt.Sprintf("stdin_mode %q is not inherit|close|null", cmd.StdinMode),
				"commands."+key+".stdin_mode")
		}
		if cmd.MaxOutputBytes != nil && *cmd.MaxOutputBytes < 1024 {
			res.addViolation("invalid_max_output_bytes",
				fmt.Sprintf("max_output_bytes must be >= 1024, got %d", *cmd.MaxOutputBytes),
				"commands."+key+".max_output_bytes")
		}
		for _, tool := range cmd.RequireTools {
			if _, err := exec.LookPath(tool); err != nil {
				res.Warnings = append(res.Warnings,
					fmt.Sprintf("require_tools_missing: %s required by commands.%s is not on PATH", tool, key))
			}
		}
	}

	// ── Services ──────────────────────────────────────────────────────────
	seenSvc := map[string]bool{}
	for i, svc := range m.Services {
		idx := fmt.Sprintf("services[%d]", i)
		if svc.Name == "" {
			res.addViolation("missing_field", "service has no name", idx+".name")
		} else if seenSvc[svc.Name] {
			res.addViolation("service_name_dup",
				fmt.Sprintf("service name %q is declared more than once", svc.Name), idx+".name")
		} else {
			seenSvc[svc.Name] = true
		}
		if svc.Cmd == "" {
			res.addViolation("missing_field", "service has no cmd", idx+".cmd")
		}
		n := 0
		if svc.Readiness.Port != nil {
			n++
		}
		if svc.Readiness.HTTP != nil {
			n++
		}
		if svc.Readiness.Log != nil {
			n++
		}
		rf := idx + ".readiness"
		switch {
		case n == 0:
			res.addViolation("readiness_missing", "readiness requires exactly one of port, http, log", rf)
		case n > 1:
			res.addViolation("readiness_ambiguous", "readiness declares multiple probes; must choose one", rf)
		default:
			if svc.Readiness.Port != nil {
				p := *svc.Readiness.Port
				if p < 1 || p > 65535 {
					res.addViolation("invalid_port",
						fmt.Sprintf("port %d is outside 1-65535", p),
						rf)
				}
			}
			if svc.Readiness.HTTP != nil {
				if svc.Readiness.HTTP.URL == "" {
					res.addViolation("missing_field", "http readiness requires a url", rf+".http.url")
				}
			}
			if svc.Readiness.Log != nil {
				if svc.Readiness.Log.Pattern == "" {
					res.addViolation("missing_field", "log readiness requires a pattern", rf+".log.pattern")
				}
				if svc.Readiness.Log.Stream != "" && !streams[svc.Readiness.Log.Stream] {
					res.addViolation("invalid_enum",
						fmt.Sprintf("log stream %q is not stdout or stderr", svc.Readiness.Log.Stream),
						rf+".log.stream")
				}
			}
		}
	}

	// ── Tooling ───────────────────────────────────────────────────────────
	if m.Tooling != nil {
		t := m.Tooling
		seenMCP := map[string]bool{}
		for i, s := range t.MCP {
			idx := fmt.Sprintf("tooling.mcp[%d]", i)
			if s.Name == "" {
				res.addViolation("missing_field", "mcp server has no name", idx+".name")
			} else if seenMCP[s.Name] {
				res.addViolation("mcp_name_dup",
					fmt.Sprintf("mcp server name %q is declared more than once", s.Name), idx+".name")
			} else {
				seenMCP[s.Name] = true
			}
			switch s.Transport {
			case "stdio":
				if s.Command == "" {
					res.addViolation("mcp_transport_fields",
						"stdio transport requires command", idx+".transport")
				}
				if s.URL != "" {
					res.addViolation("mcp_transport_fields",
						"url is not allowed on a stdio entry", idx+".transport")
				}
			case "http":
				if s.URL == "" {
					res.addViolation("mcp_transport_fields",
						"http transport requires url", idx+".transport")
				}
			default:
				res.addViolation("mcp_transport_fields",
					fmt.Sprintf("transport %q is not stdio or http", s.Transport), idx+".transport")
			}
		}
		for i, sk := range t.Skills {
			res.Violations = append(res.Violations, checkContainment(repoRoot, sk,
				fmt.Sprintf("tooling.skills[%d]", i))...)
		}
		for i, sa := range t.Subagents {
			idx := fmt.Sprintf("tooling.subagents[%d]", i)
			if sa.Name == "" {
				res.addViolation("missing_field", "subagent has no name", idx+".name")
			}
			res.Violations = append(res.Violations, checkContainment(repoRoot, sa.Path, idx+".path")...)
		}
		if t.Permissions != nil {
			allow := map[string]bool{}
			for _, a := range t.Permissions.Allow {
				allow[a] = true
			}
			for _, d := range t.Permissions.Deny {
				if allow[d] {
					res.addViolation("deny_overflow",
						fmt.Sprintf("token %q appears in both permissions.allow and permissions.deny", d),
						"tooling.permissions.deny")
				}
			}
		}
	}

	// ── Context ───────────────────────────────────────────────────────────
	if m.Context != nil {
		for i, l := range m.Context.Links {
			idx := fmt.Sprintf("context.links[%d]", i)
			if !strings.HasPrefix(l.URL, "http://") &&
				!strings.HasPrefix(l.URL, "https://") &&
				!strings.HasPrefix(l.URL, "file://") {
				res.addViolation("invalid_link_url",
					fmt.Sprintf("link url %q must be http://, https:// or file://", l.URL),
					idx+".url")
			}
		}
		for i, d := range m.Context.Docs {
			res.Violations = append(res.Violations, checkContainment(repoRoot, d,
				fmt.Sprintf("context.docs[%d]", i))...)
		}
	}

	// ── Procedures (harness-major T1) ─────────────────────────────────────
	// The existence half of the procedures path containment rule, judged by
	// the same machinery skills/subagents/context.docs use. The lexical half
	// (absolute path, .. escape) and the missing-path report are decode-time
	// Issues from manifest.Parse, so an empty path is skipped here: it is
	// already reported, and reporting it twice would double the violation.
	for i, p := range m.Procedures {
		if p.Path == "" {
			continue
		}
		res.Violations = append(res.Violations, checkContainment(repoRoot, p.Path,
			fmt.Sprintf("procedures[%d].path", i))...)
	}

	// ── Hooks (harness-major T2) ─────────────────────────────────────────
	// The existence half of the hooks path containment rule, judged by the
	// same machinery skills/subagents/context.docs/procedures use: a declared
	// script path must exist and be a regular file inside the repo. The
	// lexical half (absolute path, .. escape) and the empty-entry report are
	// decode-time Issues from manifest.Parse, so an empty path is skipped
	// here: it is already reported, and reporting it twice would double the
	// violation. The cmd form has no path to judge.
	if m.Hooks != nil {
		hookPath := func(key string, e *manifest.HookEntry) {
			if e == nil || e.Shorthand == "" {
				return
			}
			res.Violations = append(res.Violations, checkContainment(repoRoot, e.Shorthand,
				"hooks."+key)...)
		}
		hookPath("pre_commit", m.Hooks.PreCommit)
		hookPath("pre_push", m.Hooks.PrePush)
		hookPath("ci", m.Hooks.Ci)
	}

	// ── Stack tokens ──────────────────────────────────────────────────────
	for _, tok := range m.Stack {
		if knownStack[tok] {
			continue
		}
		if strings.HasPrefix(tok, "x-") {
			continue
		}
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("unknown_stack_token: token %q is not a known stack token; prefix unknown tokens with x-", tok))
	}

	// ── Setup ──────────────────────────────────────────────────────────────
	// Spec §3.5 + T40/S11: validate ${VAR} grammar in setup fields.
	if m.Setup != nil {
		s := m.Setup
		for i, env := range s.Environment {
			for _, iss := range manifest.CheckVars(env, allowed) {
				iss.Field = fmt.Sprintf("setup.environment[%d]", i)
				res.Violations = append(res.Violations, iss)
			}
		}
		for i, cmd := range s.ValidationCommands {
			for _, iss := range manifest.CheckVars(cmd, allowed) {
				iss.Field = fmt.Sprintf("setup.validation_commands[%d]", i)
				res.Violations = append(res.Violations, iss)
			}
		}
	}

	// ── Verification ───────────────────────────────────────────────────────
	// T40/S11: validate ${VAR} grammar in verification.checks.
	if m.Verification != nil {
		v := m.Verification
		for i, cmd := range v.Checks {
			for _, iss := range manifest.CheckVars(cmd, allowed) {
				iss.Field = fmt.Sprintf("verification.checks[%d]", i)
				res.Violations = append(res.Violations, iss)
			}
		}
	}

	// ── Strict escalation ─────────────────────────────────────────────────
	if opts.Strict {
		var kept []string
		for _, w := range res.Warnings {
			if strings.HasPrefix(w, "unknown_stack_token:") ||
				strings.HasPrefix(w, "require_tools_missing:") {
				idx := strings.Index(w, ": ")
				code := w[:idx]
				msg := w[idx+2:]
				res.Violations = append(res.Violations, manifest.Issue{
					Code:    code,
					Message: msg,
					Field:   "",
				})
			} else {
				kept = append(kept, w)
			}
		}
		res.Warnings = kept
	}

	sortResult(res)
	return res
}

// ── helpers ───────────────────────────────────────────────────────────────

func (r *Result) addViolation(code, message, field string) {
	r.Violations = append(r.Violations, manifest.Issue{
		Code:    code,
		Message: message,
		Field:   field,
	})
}

func isRepoRootDir(dir string) bool {
	for _, candidate := range []string{".git", "go.mod", "jai_faust.yml"} {
		if _, err := os.Stat(filepath.Join(dir, candidate)); err == nil {
			return true
		}
	}
	return false
}

func checkContainment(repoRoot, rel, field string) []manifest.Issue {
	if rel == "" {
		return []manifest.Issue{{Code: "missing_field", Message: "contains an empty path", Field: field}}
	}
	if filepath.IsAbs(rel) {
		return []manifest.Issue{{Code: "containment_violation", Message: "path is absolute; must be repo-relative", Field: field}}
	}
	cleaned := filepath.Clean(rel)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return []manifest.Issue{{Code: "containment_violation", Message: "path escapes the repository root", Field: field}}
	}
	full := filepath.Join(repoRoot, rel)
	fi, err := os.Stat(full)
	if err != nil {
		return []manifest.Issue{{Code: "containment_violation", Message: fmt.Sprintf("path does not exist: %s", rel), Field: field}}
	}
	if !fi.Mode().IsRegular() {
		return []manifest.Issue{{Code: "containment_violation", Message: "path is not a regular file", Field: field}}
	}
	evalRoot, errR := filepath.EvalSymlinks(repoRoot)
	evalFull, errF := filepath.EvalSymlinks(full)
	if errR == nil && errF == nil {
		relP, errP := filepath.Rel(evalRoot, evalFull)
		if errP == nil && (relP == ".." || strings.HasPrefix(relP, "../")) {
			return []manifest.Issue{{Code: "containment_violation", Message: "path resolves outside the repository", Field: field}}
		}
	}
	return nil
}

func hasDotDotElement(s string) bool {
	parts := strings.Split(s, "/")
	for _, p := range parts {
		if p == ".." {
			return true
		}
	}
	return false
}

func sortedKeys[K ~string, V any](m map[K]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	return keys
}

func dedup(s []string) []string {
	out := s[:0]
	for i, v := range s {
		if i == 0 || s[i-1] != v {
			out = append(out, v)
		}
	}
	return out
}

func sortResult(res *Result) {
	sort.SliceStable(res.Violations, func(i, j int) bool {
		if res.Violations[i].Field != res.Violations[j].Field {
			return res.Violations[i].Field < res.Violations[j].Field
		}
		if res.Violations[i].Code != res.Violations[j].Code {
			return res.Violations[i].Code < res.Violations[j].Code
		}
		return res.Violations[i].Message < res.Violations[j].Message
	})
	sort.Strings(res.Warnings)
}
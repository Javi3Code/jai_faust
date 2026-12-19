package manifest

import (
	"path"
	"strings"
)

// Boundary classes (T5 of the agent-toolbox batch, S1-S3): the declarative
// families of self-executing files — "write-now-auto-exec-later" — that a
// repo can name instead of listing every path. A class id resolves to a
// documented set of repo-relative globs; a class declared in
// boundaries.deny_classes denies any path that matches one of its globs,
// and `jai_faust diff check` judges the working-tree diff against the
// expansion. The table is fixed in code (like the always-blocked tier):
// a manifest can USE a class, never define or extend one, so the class set
// cannot be edited through the manifest that relies on it.

// BoundaryClassOrder lists the class ids in documented order.
var BoundaryClassOrder = []string{
	"git_hooks",
	"ci_workflows",
	"lifecycle_scripts",
	"shell_startup",
	"agent_config",
}

// boundaryClassGlobs maps each class id to its documented path set, relative
// to the repository root, using the deny_paths glob semantics (MatchPathGlob).
//
//   - git_hooks:        .git/hooks/** — plus any configured core.hooksPath,
//     resolved repo-relative at judgment time (internal/cli/diff.go).
//   - ci_workflows:     .github/workflows/**, .gitlab-ci.yml,
//     .circleci/**, azure-pipelines.yml
//   - lifecycle_scripts: Makefile, Taskfile*, justfile, *.mk — the scripts a
//     task runner executes; package.json/deno.json lifecycle keys live in a
//     file and are judged statically by `jai_faust diff check`, not by this class.
//   - shell_startup:    .envrc, .bashrc, .zshrc, .profile, .config/fish/**
//   - agent_config:     .claude/**, .cursor/**, .agents/**, AGENTS.md,
//     CLAUDE.md, jai_faust.yml — the files an agent reads as instruction.
var boundaryClassGlobs = map[string][]string{
	"git_hooks": {".git/hooks/**"},
	"ci_workflows": {
		".github/workflows/**",
		".gitlab-ci.yml",
		".circleci/**",
		"azure-pipelines.yml",
	},
	"lifecycle_scripts": {
		"Makefile",
		"Taskfile*",
		"justfile",
		"*.mk",
	},
	"shell_startup": {
		".envrc",
		".bashrc",
		".zshrc",
		".profile",
		".config/fish/**",
	},
	"agent_config": {
		".claude/**",
		".cursor/**",
		".agents/**",
		"AGENTS.md",
		"CLAUDE.md",
		"jai_faust.yml",
	},
}

// IsBoundaryClass reports whether id is one of the documented class ids.
func IsBoundaryClass(id string) bool {
	_, ok := boundaryClassGlobs[id]
	return ok
}

// BoundaryClassGlobs returns the documented glob expansion of a class id
// (nil for an unknown id). The returned slice is a fresh copy: callers may
// extend it (the configured core.hooksPath expansion) without touching the
// table.
func BoundaryClassGlobs(id string) []string {
	globs, ok := boundaryClassGlobs[id]
	if !ok {
		return nil
	}
	out := make([]string, len(globs))
	copy(out, globs)
	return out
}

// MatchPathGlob implements the deny_paths glob semantics for repo-relative
// paths: * matches within a path component, ** matches across components,
// ? matches one character, everything else matches literally. It mirrors
// internal/guard's matcher so a class expansion judges a path exactly the
// way a hand-written deny_paths glob would (internal/guard cannot export it
// and internal/manifest imports no other internal package, so the semantics
// are restated here and pinned by the class sample-path tests).
func MatchPathGlob(pattern, name string) bool {
	if pattern == "**" || pattern == "*" {
		return true
	}
	if strings.Contains(pattern, "**") {
		return matchDoubleStar(pattern, name)
	}
	matched, err := path.Match(pattern, name)
	if err != nil {
		// Malformed pattern: data, never an error source — no match.
		return false
	}
	return matched
}

// matchDoubleStar handles patterns containing **: it splits the pattern on
// ** and tries to match the segments in order, allowing ** to absorb any
// sequence of characters including path separators (the same algorithm
// internal/guard uses for deny_paths).
func matchDoubleStar(pattern, name string) bool {
	parts := strings.Split(pattern, "**")
	if len(parts) == 0 {
		return false
	}
	if parts[0] != "" {
		if !strings.HasPrefix(name, parts[0]) {
			return false
		}
		name = name[len(parts[0]):]
	}
	if len(parts) == 2 && parts[1] == "" {
		return true
	}
	for i := 0; i <= len(name); i++ {
		if matched, err := path.Match(parts[len(parts)-1], name[i:]); err == nil && matched {
			return true
		}
	}
	return false
}

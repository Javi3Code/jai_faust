package guard

// Always-blocked tier tests (T3, S5-S6). The tier is a hardcoded list in
// code: no manifest, no grant and no flag can ever allow a tier command.
// These tests pin the tier's observable behaviour through the public check
// functions (never internal storage): every tier shape denies with rule
// `always_blocked`, benign commands are NOT caught, and the tier fires
// before the manifest boundaries are consulted (deny-wins).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tierViolation asserts v is a well-formed always-blocked violation and
// returns it.
func assertTierViolation(t *testing.T, vs []Violation, wantPattern string) Violation {
	t.Helper()
	if len(vs) != 1 {
		t.Fatalf("expected exactly 1 tier violation, got %d: %+v", len(vs), vs)
	}
	v := vs[0]
	if v.Code != "always_blocked" {
		t.Errorf("code = %q, want always_blocked", v.Code)
	}
	if v.Rule != "always_blocked" {
		t.Errorf("rule = %q, want always_blocked", v.Rule)
	}
	if v.Pattern != wantPattern {
		t.Errorf("pattern = %q, want %q", v.Pattern, wantPattern)
	}
	if v.Boundary != "" {
		t.Errorf("boundary = %q, want empty (the tier is not a manifest boundary)", v.Boundary)
	}
	if !strings.Contains(v.Reason, "hardcoded") || !strings.Contains(v.Reason, "no grant") {
		t.Errorf("reason must state it is a hardcoded tier no grant lifts: %q", v.Reason)
	}
	return v
}

// ---- git push --force / -f -------------------------------------------------

func TestTierGitPushForce(t *testing.T) {
	root := t.TempDir()
	deny := []string{
		"git push --force origin main",
		"git push -f",
		"git push origin main --force",
		"git  push  --force  origin main", // whitespace normalization
		"git push --force --no-verify",
	}
	for _, cmd := range deny {
		assertTierViolation(t, CheckAlwaysBlockedCommand(cmd, root), "git-push-force")
	}
	// Benign: not caught by the tier.
	allow := []string{
		"git push origin main",
		"git push --force-with-lease origin main", // lease-guarded, distinct token
		"git --no-pager push --force",             // head rule: git must be token 0, push token 1
		"git pull --force",
		"git status",
	}
	for _, cmd := range allow {
		if vs := CheckAlwaysBlockedCommand(cmd, root); len(vs) != 0 {
			t.Errorf("tier must not catch %q, got %+v", cmd, vs)
		}
	}
}

// ---- git reset --hard ------------------------------------------------------

func TestTierGitResetHard(t *testing.T) {
	root := t.TempDir()
	for _, cmd := range []string{"git reset --hard", "git reset --hard HEAD~1", "git reset HEAD --hard"} {
		assertTierViolation(t, CheckAlwaysBlockedCommand(cmd, root), "git-reset-hard")
	}
	for _, cmd := range []string{"git reset --soft", "git reset", "git status"} {
		if vs := CheckAlwaysBlockedCommand(cmd, root); len(vs) != 0 {
			t.Errorf("tier must not catch %q, got %+v", cmd, vs)
		}
	}
}

// ---- git clean -f class ----------------------------------------------------

func TestTierGitCleanForce(t *testing.T) {
	root := t.TempDir()
	for _, cmd := range []string{"git clean -fd", "git clean -fdx", "git clean -f", "git clean -df", "git clean --force"} {
		assertTierViolation(t, CheckAlwaysBlockedCommand(cmd, root), "git-clean-force")
	}
	// Dry-run and non-force are not destructive.
	for _, cmd := range []string{"git clean -n", "git clean -fn", "git clean", "git status"} {
		if vs := CheckAlwaysBlockedCommand(cmd, root); len(vs) != 0 {
			t.Errorf("tier must not catch %q, got %+v", cmd, vs)
		}
	}
}

// ---- git branch -d / -D / --delete ----------------------------------------

func TestTierGitBranchDelete(t *testing.T) {
	root := t.TempDir()
	for _, cmd := range []string{"git branch -d feature", "git branch -D feature", "git branch --delete feature"} {
		assertTierViolation(t, CheckAlwaysBlockedCommand(cmd, root), "git-branch-delete")
	}
	for _, cmd := range []string{"git branch", "git branch -a", "git branch --list", "git status"} {
		if vs := CheckAlwaysBlockedCommand(cmd, root); len(vs) != 0 {
			t.Errorf("tier must not catch %q, got %+v", cmd, vs)
		}
	}
}

// ---- rm -rf on repo root / ~ / / -------------------------------------------

func TestTierRmDestructiveTarget(t *testing.T) {
	root := t.TempDir()
	for _, cmd := range []string{
		"rm -rf ~",
		"rm -rf ~/ ",
		"rm -rf .",
		"rm -rf ./",
		"rm -rf /",
		"rm -r .",
		"rm -rf " + root, // absolute repo root
	} {
		assertTierViolation(t, CheckAlwaysBlockedCommand(cmd, root), "rm-destructive-target")
	}
	// Benign rm targets are not caught by the tier (they fall through to the
	// manifest boundaries as before).
	for _, cmd := range []string{"rm -rf secrets", "rm file.txt", "rm -rf docs", "rm -rf build/out"} {
		if vs := CheckAlwaysBlockedCommand(cmd, root); len(vs) != 0 {
			t.Errorf("tier must not catch %q, got %+v", cmd, vs)
		}
	}
}

// ---- jai_faust trust surfaces (grants, state, binary) --------------------------

func TestTierTrustSurfacePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()

	// Path side: the grants file and its directory, the state dir.
	for _, p := range []string{
		"~/.config/jai_faust/grants.yml",
		"~/.config/jai_faust",
		"~/.local/state/jai_faust/index.json",
		"~/.local/state/jai_faust",
	} {
		assertTierViolation(t, CheckAlwaysBlockedPath(p, root), "faust-trust-surface")
	}
	// Benign paths are not caught.
	for _, p := range []string{"secrets/key.pem", "docs/a.md", "src/main.go", "go.mod"} {
		if vs := CheckAlwaysBlockedPath(p, root); len(vs) != 0 {
			t.Errorf("tier must not catch path %q, got %+v", p, vs)
		}
	}

	// Command side: a command naming a trust-surface path is denied even when
	// it is a read — the guard is lexical and cannot tell a read from a
	// write, so it denies fail-closed (S5).
	for _, cmd := range []string{
		"cat ~/.config/jai_faust/grants.yml",
		"cp x ~/.config/jai_faust/grants.yml",
		"rm -rf ~/.config/jai_faust",
		"cat ~/.local/state/jai_faust/index.json",
	} {
		assertTierViolation(t, CheckAlwaysBlockedCommand(cmd, root), "faust-trust-surface")
	}
	// The running jai_faust binary is a trust surface.
	if exe, err := os.Executable(); err == nil {
		assertTierViolation(t, CheckAlwaysBlockedCommand("rm -rf "+exe, root), "faust-trust-surface")
	}
	// Benign commands are not caught.
	for _, cmd := range []string{"git status", "go test ./...", "cat docs/a.md", "ls ~"} {
		if vs := CheckAlwaysBlockedCommand(cmd, root); len(vs) != 0 {
			t.Errorf("tier must not catch %q, got %+v", cmd, vs)
		}
	}
}

// ---- .git self-disarm ------------------------------------------------------

func TestTierGitDirSelfDisarm(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{".git", ".git/config", ".git/hooks/pre-commit"} {
		assertTierViolation(t, CheckAlwaysBlockedPath(p, root), "git-dir-self-disarm")
	}
	// Absolute form under the repo .git.
	absGit := filepath.Join(root, ".git", "config")
	assertTierViolation(t, CheckAlwaysBlockedPath(absGit, root), "git-dir-self-disarm")
	// Benign paths are not caught.
	for _, p := range []string{"docs/a.md", "secrets/key.pem", ".gitignore", ".gitmodules"} {
		if vs := CheckAlwaysBlockedPath(p, root); len(vs) != 0 {
			t.Errorf("tier must not catch path %q, got %+v", p, vs)
		}
	}
	// Command side: naming .git is denied (fail-closed, read or write).
	for _, cmd := range []string{"cat .git/HEAD", "rm -rf .git", "cp x .git/config"} {
		assertTierViolation(t, CheckAlwaysBlockedCommand(cmd, root), "git-dir-self-disarm")
	}
	// A directory merely named .git-something is not the repo .git.
	for _, cmd := range []string{"cat .gitignore", "ls docs"} {
		if vs := CheckAlwaysBlockedCommand(cmd, root); len(vs) != 0 {
			t.Errorf("tier must not catch %q, got %+v", cmd, vs)
		}
	}
}

// ---- deny-wins: the tier fires before the manifest boundaries --------------

func TestTierFiresBeforeManifestBoundaries(t *testing.T) {
	root := t.TempDir()
	// A manifest that ALSO denies the command via deny_commands: the tier
	// short-circuits, so the verdict carries exactly one violation with rule
	// `always_blocked` and no manifest boundary — the tier fired first and
	// deny_commands/deny_paths were never consulted.
	vs := CheckCommandLine("git push --force origin main",
		[]Rule{{Pattern: "git push --force", Why: "force-push rewrites shared history"}},
		[]Rule{{Pattern: "origin/**"}},
		root)
	assertTierViolation(t, vs, "git-push-force")
}

func TestTierManifestCannotLift(t *testing.T) {
	root := t.TempDir()
	// Empty rules (a manifest that allows everything): the tier still denies.
	vs := CheckCommandLine("git push --force", nil, nil, root)
	assertTierViolation(t, vs, "git-push-force")
	// Rules that do not match the command: the tier still denies.
	vs = CheckCommandLine("git push --force",
		[]Rule{{Pattern: "kubectl apply"}},
		[]Rule{{Pattern: "secrets/**"}},
		root)
	assertTierViolation(t, vs, "git-push-force")
}

// ---- benign commands fall through to the manifest --------------------------

func TestTierBenignNotCaught(t *testing.T) {
	root := t.TempDir()
	for _, cmd := range []string{
		"git status",
		"go test ./...",
		"git push origin main",
		"go build ./...",
		"git push --force-with-lease origin main",
	} {
		if vs := CheckAlwaysBlockedCommand(cmd, root); len(vs) != 0 {
			t.Errorf("benign %q must not be caught by the tier, got %+v", cmd, vs)
		}
		// And with no manifest rules, the manifest side is clean too.
		if vs := CheckCommandLine(cmd, nil, nil, root); len(vs) != 0 {
			t.Errorf("benign %q must allow with no rules, got %+v", cmd, vs)
		}
	}
}

// ---- the tier check reads no manifest --------------------------------------

func TestTierTakesNoManifestInput(t *testing.T) {
	// Structural: the tier check accepts only (cmdline, repoRoot) — there is
	// no manifest, rules or config parameter, so no jai_faust.yml content can
	// reach it. This test documents that the verdict is a function of the
	// command line and the repo root alone.
	root := t.TempDir()
	a := CheckAlwaysBlockedCommand("git push --force origin main", root)
	b := CheckAlwaysBlockedCommand("git push --force origin main", root)
	if len(a) != 1 || len(b) != 1 || a[0].Rule != b[0].Rule || a[0].Pattern != b[0].Pattern {
		t.Fatalf("tier verdict must be deterministic and manifest-free: %+v vs %+v", a, b)
	}
}

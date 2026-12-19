package atomicfs

// Failure-injection tests for the atomic writer (SPEC invariant 3 / §4.5,
// T29/S9): a failed write leaves the original byte-identical and leaves no
// temp litter behind. Every injection is a real failure (validation error,
// rename onto a directory, unwritable directory) — no production hooks.

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func entries(t *testing.T, dir string) []string {
	t.Helper()
	fis, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, fi := range fis {
		names = append(names, fi.Name())
	}
	sort.Strings(names)
	return names
}

func TestWriteSuccess(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "jai_faust.yml")
	if err := Write(target, []byte("version: 1\n"), 0o644, nil); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "version: 1\n" {
		t.Fatalf("content = %q", got)
	}
	fi, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %v, want 0644", fi.Mode().Perm())
	}
	// No lock file, no temp litter after a successful write.
	if names := entries(t, dir); len(names) != 1 || names[0] != "jai_faust.yml" {
		t.Fatalf("dir entries = %v, want [jai_faust.yml]", names)
	}
}

func TestWriteOverwrite(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "jai_faust.yml")
	if err := os.WriteFile(target, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(target, []byte("new\n"), 0o644, nil); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "new\n" {
		t.Fatalf("content = %q, want new\\n", got)
	}
}

// TestWriteValidateStepFailureInjection makes the validate step fail (the
// staged content re-read by the callback is rejected). The original must stay
// byte-identical and no temp file may be left behind.
func TestWriteValidateStepFailureInjection(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "jai_faust.yml")
	original := "version: 1\nname: original\n"
	if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	var staged string
	err := Write(target, []byte("replacement\n"), 0o644, func(path string) error {
		b, rerr := os.ReadFile(path) // re-read proof: the callback sees the staged temp file
		if rerr != nil {
			return rerr
		}
		staged = string(b)
		if filepath.Dir(path) != dir {
			return errors.New("temp file not staged in the target directory")
		}
		if !strings.HasPrefix(filepath.Base(path), ".jai_faust.yml.tmp") {
			return errors.New("temp file not named after the target")
		}
		return errors.New("injected validation failure")
	})
	if err == nil || !strings.Contains(err.Error(), "injected validation failure") {
		t.Fatalf("Write err = %v, want the injected failure", err)
	}
	if staged != "replacement\n" {
		t.Fatalf("validate step saw %q, want the staged replacement bytes", staged)
	}
	got, _ := os.ReadFile(target)
	if string(got) != original {
		t.Fatalf("original changed: %q, want %q", got, original)
	}
	if names := entries(t, dir); len(names) != 1 || names[0] != "jai_faust.yml" {
		t.Fatalf("litter left behind: %v", names)
	}
}

// TestWriteRenameStepFailureInjection makes the rename step fail by pointing
// the target at a directory: rename over a directory errors, the temp file
// must be cleaned up and the directory tree untouched.
func TestWriteRenameStepFailureInjection(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "jai_faust.yml")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "inner.txt"), []byte("keep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Write(target, []byte("replacement\n"), 0o644, nil)
	if err == nil {
		t.Fatal("Write over a directory must fail")
	}
	fi, statErr := os.Stat(target)
	if statErr != nil || !fi.IsDir() {
		t.Fatalf("target dir replaced or gone: %v", statErr)
	}
	inner, _ := os.ReadFile(filepath.Join(target, "inner.txt"))
	if string(inner) != "keep me\n" {
		t.Fatalf("inner content changed: %q", inner)
	}
	if names := entries(t, dir); len(names) != 1 || names[0] != "jai_faust.yml" {
		t.Fatalf("litter left behind: %v", names)
	}
}

// TestWriteUnwritableDirInjection fails the writer before any temp file is
// created (lock file cannot be created): nothing is written, nothing litters.
func TestWriteUnwritableDirInjection(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(repo, "jai_faust.yml")
	original := "version: 1\nname: original\n"
	if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(repo, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(repo, 0o700)
	err := Write(target, []byte("replacement\n"), 0o644, nil)
	if err == nil {
		t.Fatal("Write into an unwritable directory must fail")
	}
	got, _ := os.ReadFile(target)
	if string(got) != original {
		t.Fatalf("original changed: %q", got)
	}
	if names := entries(t, repo); len(names) != 1 || names[0] != "jai_faust.yml" {
		t.Fatalf("litter left behind: %v", names)
	}
}

// TestWriteValidateReceivesStagedBytes proves the validate step runs on the
// staged temp file's re-read content, never on the live target (invariant 3:
// never validate a copy of the original after mutating it).
func TestWriteValidateReceivesStagedBytes(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "jai_faust.yml")
	if err := os.WriteFile(target, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var validated string
	err := Write(target, []byte("staged\n"), 0o644, func(path string) error {
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		validated = string(b)
		return nil
	})
	if err != nil {
		t.Fatalf("Write: %v", err)
	}
	if validated != "staged\n" {
		t.Fatalf("validated %q, want the staged bytes %q", validated, "staged\n")
	}
	got, _ := os.ReadFile(target)
	if string(got) != "staged\n" {
		t.Fatalf("target = %q", got)
	}
}

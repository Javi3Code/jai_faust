// Package atomicfs writes files atomically per SPEC invariant 3 (§4.5):
// temp file in the target directory -> fsync -> re-read and validate ->
// rename over the target. The live file is never written in place and never
// opened for writing. Writers serialize on an advisory lock per target path,
// so concurrent jai_faust writes queue instead of losing data.
//
// It imports no other internal package, so the data layer stays testable
// without a filesystem graph (SPEC §6.1).
package atomicfs

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// ValidateFunc re-checks the staged temp file before the rename. It receives
// the temp file's path so the caller re-reads what was actually written
// (invariant 3 validates the staged bytes, never the live original).
type ValidateFunc func(path string) error

// Write atomically replaces target with data: the bytes go to a temp file in
// target's directory, are fsynced, re-read through validate, and only then
// renamed over the target. If any step fails, the original target is left
// byte-identical and the temp file is removed. Writers hold an advisory lock
// on a per-target lock file for the duration.
func Write(target string, data []byte, mode os.FileMode, validate ValidateFunc) error {
	dir := filepath.Dir(target)
	base := filepath.Base(target)

	unlock, err := lock(dir, base)
	if err != nil {
		return err
	}
	defer unlock()

	tmp, err := os.CreateTemp(dir, "."+base+".tmp*")
	if err != nil {
		return fmt.Errorf("cannot create temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("cannot write temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("cannot fsync %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cannot close %s: %w", tmpPath, err)
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return fmt.Errorf("cannot set mode on %s: %w", tmpPath, err)
	}
	if validate != nil {
		if err := validate(tmpPath); err != nil {
			return fmt.Errorf("validation of staged %s failed: %w", base, err)
		}
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("cannot rename %s over %s: %w", tmpPath, target, err)
	}
	committed = true
	syncDir(dir) // best effort: make the rename itself durable
	return nil
}

// lock takes an exclusive advisory flock on <dir>/.<base>.lock and returns
// the unlock function. The lock file is removed on unlock; a crashed writer
// may leave it behind (the lock itself is released by the kernel when the
// process dies, so the file is inert). Concurrent lockers are serialized by
// the blocking flock.
func lock(dir, base string) (func(), error) {
	lockPath := filepath.Join(dir, "."+base+".lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("cannot create lock file %s: %w", lockPath, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, fmt.Errorf("cannot lock %s: %w", lockPath, err)
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
		os.Remove(lockPath)
	}, nil
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

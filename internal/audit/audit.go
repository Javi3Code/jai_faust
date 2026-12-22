// Package audit implements the append-only JSONL audit log (U3 of
// odd/tasks/faust-backlog-sweep.md, S2): one event per guard pre-tool
// decision, written only inside the machine state dir.
//
// The contract (SPEC §8.7):
//
//   - Location: <state dir>/audit.jsonl — the same machine state dir that
//     carries index.json (~/.local/state/jai_faust/, $FAUST_STATE_DIR
//     override). Writes stay inside the manifest/lockfile/state/grants
//     surfaces: never the repo tree, never home config.
//   - Append-only JSONL: one event per line, valid JSON, stable field order
//     (the Event struct field order below IS the wire order).
//   - No secrets in clear: guard command lines can carry secrets, so the
//     command line itself is never logged. The event carries the sha256
//     fingerprint of the exact command line (Fingerprint) plus the
//     jai_faust-generated verdict fields (decision, rule, reason, error
//     code, exit code, timestamp, stage) — text this tool generated, safe
//     to log.
//   - Rotation is deterministic and on-write (invariant 11: no daemon, no
//     watcher, no resident process): before an append, if the live file is
//     at or over MaxBytes (1 MiB), it is renamed to audit-1.jsonl, the
//     previous generations shift up one, and the oldest generation
//     (audit-<Keep>.jsonl, Keep = 5) is dropped. Rotation is idempotent:
//     after a rotation the live file is gone, so a second run at the same
//     size does not rotate again.
//   - Fail-open with warning: Append returns the write error to the caller;
//     the caller (internal/cli) warns on stderr and keeps the verdict. The
//     audit log is observability, never a gate — a failed audit write never
//     changes a guard verdict or its exit code (invariant 2: no new exit
//     codes).
package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const (
	// MaxBytes is the rotation threshold: when the live audit file is at or
	// over 1 MiB, the next append rotates it first.
	MaxBytes = 1 << 20 // 1 MiB

	// Keep is the number of rotated generations kept: audit-1.jsonl …
	// audit-5.jsonl. The oldest is dropped on each rotation.
	Keep = 5

	// FileName is the live audit log inside the machine state dir.
	FileName = "audit.jsonl"
)

// Event is one audited decision. The field order below is the wire order:
// encoding/json marshals struct fields in declaration order, so every line
// of the log carries the same stable key sequence.
//
// CmdSHA256 is the sha256 fingerprint of the exact command line (hex); the
// command line itself is never stored — no secrets in clear. Rules and
// Reasons are the jai_faust-generated violation texts (rule ids and reason
// strings), always arrays, never null. ErrorCode is "" on allow,
// guard_violations on a boundary deny, guard_unreadable_input on a
// fail-closed refusal.
type Event struct {
	Timestamp string   `json:"ts"`
	Stage     string   `json:"stage"`
	Decision  string   `json:"decision"`
	CmdSHA256 string   `json:"cmd_sha256"`
	Rules     []string `json:"rules"`
	Reasons   []string `json:"reasons"`
	ErrorCode string   `json:"error_code"`
	ExitCode  int      `json:"exit_code"`
}

// Fingerprint returns the hex sha256 of the exact command line bytes. It is
// the secrets policy of the audit log: the log records WHAT was judged by
// its fingerprint, never the command text itself.
func Fingerprint(cmdline string) string {
	sum := sha256.Sum256([]byte(cmdline))
	return hex.EncodeToString(sum[:])
}

// Appender appends events to the audit log in a machine state dir. The zero
// value is not usable; build one with New. MaxBytes and Keep default to the
// documented constants and may be overridden in tests.
type Appender struct {
	Dir      string
	MaxBytes int64
	Keep     int
}

// New returns an Appender writing to <dir>/audit.jsonl with the documented
// rotation numbers (1 MiB per generation, 5 generations kept).
func New(dir string) *Appender {
	return &Appender{Dir: dir, MaxBytes: MaxBytes, Keep: Keep}
}

// Append writes one event as one JSON line, rotating first when the live
// file is at or over the size threshold. It returns the write error (never
// panics): the caller treats it as observability failure — warn on stderr,
// keep the verdict.
func (a *Appender) Append(ev Event) error {
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		return err
	}
	if err := a.rotateIfNeeded(); err != nil {
		return err
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(a.path(FileName), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Append writes one event to the audit log in dir with the documented
// rotation numbers. Convenience for callers that do not need a reusable
// Appender.
func Append(dir string, ev Event) error {
	return New(dir).Append(ev)
}

func (a *Appender) path(name string) string {
	return filepath.Join(a.Dir, name)
}

// rotateIfNeeded rotates the live file when it is at or over the size
// threshold. A missing live file is the normal fresh-start case, not an
// error. After a rotation the live file is gone, so a second run at the same
// size finds a small (or absent) file and does not rotate again — rotation
// is idempotent.
func (a *Appender) rotateIfNeeded() error {
	info, err := os.Stat(a.path(FileName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Size() < a.MaxBytes {
		return nil
	}
	return a.rotate()
}

// rotate shifts the generations: the oldest (audit-<Keep>.jsonl) is dropped,
// audit-<i>.jsonl becomes audit-<i+1>.jsonl for i = Keep-1 … 1, and the live
// file becomes audit-1.jsonl. Renames overwrite their target on POSIX, so no
// pre-removal is needed except for the dropped oldest generation.
func (a *Appender) rotate() error {
	oldest := a.path(fmt.Sprintf("audit-%d.jsonl", a.Keep))
	if err := os.Remove(oldest); err != nil && !os.IsNotExist(err) {
		return err
	}
	for i := a.Keep - 1; i >= 1; i-- {
		src := a.path(fmt.Sprintf("audit-%d.jsonl", i))
		dst := a.path(fmt.Sprintf("audit-%d.jsonl", i+1))
		if err := os.Rename(src, dst); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.Rename(a.path(FileName), a.path("audit-1.jsonl"))
}
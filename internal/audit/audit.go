// Package audit implements the append-only JSONL audit log (U3 of
// odd/tasks/faust-backlog-sweep.md, S2): one event per guard pre-tool
// decision, written only inside the machine state dir. U6 (human decision
// 2026-12-22, "Extender el audit log") extends the SAME stream with
// execution events: the automatic run-receipt of every grant-gated
// execution command (launch, memory put|get|list, acp connect) is one
// event in this log — not a new file, not a new faust-receipt.json.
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
//     codes). The configurable audit.policy member (audit priority 3) can
//     flip this per manifest: fail_closed aborts the operation on a failed
//     audit write and exits 4 (external_failure).
//   - Hash chain (audit priority 3, additive): every event carries, as a
//     TAIL field (prev_sha256, omitempty), the sha256 of the previous
//     event's serialized form — the exact JSON line bytes as written, without
//     the trailing newline — so an external reader can detect tampering
//     (VerifyChain). The chain is strictly additive: events without the
//     field (logs written before the chain existed) remain valid, the first
//     event of a fresh log carries no prev, and the chain continues across
//     rotations (the prev is taken from the last line of the live file
//     BEFORE the rotation).
package audit

import (
	"bytes"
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
//
// PrevSHA256 is the additive hash-chain tail field (audit priority 3): the
// sha256 of the serialized form of the previous event (the exact JSON line
// bytes as written, without the trailing newline), or "" — omitted on the
// wire — for the chain head (no predecessor) and for events written before
// the chain existed. It is the last field on the wire except the additive
// would_deny tail: the wire order of every pre-existing field is unchanged.
//
// WouldDeny is the additive observe-mode annotation (faust-open-loops T3/S3):
// true when guard.mode is observe and the computed verdict was a
// manifest-boundary deny that enforcement did not serve (the guard exit
// stayed 0). It is omitted (omitempty) on every other event — allow verdicts,
// enforce-mode verdicts, tier denies and fail-closed refusals — so the wire
// bytes of every pre-existing event shape are unchanged. It is the LAST field
// on the wire.
type Event struct {
	Timestamp  string   `json:"ts"`
	Stage      string   `json:"stage"`
	Decision   string   `json:"decision"`
	CmdSHA256  string   `json:"cmd_sha256"`
	Rules      []string `json:"rules"`
	Reasons    []string `json:"reasons"`
	ErrorCode  string   `json:"error_code"`
	ExitCode   int      `json:"exit_code"`
	PrevSHA256 string   `json:"prev_sha256,omitempty"`
	WouldDeny  bool     `json:"would_deny,omitempty"`
}

// Fingerprint returns the hex sha256 of the exact command line bytes. It is
// the secrets policy of the audit log: the log records WHAT was judged by
// its fingerprint, never the command text itself.
func Fingerprint(cmdline string) string {
	sum := sha256.Sum256([]byte(cmdline))
	return hex.EncodeToString(sum[:])
}

// ExecutionEvent is one audited execution-command decision (U6, SPEC §8.7):
// the automatic run-receipt of a grant-gated execution invocation
// (launch, memory put|get|list, acp connect), appended AFTER the verdict is
// decided so the recorded verdict is the real one — including exit-5
// refusals. The field order below is the wire order.
//
// Privacy (the U3 secrets policy, extended): NEVER store raw values, raw
// request bodies or memory contents — the event carries the capability id
// and the sha256 fingerprint of the canonical capability document (the same
// suite.Fingerprint the gate uses), plus the jai_faust-generated verdict
// fields. Verdict is "not_granted" or "grant_expired" on an exit-5 refusal,
// otherwise the exit code the command served as a decimal string. GrantState
// is "granted", "expired" or "none" when the grant gate ran, and omitted
// (omitempty) when it did not (a grants-mode refusal, where no state was
// decided). Fingerprint is likewise omitempty: the launch fail-safe path
// (resolveAgentCapability failure) resolves no capability document, so that
// event omits the field instead of writing an empty string; every other
// event carries its fingerprint.
//
// PrevSHA256 is the additive hash-chain tail field (audit priority 3), the
// same as on Event: the sha256 of the serialized form of the previous event
// in the SAME stream (the two kinds share the file and the chain), or "" —
// omitted on the wire — for the chain head. It is the last field on the wire
// except the additive containment tail.
//
// Containment is the additive descendant-containment tail
// (faust-deferred-batch T4/S4): the stdio `acp connect` execution event
// carries the descendant-containment outcome of the reap as this object; every
// other event — the HTTP transport, launch, memory, the exit-5 refusals —
// omits it (omitempty), so the wire bytes of every pre-existing event shape
// are unchanged. It is the LAST field on the wire, after PrevSHA256; chain
// verification is order-independent (it reads prev_sha256 per line), so a tail
// field is safe.
type ExecutionEvent struct {
	Kind        string       `json:"kind"`
	Timestamp   string       `json:"ts"`
	Command     string       `json:"command"`
	Capability  string       `json:"capability"`
	Fingerprint string       `json:"fingerprint,omitempty"`
	Verdict     string       `json:"verdict"`
	GrantState  string       `json:"grant_state,omitempty"`
	PrevSHA256  string       `json:"prev_sha256,omitempty"`
	Containment *Containment `json:"containment,omitempty"`
}

// Containment is the descendant-containment outcome recorded on a stdio acp
// connect execution event (faust-deferred-batch T4/S4). The field names and
// JSON wire names match acp.ContainmentOutcome exactly (supported,
// descendants, survivors, verified, note), so the audit tail and the acp
// connect data face can never drift; internal/cli converts one to the other
// at the single wiring site. The type lives here — not an import of
// internal/acp — so the audit log package stays a leaf with no transport
// dependency.
type Containment struct {
	// Supported is false on non-unix platforms: no descendant containment
	// runs there — the documented limitation, never a silent no-op claim.
	Supported bool `json:"supported"`
	// Descendants are the pids the snapshot BFS found as descendants of the
	// connector child (sorted).
	Descendants []int `json:"descendants,omitempty"`
	// Survivors are the descendant pids still present in the verification
	// re-snapshot after the terminate sequence (empty when containment was
	// clean).
	Survivors []int `json:"survivors,omitempty"`
	// Verified is true when the verification re-snapshot confirmed that no
	// descendant of the original child survives (trivially true when the
	// descendant set was empty).
	Verified bool `json:"verified"`
	// Note carries a non-fatal caveat: a snapshot failure, or the non-unix
	// limitation. Never a verdict on the exchange itself.
	Note string `json:"note,omitempty"`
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
// panics): the caller treats it as observability failure under fail_open —
// warn on stderr, keep the verdict — and under fail_closed as an aborted
// operation (exit 4, external_failure). The chain link (prev_sha256) is
// taken from the last line of the live file BEFORE the rotation, so the
// chain continues across generations.
func (a *Appender) Append(ev Event) error {
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		return err
	}
	prev, err := a.prevDigest()
	if err != nil {
		return err
	}
	ev.PrevSHA256 = prev
	return a.appendLine(ev)
}

// AppendExecution writes one execution event (U6) as one JSON line to the
// SAME file with the SAME rotation as the pre-tool events: the two kinds are
// distinguished by the kind field (execution events carry it; pre-tool
// events carry stage). Fail-open semantics are identical: the caller warns
// on stderr and keeps the verdict (fail_open) or aborts with exit 4
// (fail_closed). The chain is shared across the two kinds: the execution
// event links to the last event of the same stream, whatever its kind.
func (a *Appender) AppendExecution(ev ExecutionEvent) error {
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		return err
	}
	prev, err := a.prevDigest()
	if err != nil {
		return err
	}
	ev.PrevSHA256 = prev
	return a.appendLine(ev)
}

// appendLine is the shared write path: mkdir, rotate-if-needed, marshal one
// event as one JSON line, append. Both event kinds go through it, so the
// rotation and the file layout are shared by construction.
func (a *Appender) appendLine(ev any) error {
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

// AppendExecution writes one execution event to the audit log in dir with
// the documented rotation numbers.
func AppendExecution(dir string, ev ExecutionEvent) error {
	return New(dir).AppendExecution(ev)
}

func (a *Appender) path(name string) string {
	return filepath.Join(a.Dir, name)
}

// ---- the additive hash chain (audit priority 3) -------------------------------

// ChainDigest returns the hex sha256 of one event's serialized form: the
// exact JSON line bytes as written, without the trailing newline. External
// readers recompute it per line to verify the chain (VerifyChain); the
// writer stores it as the prev_sha256 tail field of the NEXT event.
func ChainDigest(line []byte) string {
	sum := sha256.Sum256(line)
	return hex.EncodeToString(sum[:])
}

// ChainResult is the structured outcome of a chain verification — the
// result the `audit show` read surface serves (faust-audit-followups S2):
// Valid reports whether every link holds; Verified is the number of events
// whose link held (all events when the chain holds, the events before the
// first broken link otherwise); BrokenAt is the 1-based event number of the
// first broken link — the same vocabulary the VerifyChain error names — or
// nil when the chain holds (JSON: null).
type ChainResult struct {
	Valid    bool `json:"valid"`
	Verified int  `json:"verified"`
	BrokenAt *int `json:"broken_at"`
}

// VerifyChainResult walks the same chain VerifyChain checks and returns the
// structured outcome alongside the error: the two surfaces are one walk, so
// they never disagree, and VerifyChain keeps its exact messages. The error
// is VerifyChain's surface over the result; callers that serve the facts as
// data (the audit read) use the ChainResult and ignore it.
func VerifyChainResult(lines []string) (ChainResult, error) {
	for i, line := range lines {
		if i == 0 {
			continue // the chain head: nothing before it in the run
		}
		var doc struct {
			PrevSHA256 string `json:"prev_sha256"`
		}
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			at := i + 1
			return ChainResult{Valid: false, Verified: i, BrokenAt: &at},
				fmt.Errorf("audit chain: event %d is not valid JSON: %w", i+1, err)
		}
		if doc.PrevSHA256 == "" {
			continue // an event without the field (pre-chain log): no constraint
		}
		if want := ChainDigest([]byte(lines[i-1])); doc.PrevSHA256 != want {
			at := i + 1
			return ChainResult{Valid: false, Verified: i, BrokenAt: &at},
				fmt.Errorf("audit chain broken at event %d: prev_sha256 %s does not match the digest of the previous event (%s) — the log was tampered with, truncated or reordered", i+1, doc.PrevSHA256, want)
		}
	}
	return ChainResult{Valid: true, Verified: len(lines)}, nil
}

// VerifyChain checks the hash chain of an audit log: every event carrying a
// prev_sha256 must match the digest of the event line immediately before it
// (the serialized form: the exact JSON line bytes without the trailing
// newline). Events without the field — logs written before the chain
// existed — carry no constraint; the chain starts at the first event that
// carries the field. The first line of the run is the chain head: a prev it
// carries points outside the run (an earlier generation that may have been
// rotated away) and cannot be checked here — verify the full sequence
// (audit-<Keep> … audit-1, then the live file) to check every link. It
// returns nil when the chain holds, or an error naming the first broken
// link (1-based event number): a tampered, removed or reordered event.
func VerifyChain(lines []string) error {
	_, err := VerifyChainResult(lines)
	return err
}

// prevDigestChunkSize is the size of the trailing chunk prevDigest reads to
// find the chain link: the last line of the log lives at the end of the
// file, so reading the whole file (up to MaxBytes, 1 MiB) on every append
// made a guard batch of L lines over an N-event log O(N·L). The trailing
// read bounds each append's read cost; when the last line does not fit in
// the chunk, prevDigest falls back to the full read (correctness over
// speed on that edge).
const prevDigestChunkSize = 64 << 10 // 64 KiB

// prevDigest returns the chain link of the event about to be appended: the
// sha256 of the serialized form of the last event in the live file, or ""
// when the live file is absent or empty (a fresh log: the chain head carries
// no prev). It is read BEFORE the rotation, so the chain continues across
// generations: the first event of a new generation links to the last event
// of the previous one.
//
// The read is stateless — it opens the file and seeks to the end on every
// call, never caching chain state — so a second process appending between
// calls cannot make the digest stale. It reads only the trailing
// prevDigestChunkSize bytes; the semantics are byte-identical to the old
// whole-file read (last non-empty line, trailing newlines trimmed).
func (a *Appender) prevDigest() (string, error) {
	f, err := os.Open(a.path(FileName))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := info.Size()
	if size == 0 {
		return "", nil // empty file: the chain head carries no prev
	}
	chunkSize := int64(prevDigestChunkSize)
	if size < chunkSize {
		chunkSize = size
	}
	chunk := make([]byte, chunkSize)
	if _, err := f.ReadAt(chunk, size-chunkSize); err != nil {
		return "", err
	}
	// Same semantics as the old whole-file read: trim the trailing newline
	// run; the last line is what follows the last '\n' (or the whole
	// trimmed data when it carries no '\n').
	trimmed := bytes.TrimRight(chunk, "\n")
	if len(trimmed) == 0 {
		if size > chunkSize {
			// The trailing newline run is longer than the chunk: the last
			// non-empty line may sit before the chunk — fall back.
			return a.prevDigestFull()
		}
		return "", nil // the file is newline-only: no prev
	}
	if idx := bytes.LastIndexByte(trimmed, '\n'); idx >= 0 {
		return ChainDigest(trimmed[idx+1:]), nil
	}
	if size > chunkSize {
		// The last line is longer than the trailing chunk: the chunk
		// holds no '\n', so the last line starts before the chunk —
		// fall back to the full read (correctness over speed).
		return a.prevDigestFull()
	}
	return ChainDigest(trimmed), nil
}

// prevDigestFull is the whole-file fallback of prevDigest for the edge
// where the trailing chunk does not contain the whole last line (the last
// line, or the trailing newline run, is longer than the chunk). It is the
// original implementation: read the whole file, take the last non-empty
// line, digest it.
func (a *Appender) prevDigestFull() (string, error) {
	data, err := os.ReadFile(a.path(FileName))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	line := lastLine(data)
	if line == nil {
		return "", nil
	}
	return ChainDigest(line), nil
}

// lastLine returns the last non-empty line of data without its trailing
// newline, or nil when the data is empty or newline-only.
func lastLine(data []byte) []byte {
	trimmed := bytes.TrimRight(data, "\n")
	if len(trimmed) == 0 {
		return nil
	}
	if idx := bytes.LastIndexByte(trimmed, '\n'); idx >= 0 {
		return trimmed[idx+1:]
	}
	return trimmed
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

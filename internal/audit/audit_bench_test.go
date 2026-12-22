package audit

// Benchmarks for the audit hot paths named by docs/ai/SCALING.md §6:
// Appender.Append over a growing log (the trailing-chunk prevDigest read),
// the rotation machinery, the chain verification walks (VerifyChain /
// VerifyChainResult) and the audit-show decode path.
//
// Determinism contract: these benchmarks only report ns/op — no wall-clock
// assertions, no thresholds. Filesystem state lives in b.TempDir() (removed
// by the testing framework); nothing is ever written into the repo tree.
// The events are fixed synthetic documents (no clock, no randomness), so a
// run is reproducible up to the usual scheduler noise.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// benchEvent is one deterministic synthetic pre-tool event. Rules and
// Reasons are empty arrays (never null) to match the wire shape the package
// documents; the timestamp is fixed, so every line is byte-identical across
// runs.
func benchEvent(i int) Event {
	return Event{
		Timestamp: "2026-01-01T00:00:00Z",
		Stage:     "pre-tool",
		Decision:  "allow",
		CmdSHA256: Fingerprint(fmt.Sprintf("cmd-%d", i)),
		Rules:     []string{},
		Reasons:   []string{},
		ErrorCode: "",
		ExitCode:  0,
	}
}

// benchExecutionEvent is one deterministic synthetic execution event, mixed
// into the decode benchmark log so the union dispatch sees both kinds.
func benchExecutionEvent(i int) ExecutionEvent {
	return ExecutionEvent{
		Kind:        "execution",
		Timestamp:   "2026-01-01T00:00:00Z",
		Command:     "launch",
		Capability:  fmt.Sprintf("agents/bench-%d", i),
		Fingerprint: Fingerprint(fmt.Sprintf("cap-%d", i)),
		Verdict:     "0",
		GrantState:  "granted",
	}
}

// benchChainLines builds n valid chained lines: line 0 is the chain head
// (no prev), every later line carries the sha256 of the serialized form of
// the line before it — exactly what Append writes and VerifyChain checks.
func benchChainLines(n int) []string {
	lines := make([]string, 0, n)
	for i := 0; i < n; i++ {
		ev := benchEvent(i)
		if i > 0 {
			ev.PrevSHA256 = ChainDigest([]byte(lines[i-1]))
		}
		line, err := json.Marshal(ev)
		if err != nil {
			panic(err)
		}
		lines = append(lines, string(line))
	}
	return lines
}

// ---- Appender.Append: the trailing-chunk prevDigest path ----------------------

// BenchmarkAppenderAppend measures one Append over a growing log at several
// log sizes (SCALING.md §6.1: does the per-append cost grow with the log?).
// MaxBytes is overridden far above any test size so rotation never fires:
// the benchmark isolates the trailing-chunk prevDigest read (bounded at
// prevDigestChunkSize) plus the marshal+append write, and the sizes show
// whether the cost stays flat as the log grows. Each iteration appends one
// event, so the log grows by b.N lines over the run.
func BenchmarkAppenderAppend(b *testing.B) {
	for _, n := range []int{100, 10_000, 100_000} {
		b.Run(fmt.Sprintf("events=%d", n), func(b *testing.B) {
			dir := b.TempDir()
			// Seed the live file with n chained events in one write
			// (setup is not measured): the same bytes Append would produce —
			// each line carries the digest of the serialized line before it.
			var data []byte
			prev := ""
			for i := 0; i < n; i++ {
				ev := benchEvent(i)
				ev.PrevSHA256 = prev
				line, err := json.Marshal(ev)
				if err != nil {
					b.Fatal(err)
				}
				prev = ChainDigest(line)
				data = append(data, line...)
				data = append(data, '\n')
			}
			if err := os.WriteFile(filepath.Join(dir, FileName), data, 0o644); err != nil {
				b.Fatal(err)
			}
			// No rotation inside the measured run: the documented test
			// override of MaxBytes (Appender.MaxBytes "may be overridden in
			// tests").
			a := &Appender{Dir: dir, MaxBytes: int64(2) << 30, Keep: Keep}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := a.Append(benchEvent(n + i)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkAppenderAppendRotation exercises the rotation machinery: with
// MaxBytes = 1 every append that finds a non-empty live file is at or over
// the threshold, so rotateIfNeeded fires on every append after the first —
// the idempotent rotate (drop the oldest generation, shift Keep-1 renames,
// rename the live file) plus the append into the fresh file. This measures
// the amortized cost of the rotation path itself, NOT the 1 MiB fill: the
// generation files stay tiny, so the rename cost (which does not depend on
// file size) is what the number carries. SCALING.md §6.1 names "an audit
// append over a rotated log"; the size-scaling question is answered by
// BenchmarkAppenderAppend, this one answers "what does a rotating append
// cost".
func BenchmarkAppenderAppendRotation(b *testing.B) {
	dir := b.TempDir()
	a := &Appender{Dir: dir, MaxBytes: 1, Keep: Keep}
	// First append creates the live file (no rotation: absent file); every
	// later append finds a non-empty file at or over the threshold and
	// rotates.
	if err := a.Append(benchEvent(0)); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 1; i <= b.N; i++ {
		if err := a.Append(benchEvent(i)); err != nil {
			b.Fatal(err)
		}
	}
}

// ---- VerifyChain / VerifyChainResult over N events ---------------------------

// BenchmarkVerifyChain walks a valid chain of n events with VerifyChain (the
// error surface): one json.Unmarshal of the prev_sha256 field per line plus
// one sha256 of the previous line per line — the O(N) read path.
func BenchmarkVerifyChain(b *testing.B) {
	for _, n := range []int{100, 10_000, 100_000} {
		b.Run(fmt.Sprintf("events=%d", n), func(b *testing.B) {
			lines := benchChainLines(n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := VerifyChain(lines); err != nil {
					b.Fatalf("chain should hold: %v", err)
				}
			}
		})
	}
}

// BenchmarkVerifyChainResult walks the same chain with VerifyChainResult (the
// structured surface audit show serves): the one walk both surfaces share,
// measured with the ChainResult outcome retained.
func BenchmarkVerifyChainResult(b *testing.B) {
	for _, n := range []int{100, 10_000, 100_000} {
		b.Run(fmt.Sprintf("events=%d", n), func(b *testing.B) {
			lines := benchChainLines(n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				res, err := VerifyChainResult(lines)
				if err != nil || !res.Valid {
					b.Fatalf("chain should hold: valid=%v err=%v", res.Valid, err)
				}
			}
		})
	}
}

// ---- the audit-show decode path ------------------------------------------------

// benchAuditEventUnion mirrors the union internal/cli's decodeAuditEvents
// decodes each line into (audit_show.go): one decode of both event kinds'
// fields, dispatched on the kind field. decodeAuditEvents is unexported in
// internal/cli and this benchmark must not reach into that package, so this
// is the audit-package equivalent: the same single-decode-then-dispatch
// shape over the audit package's own event types.
type benchAuditEventUnion struct {
	// pre-tool event fields (audit.Event)
	Stage     string   `json:"stage"`
	Decision  string   `json:"decision"`
	CmdSHA256 string   `json:"cmd_sha256"`
	Rules     []string `json:"rules"`
	Reasons   []string `json:"reasons"`
	ErrorCode string   `json:"error_code"`
	ExitCode  int      `json:"exit_code"`
	// execution event fields (audit.ExecutionEvent)
	Kind        string `json:"kind"`
	Command     string `json:"command"`
	Capability  string `json:"capability"`
	Fingerprint string `json:"fingerprint"`
	Verdict     string `json:"verdict"`
	GrantState  string `json:"grant_state"`
	// fields shared by both kinds
	Timestamp  string `json:"ts"`
	PrevSHA256 string `json:"prev_sha256"`
}

func (u benchAuditEventUnion) event() any {
	if u.Kind == "execution" {
		return ExecutionEvent{
			Kind:        u.Kind,
			Timestamp:   u.Timestamp,
			Command:     u.Command,
			Capability:  u.Capability,
			Fingerprint: u.Fingerprint,
			Verdict:     u.Verdict,
			GrantState:  u.GrantState,
			PrevSHA256:  u.PrevSHA256,
		}
	}
	return Event{
		Timestamp:  u.Timestamp,
		Stage:      u.Stage,
		Decision:   u.Decision,
		CmdSHA256:  u.CmdSHA256,
		Rules:      u.Rules,
		Reasons:    u.Reasons,
		ErrorCode:  u.ErrorCode,
		ExitCode:   u.ExitCode,
		PrevSHA256: u.PrevSHA256,
	}
}

// BenchmarkDecodeAuditEvents measures the audit-show read path: decode each
// line of a mixed pre-tool/execution log ONCE into the union and dispatch on
// the kind field (the faust-scalability-pass T4 shape). The log is n lines,
// alternating the two kinds, chained so it is a realistic read of a real
// log.
func BenchmarkDecodeAuditEvents(b *testing.B) {
	for _, n := range []int{100, 10_000} {
		b.Run(fmt.Sprintf("lines=%d", n), func(b *testing.B) {
			lines := make([]string, 0, n)
			prev := ""
			for i := 0; i < n; i++ {
				var line []byte
				if i%2 == 0 {
					ev := benchEvent(i)
					ev.PrevSHA256 = prev
					line, _ = json.Marshal(ev)
				} else {
					ev := benchExecutionEvent(i)
					ev.PrevSHA256 = prev
					line, _ = json.Marshal(ev)
				}
				prev = ChainDigest(line)
				lines = append(lines, string(line))
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				events := make([]any, 0, len(lines))
				for _, line := range lines {
					var u benchAuditEventUnion
					if err := json.Unmarshal([]byte(line), &u); err != nil {
						b.Fatalf("union decode failed: %v", err)
					}
					events = append(events, u.event())
				}
				if len(events) != n {
					b.Fatalf("decoded %d events, want %d", len(events), n)
				}
			}
		})
	}
}

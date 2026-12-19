package baseline

// Execution (S22, requirement 9). Each declared check runs through `sh -c`
// with the declared cwd, env and timeout, and its output is captured into
// bounded buffers that never leave this package: a report carries only a
// digest, an exit code and a duration, never the command's output.
//
// Nothing here can turn a non-pass into a pass:
//   - a timeout kills the whole process group and is not_measured;
//   - a spawn error is not_measured;
//   - an exit code the parent cannot read is not_measured;
//   - only exit code 0 with a clean wait is passed.
//
// A run whose output exceeded the cap says so (S25.6): the digest covers only
// the bytes that were kept, so an equal digest over cut output proves nothing
// and classification refuses to call it "the same output".

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Check statuses. These are the per-run facts; the S18 classification
// vocabulary lives in classify.go and is built from pairs of these.
const (
	// StatusPassed is a measured run with exit code 0.
	StatusPassed = "passed"
	// StatusFailed is a measured run with a non-zero exit code.
	StatusFailed = "failed"
	// StatusNotMeasured is a run that was not executed, timed out, or could
	// not have its result read. It is never green.
	StatusNotMeasured = "not_measured"
)

// RunResult is one check's measurement.
type RunResult struct {
	// Status is passed, failed or not_measured.
	Status string
	// ExitCode is the child's exit code, or -1 when it was not measured.
	ExitCode int
	// OutputDigest is "sha256:<hex>" over the captured stdout and stderr, or
	// "" when nothing was captured. When Truncated is set the digest covers
	// only the bytes that were kept.
	OutputDigest string
	// DurationMS is the wall-clock duration of the run.
	DurationMS int64
	// Truncated reports that a captured stream exceeded the check's
	// max_output_bytes and was cut. Truncation is never silent (S25.6).
	Truncated bool
	// Detail explains a not_measured run (timeout, spawn error, escaping cwd).
	Detail string
}

// CheckRecord is the stored, timestamped-empty form of one measurement: what
// the state file keeps and what classification compares.
type CheckRecord struct {
	Name         string `json:"name"`
	Cmd          string `json:"cmd"`
	Status       string `json:"status"`
	ExitCode     int    `json:"exit_code"`
	OutputDigest string `json:"output_digest,omitempty"`
	DurationMS   int64  `json:"duration_ms"`
	// Truncated records that the captured output was cut at the cap, so an
	// equal digest against another run cannot prove the output is unchanged
	// (S25.6).
	Truncated bool   `json:"output_truncated,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// Measured reports whether the record came from a real execution.
func (r CheckRecord) Measured() bool {
	return r.Status == StatusPassed || r.Status == StatusFailed
}

// Run executes one check. It never panics and never returns a pass for
// anything it did not observe to exit 0.
func Run(c Check) RunResult {
	if c.CwdError != "" {
		return RunResult{Status: StatusNotMeasured, ExitCode: -1, Detail: c.CwdError}
	}
	if c.EnvError != "" {
		return RunResult{Status: StatusNotMeasured, ExitCode: -1, Detail: c.EnvError}
	}
	if strings.TrimSpace(c.Cmd) == "" {
		return RunResult{Status: StatusNotMeasured, ExitCode: -1, Detail: "the declaration has no command"}
	}
	if c.Cwd == "" {
		return RunResult{Status: StatusNotMeasured, ExitCode: -1, Detail: "the check has no resolved working directory"}
	}

	timeout := DefaultTimeoutS * time.Second
	if c.TimeoutS > 0 {
		timeout = time.Duration(c.TimeoutS) * time.Second
	}
	limit := DefaultMaxOutputBytes
	if c.MaxOutputBytes >= 1024 {
		limit = c.MaxOutputBytes
	}

	stdout := newLimitedBuffer(limit)
	stderr := newLimitedBuffer(limit)

	cmd := exec.Command("sh", "-c", c.Cmd)
	cmd.Dir = c.Cwd
	cmd.Env = childEnv(c.Env)
	// No stdin is ever supplied: attribution runs unattended, so a check that
	// wants input sees EOF instead of blocking against a human (S14: no
	// prompts, no TTY).
	cmd.Stdin = nil
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// Its own process group, so a timeout kills the check and everything it
	// started instead of leaking grandchildren.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return RunResult{Status: StatusNotMeasured, ExitCode: -1,
			Detail: "the check could not be started: " + err.Error()}
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		truncated := stdout.Truncated() || stderr.Truncated()
		return resultOf(err, stdout.Bytes(), stderr.Bytes(), truncated, time.Since(start))
	case <-time.After(timeout):
		// Kill the group; the leader may already be gone.
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		return RunResult{
			Status:     StatusNotMeasured,
			ExitCode:   -1,
			DurationMS: time.Since(start).Milliseconds(),
			Detail:     fmt.Sprintf("timeout after %s: the check did not finish", timeout),
		}
	}
}

// resultOf maps the child's exit status to a check status. Only a nil error is
// a pass; a signal death is a failure; anything else is not_measured because
// the result could not be read.
func resultOf(waitErr error, stdout, stderr []byte, truncated bool, elapsed time.Duration) RunResult {
	res := RunResult{
		DurationMS:   elapsed.Milliseconds(),
		OutputDigest: Digest(stdout, stderr),
		Truncated:    truncated,
	}
	if waitErr == nil {
		res.Status = StatusPassed
		res.ExitCode = 0
		return res
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		res.Status = StatusFailed
		res.ExitCode = exitErr.ExitCode()
		if res.ExitCode < 0 {
			// Killed by a signal: a failure, never a pass, and the exit code
			// is not readable as a number.
			res.ExitCode = -1
			res.Detail = "the check was terminated by a signal"
		}
		return res
	}
	return RunResult{
		Status:     StatusNotMeasured,
		ExitCode:   -1,
		DurationMS: elapsed.Milliseconds(),
		Truncated:  truncated,
		Detail:     "the check's result could not be read: " + waitErr.Error(),
	}
}

// Measure runs every check in the order it is given and returns the records to
// store. It captures nothing that a caller could print as a dump.
func Measure(checks []Check) []CheckRecord {
	records := make([]CheckRecord, 0, len(checks))
	for _, c := range checks {
		r := Run(c)
		records = append(records, CheckRecord{
			Name:         c.Name,
			Cmd:          c.Cmd,
			Status:       r.Status,
			ExitCode:     r.ExitCode,
			OutputDigest: r.OutputDigest,
			DurationMS:   r.DurationMS,
			Truncated:    r.Truncated,
			Detail:       r.Detail,
		})
	}
	return records
}

// Digest digests a captured run: stdout and stderr are hashed separately and
// then combined, so the digest of a run is stable even though the two streams
// arrive through separate pipes (interleaving order is not observable and
// must not be able to turn still_failing_same_output into
// still_failing_changed_output by luck).
func Digest(stdout, stderr []byte) string {
	outSum := sha256.Sum256(stdout)
	errSum := sha256.Sum256(stderr)
	h := sha256.New()
	h.Write([]byte("stdout " + hex.EncodeToString(outSum[:]) + "\n"))
	h.Write([]byte("stderr " + hex.EncodeToString(errSum[:]) + "\n"))
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// childEnv is the ambient environment plus the declared env, with `${VAR}`
// already resolved by Enumerate (S28.7): the manifest is data, and nothing is
// expanded here.
func childEnv(declared map[string]string) []string {
	env := os.Environ()
	for _, k := range sortedKeys(declared) {
		env = append(env, k+"="+declared[k])
	}
	return env
}

// limitedBuffer is a concurrency-safe capped buffer: exec copies stdout and
// stderr in separate goroutines, and a chatty check must not be able to grow
// jai_faust's memory without bound. It keeps the first cap bytes of a stream and
// remembers that it dropped the rest, so truncation is reported instead of
// changing the digest silently (S25.6). It never returns an error, so the child
// is never killed by a short write.
type limitedBuffer struct {
	mu        sync.Mutex
	buf       []byte
	cap       int
	truncated bool
}

func newLimitedBuffer(capacity int) *limitedBuffer {
	return &limitedBuffer{cap: capacity}
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	room := b.cap - len(b.buf)
	switch {
	case room <= 0:
		b.truncated = true
	case len(p) > room:
		b.buf = append(b.buf, p[:room]...)
		b.truncated = true
	default:
		b.buf = append(b.buf, p...)
	}
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, len(b.buf))
	copy(out, b.buf)
	return out
}

// Truncated reports whether any byte of the stream was dropped.
func (b *limitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

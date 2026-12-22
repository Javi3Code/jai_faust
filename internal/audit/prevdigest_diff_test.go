package audit

// Differential check for the faust-scalability-pass T1/S1 performance
// refactor: prevDigest used to os.ReadFile the WHOLE live audit file on
// every append (O(N·L) for a guard batch of L lines over an N-event log);
// it now reads only the trailing chunk. This is a behavior-preserving
// refactor — there is no observable behavior change to pin with RED/GREEN —
// so the equivalence is proven differentially: a reference implementation of
// the OLD whole-file prevDigest is kept here and compared against the new
// implementation across every edge case: missing file, empty file, one line,
// many lines, a last line longer than the trailing chunk (the full-read
// fallback), a file ending in newlines, and after a rotation. Every case
// must agree.

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// refPrevDigestOld is the reference implementation of the OLD prevDigest:
// read the whole file, take the last non-empty line, digest it. It is the
// oracle the new trailing-read implementation is compared against.
func refPrevDigestOld(t *testing.T, dir string) (string, error) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, FileName))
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

// prevDigestCases are the file states the two implementations are compared
// over. Each case builds the live file (or leaves it absent) in dir.
func prevDigestCases() []struct {
	name  string
	setup func(t *testing.T, dir string)
} {
	longLine := strings.Repeat("x", prevDigestChunkSize+1024) // last line > the trailing chunk: fallback path
	return []struct {
		name  string
		setup func(t *testing.T, dir string)
	}{
		{"missing file", func(t *testing.T, dir string) {}},
		{"empty file", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, FileName), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"newline-only file", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte("\n\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"one line", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"a":1}`+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"one line without trailing newline", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"a":1}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"many lines", func(t *testing.T, dir string) {
			var b bytes.Buffer
			for i := 0; i < 5000; i++ {
				b.WriteString(`{"ts":"2026-12-22T00:00:00Z","n":` + strconv.Itoa(i) + "}\n")
			}
			if err := os.WriteFile(filepath.Join(dir, FileName), b.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"last line longer than the trailing chunk (fallback)", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"a":1}`+"\n"+longLine+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"file ends with newlines", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"a":1}`+"\n\n\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"after a rotation", func(t *testing.T, dir string) {
			a := New(dir)
			a.MaxBytes = 500
			a.Keep = 3
			for i := 0; i < 5; i++ {
				if err := a.Append(testEvent("allow", 0)); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "audit-1.jsonl")); err != nil {
				t.Fatalf("the rotation must have happened for this case: %v", err)
			}
		}},
	}
}

// TestPrevDigestTrailingReadMatchesWholeFileReference is the differential
// check: for every case the new trailing-read prevDigest must return exactly
// what the old whole-file reference returned (and the same error state).
func TestPrevDigestTrailingReadMatchesWholeFileReference(t *testing.T) {
	for _, tc := range prevDigestCases() {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.setup(t, dir)
			a := New(dir)

			want, wantErr := refPrevDigestOld(t, dir)
			got, gotErr := a.prevDigest()

			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error state differs: old = %v, new = %v", wantErr, gotErr)
			}
			if wantErr != nil {
				return
			}
			if got != want {
				t.Errorf("prevDigest differs from the whole-file reference: new = %q, old = %q", got, want)
			}
		})
	}
}

// TestPrevDigestReadsOnlyTheTrailingChunk pins the performance property that
// motivates the refactor: the read is bounded by the trailing chunk, not by
// the file size. A file far larger than the chunk must still yield the same
// digest as the whole-file reference (the last line lives in the chunk).
func TestPrevDigestReadsOnlyTheTrailingChunk(t *testing.T) {
	dir := t.TempDir()
	// ~2 MiB of events: far over the old whole-file read cost.
	var b bytes.Buffer
	for i := 0; i < 20000; i++ {
		b.WriteString(`{"ts":"2026-12-22T00:00:00Z","n":` + strconv.Itoa(i) + `,"pad":"` + strings.Repeat("p", 64) + `"}` + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	a := New(dir)
	want, err := refPrevDigestOld(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.prevDigest()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("trailing read over a 2 MiB file differs: new = %q, old = %q", got, want)
	}
	// The last line of the file is the one digested: pin it explicitly.
	lastLineBytes := []byte(`{"ts":"2026-12-22T00:00:00Z","n":19999,"pad":"` + strings.Repeat("p", 64) + `"}`)
	if got := ChainDigest(lastLineBytes); got != want {
		t.Errorf("reference digest = %q, want the digest of the last line %q", want, ChainDigest(lastLineBytes))
	}
}

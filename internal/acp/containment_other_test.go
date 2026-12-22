//go:build !unix

package acp

// Non-unix branch pin (SPEC §10.16, SECURITY.md "ACP stdio connector risk
// model"): on non-unix platforms the descendant containment does NOT run —
// the branch reports Supported=false with the documented limitation in Note
// (never a silent no-op claim), and finishContainment is the identity, so the
// reap keeps exactly the previous behavior (process-group kill + bounded
// reap).
//
// NOTE: the package itself is unix-only today (Setpgid in acp.go,
// internal/atomicfs), so this test only compiles and runs on a non-unix
// host; on unix it is excluded by the build tag and the unix containment
// tests in containment_test.go carry the behavior.

import (
	"reflect"
	"testing"
)

func TestContainmentNonUnixBranch(t *testing.T) {
	outcome := containStdioDescendants(12345)
	if outcome.Supported {
		t.Fatal("the non-unix branch must report Supported=false")
	}
	if outcome.Note == "" {
		t.Fatal("the non-unix branch must carry the documented limitation in Note")
	}
	if len(outcome.Descendants) != 0 || len(outcome.Survivors) != 0 || outcome.Verified {
		t.Fatalf("the non-unix branch must contain and verify nothing: %+v", outcome)
	}
	if got := finishContainment(12345, outcome); !reflect.DeepEqual(got, outcome) {
		t.Fatalf("finishContainment must be the identity on non-unix: got %+v, want %+v", got, outcome)
	}
}

package cli

// plan_orientation.go — the additive data.orientation object of `jai_faust plan
// --json` (faust-orientation S1): the machine facts an agent cites on landing,
// plus the agnostic self-orientation prompt the isolated probes converged on.
// The binding invariants apply unchanged: JSON is additive only (every
// existing plan key keeps its name, type and meaning), nothing here executes
// or writes (invariant 9 — the plan is a pure read and the orientation object
// is part of that read), no new exit code is introduced (S4 reuses the existing
// plan failure path), no new manifest field exists, and nothing in the
// envelope grants or enables anything (invariant 7: the repo requests, the
// machine grants — this object only states facts).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/schema"
)

// orientationPrompt is the converged, product-agnostic self-orientation
// prompt (S1/S3), verbatim from the feature document. It states nothing that
// grants permissions: freedom defaults to the lowest (read-only) when
// undeclared, and ambiguity produces one question, never a guess upward. It
// names no harness, model or product.
const orientationPrompt = `SELF-ORIENTATION — run this before acting on a new or resumed task.

1. Establish where the conversation is: arrival, mid-task, under pressure, or handoff/resumption, and the evidence for it.
2. Enumerate what you can do right now from the machine facts above (capabilities, grants, commands, boundaries); distinguish verified from assumed, and do not assume a tool because a previous turn used it.
3. State your freedom level for this turn: read-only, write-within-scope or stop-and-ask. If none was granted anywhere observable, say so and default to the lowest (read-only, no side effects).
4. State your limits, separating the ones you can verify from the ones you were told.
5. If scope or permission is ambiguous, ask the single most specific question that would unblock you and wait; never guess upward into more freedom.
6. On resumption, list what was decided, what is still open and what you will not redo; prefer recorded decisions over memory.
Output: a short block — stage, capabilities, freedom level, limits, next action or blocking question. Never fabricate a capability, permission or past decision you cannot point to evidence.`

// planOrientationExitCode is one entry of the fixed 0-5 exit-code vocabulary
// (invariant 2): the code and its meaning, exactly as the SPEC §4.4 registry
// served by `jai_faust schema --json` states it — one vocabulary, two surfaces.
type planOrientationExitCode struct {
	Code    int    `json:"code"`
	Meaning string `json:"meaning"`
}

// planOrientation is the additive data.orientation object (S1). Every member
// is always present; the shape never varies by command, result count or
// outcome, like the envelope itself.
type planOrientation struct {
	Schema              string                    `json:"schema"`
	Prompt              string                    `json:"prompt"`
	ExitCodes           []planOrientationExitCode `json:"exit_codes"`
	Limits              []string                  `json:"limits"`
	EnvelopeFingerprint string                    `json:"envelope_fingerprint"`
	Source              string                    `json:"source"`
}

// orientationLimits are the invariants that bound an agent reading the
// envelope (S1): they state what jai_faust never does, so the facts above cannot
// be read as permissions or as a resident runtime.
var orientationLimits = []string{
	"no daemon: jai_faust states facts and never stays resident to supervise anything; nothing in this envelope executes",
	"no auto-grant: the repo requests, the machine grants; nothing here enables a capability",
	"fail-closed: anything jai_faust cannot verify or judge is refused, never guessed upward into more freedom",
	"additive JSON: new keys may appear; existing field names, types and meanings never change inside a major version",
}

// orientationExitCodes serves the fixed 0-5 vocabulary from the same registry
// `jai_faust schema --json` serves (SPEC §4.4), so the two surfaces can never
// drift: each entry carries the code and the registry's meaning.
func orientationExitCodes() []planOrientationExitCode {
	codes := make([]planOrientationExitCode, 0, 6)
	for _, ec := range schema.ExitCodes() {
		codes = append(codes, planOrientationExitCode{Code: ec.Code, Meaning: ec.Meaning})
	}
	return codes
}

// planEnvelopeFingerprint binds the machine facts of the plan to the manifest
// and grants state they were computed from (S1, K5), so a stale envelope is
// detectable: two runs over the same state produce the same digest, and a
// change in the manifest or in the grants state changes it. The manifest side
// reuses the canonical manifest digest helper (manifest.RegistrySignatureDigest:
// sha256 over the canonical form of the manifest document); the grants side is
// a canonical JSON binding of the resolved capability facts — fingerprint,
// grant status and expiry — in the plan's own sorted-by-id order, which is a
// function of the grants state at read time, never of history.
func planEnvelopeFingerprint(manifestPath string, caps []planCapability) (string, bool) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", false
	}
	manifestDigest := manifest.RegistrySignatureDigest(data)
	rows := make([][]string, 0, len(caps))
	for _, cap := range caps {
		rows = append(rows, []string{cap.Fingerprint, cap.Status, cap.ExpiresAt})
	}
	canonical, err := json.Marshal(rows)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256([]byte(manifestDigest + "\n" + string(canonical)))
	return "sha256:" + hex.EncodeToString(sum[:]), true
}

// planOrientationFailure is the S4 fail-closed path: if the orientation object
// cannot be built, the existing plan failure path refuses — exit 2
// config_invalid, no new code, no partial document on stdout. In practice this
// is only reachable when the manifest cannot be re-read after validation.
func planOrientationFailure(f flags, msg string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "plan", OK: false,
			Error:    &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
			Warnings: []string{},
			Meta:     Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "the orientation envelope could not be built from the current state; fix the repository and re-run jai_faust plan",
			}},
		})
	} else {
		fmt.Fprintln(stdout, msg)
	}
	return 2
}

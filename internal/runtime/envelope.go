package runtime

// The faust/v1 envelope contract. The runtime commands emit it, so the
// contract lives here; internal/cli re-exports these types (type aliases) so
// every command shares one shape. Moved verbatim from internal/cli/cli.go
// during the T4/S5 runtime extraction — the JSON shape never varies.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// Envelope is the faust/v1 document. Every member is always present; the
// shape never varies by command, result count or outcome.
type Envelope struct {
	Schema   string         `json:"schema"`
	Command  string         `json:"command"`
	OK       bool           `json:"ok"`
	Data     any            `json:"data"`
	Warnings []string       `json:"warnings"`
	Error    *EnvelopeError `json:"error"`
	Meta     Meta           `json:"meta"`
	Next     []NextEntry    `json:"next"`
}

type Meta struct {
	ExitCode int `json:"exit_code"`
}

// EnvelopeError.code is one of the exit-code names of SPEC §4.4 plus
// internal. The stable §3.5 violation codes are carried additively in
// Violations so machine consumers can switch on them while error.code
// stays within the documented enumeration.
type EnvelopeError struct {
	Code       string           `json:"code"`
	Message    string           `json:"message"`
	Path       string           `json:"path,omitempty"`
	Field      string           `json:"field,omitempty"`
	Hint       string           `json:"hint,omitempty"`
	Retryable  bool             `json:"retryable"`
	Violations []manifest.Issue `json:"violations,omitempty"`
	// Details carries the machine-readable facts that must not be spelled into
	// the message: today the full capability fingerprint of the exit-5 refusal
	// (`details.fingerprint`, S27.3), so the refusal names the capability as
	// type/name and the hash stays where a machine compares it.
	Details map[string]any `json:"details,omitempty"`
}

type NextEntry struct {
	By          string  `json:"by"`
	Command     *string `json:"command"`
	Description string  `json:"description"`
}

// WriteJSON emits one envelope as exactly one JSON document plus a newline.
func WriteJSON(w io.Writer, env Envelope) {
	b, err := json.Marshal(env)
	if err != nil {
		// The envelope is built from plain data; this cannot happen in
		// practice. If it does, stdout stays empty and stderr carries it.
		fmt.Fprintf(os.Stderr, "jai_faust: internal envelope error: %v\n", err)
		return
	}
	b = append(b, '\n')
	w.Write(b)
}

// NonNil returns an empty slice for nil, so a JSON face never carries null
// where the contract promises an array.
func NonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// StrPtr is the small pointer helper the envelope Next entries use.
func StrPtr(s string) *string { return &s }

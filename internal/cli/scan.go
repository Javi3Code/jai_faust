package cli

// scan rebuilds the machine-wide index (SPEC §4.3 scan row, §6.4, T32/S10).
// The index is a disposable cache (invariant 10): deleting it changes nothing
// about truth; scan is byte-identical on rerun given identical inputs
// (invariant 5) and the second run exits 0 with changed:false. scan walks the
// filesystem only: it spawns nothing from manifests and makes no network call
// (invariant 9), and grants nothing (invariant 7).

import (
	"errors"
	"fmt"
	"io"

	"github.com/Javi3Code/jai_faust/v2/internal/index"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// scanData is the data payload of the scan envelope.
type scanData struct {
	IndexPath string   `json:"index_path"`
	Roots     []string `json:"roots"`
	Entries   int      `json:"entries"`
	Changed   bool     `json:"changed"`
	DryRun    bool     `json:"dry_run"`
}

func runScan(f flags, stdout io.Writer) int {
	depth := f.ScanDepth
	if depth == 0 {
		depth = index.DefaultDepth
	}

	res, err := index.Scan(index.ScanOptions{
		Roots:      f.ScanRoots,
		Depth:      depth,
		ConfigPath: f.Config,
		IndexPath:  f.Index,
		DryRun:     f.DryRun,
	})
	if err != nil {
		var se *index.ScanError
		if errors.As(err, &se) && se.Code == "not_found" {
			return scanRootNotFound(f, se, stdout)
		}
		return scanFailure(f, []manifest.Issue{{
			Code:    "config_invalid",
			Message: err.Error(),
		}}, stdout)
	}

	if len(res.Invalid) > 0 {
		return scanFailure(f, res.Invalid, stdout)
	}

	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:  "faust/v1",
			Command: "scan",
			OK:      true,
			Data: scanData{
				IndexPath: res.IndexPath,
				Roots:     nonNil(res.Roots),
				Entries:   len(res.Entries),
				Changed:   res.Changed,
				DryRun:    f.DryRun,
			},
			Warnings: []string{},
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	}

	switch {
	case f.DryRun && res.Changed:
		fmt.Fprintf(stdout, "would write %s (%d entries)\n", res.IndexPath, len(res.Entries))
	case f.DryRun:
		fmt.Fprintf(stdout, "would keep %s unchanged (%d entries)\n", res.IndexPath, len(res.Entries))
	case res.Changed:
		fmt.Fprintf(stdout, "wrote %s (%d entries)\n", res.IndexPath, len(res.Entries))
	default:
		fmt.Fprintf(stdout, "index unchanged: %s (%d entries)\n", res.IndexPath, len(res.Entries))
	}
	return 0
}

// scanRootNotFound is exit 3: the addressed --root does not exist.
func scanRootNotFound(f flags, se *index.ScanError, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "scan",
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      "not_found",
				Message:   se.Msg,
				Path:      se.Path,
				Retryable: false,
			},
			Meta: Meta{ExitCode: 3},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "pass an existing --root, or configure roots in the machine config",
			}},
		})
		return 3
	}
	fmt.Fprintf(stdout, "%s\n", se.Msg)
	return 3
}

// scanFailure is exit 2: discovered manifests are invalid. The index is not
// written (validate-before-write); violations carry the manifest path.
func scanFailure(f flags, violations []manifest.Issue, stdout io.Writer) int {
	msg := fmt.Sprintf("scan: %d invalid manifest(s)", len(violations))
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "scan",
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:       "config_invalid",
				Message:    msg,
				Retryable:  false,
				Violations: violations,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "fix or remove the invalid jai_faust.yml files, then re-run jai_faust scan",
			}},
		})
		return 2
	}
	fmt.Fprintln(stdout, msg)
	for _, v := range violations {
		if v.Field != "" {
			fmt.Fprintf(stdout, "%s: %s (field: %s)\n", v.Code, v.Message, v.Field)
		} else {
			fmt.Fprintf(stdout, "%s: %s\n", v.Code, v.Message)
		}
	}
	return 2
}

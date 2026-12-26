package guard

// RulesFromBoundaries conversion tests (advisory finding 8, R3-boundaries-
// rules-conversion-untested): the single-source manifest-boundaries-to-rules
// conversion is pinned directly here — why-map attachment, non-nil empty
// slices for empty input, nil-boundaries nil-safety, and pattern order
// preservation.

import (
	"reflect"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

func TestRulesFromBoundaries(t *testing.T) {
	tests := []struct {
		name             string
		boundaries       *manifest.Boundaries
		wantDenyCommands []Rule
		wantDenyPaths    []Rule
	}{
		{
			name: "why maps attach to their patterns",
			boundaries: &manifest.Boundaries{
				DenyCommands: []string{"git push --force", "kubectl apply"},
				DenyCommandWhys: map[string]string{
					"git push --force": "history is owned by the review pipeline",
				},
				DenyPaths: []string{"secrets/**", "docs/**"},
				DenyPathWhys: map[string]string{
					"secrets/**": "credentials must never be read by an agent",
				},
			},
			wantDenyCommands: []Rule{
				{Pattern: "git push --force", Why: "history is owned by the review pipeline"},
				{Pattern: "kubectl apply", Why: ""},
			},
			wantDenyPaths: []Rule{
				{Pattern: "secrets/**", Why: "credentials must never be read by an agent"},
				{Pattern: "docs/**", Why: ""},
			},
		},
		{
			name: "empty boundaries yield non-nil empty slices",
			boundaries: &manifest.Boundaries{
				DenyCommands:    []string{},
				DenyPaths:       []string{},
				DenyCommandWhys: map[string]string{},
				DenyPathWhys:    map[string]string{},
			},
			wantDenyCommands: []Rule{},
			wantDenyPaths:    []Rule{},
		},
		{
			name:             "nil boundaries yield non-nil empty slices",
			boundaries:       nil,
			wantDenyCommands: []Rule{},
			wantDenyPaths:    []Rule{},
		},
		{
			name: "pattern order is preserved",
			boundaries: &manifest.Boundaries{
				DenyCommands: []string{"zeta", "alpha", "mid", "beta"},
				DenyPaths:    []string{"z/**", "a/**", "m/**", "b/**"},
			},
			wantDenyCommands: []Rule{
				{Pattern: "zeta"},
				{Pattern: "alpha"},
				{Pattern: "mid"},
				{Pattern: "beta"},
			},
			wantDenyPaths: []Rule{
				{Pattern: "z/**"},
				{Pattern: "a/**"},
				{Pattern: "m/**"},
				{Pattern: "b/**"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			denyCommands, denyPaths := RulesFromBoundaries(tt.boundaries)

			if denyCommands == nil {
				t.Error("denyCommands is nil, want a non-nil slice")
			}
			if denyPaths == nil {
				t.Error("denyPaths is nil, want a non-nil slice")
			}
			if !reflect.DeepEqual(denyCommands, tt.wantDenyCommands) {
				t.Errorf("denyCommands = %+v, want %+v", denyCommands, tt.wantDenyCommands)
			}
			if !reflect.DeepEqual(denyPaths, tt.wantDenyPaths) {
				t.Errorf("denyPaths = %+v, want %+v", denyPaths, tt.wantDenyPaths)
			}
		})
	}
}

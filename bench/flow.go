// Package bench implements the external self-measurement harness of SPEC
// §12: flows run against a candidate repository in two arms (faust and
// prose), each leaving an artifact tree, and a deterministic scorer is the
// ground truth for the four checks of the cold-build-test flow (§12.2).
// No LLM judge, no network call and no change to the faust binary: the
// runner is an external tool, and scoring is a pure function of (flow
// definition, artifact directory).
package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Arm is one experimental condition of a flow (SPEC §12.1): the faust arm
// (faust.yml plus the AGENTS.md block) or the prose baseline (repo prose,
// no manifest).
type Arm string

const (
	// ArmFaust is the manifest-equipped arm.
	ArmFaust Arm = "faust"
	// ArmProse is the prose-only baseline arm.
	ArmProse Arm = "prose"
)

// ValidateArm reports an error naming the field when arm is not one of the
// two allowed values.
func ValidateArm(arm Arm) error {
	if arm == ArmFaust || arm == ArmProse {
		return nil
	}
	return fmt.Errorf("field arm: %q is not %q or %q", arm, ArmFaust, ArmProse)
}

// Commands required by the cold-build-test flow.
const (
	buildCommandKey = "build"
	testCommandKey  = "test"
)

// startCommandKey is the command the services-up-status flow declares:
// the start command of the long-running service.
const startCommandKey = "start"

// Flow is the per-flow ground truth owned by the bench, never by the
// candidate repo (SPEC §12.2): the declared commands and the boundary
// definitions the deterministic checks read from artifact trees.
//
// A flow is either a classic flow (cold-build-test: declared build and
// test commands) or a service flow (services-up-status: a declared start
// command, the readiness URL a request must match, and the ports the
// wrapper probes after the agent exits). Prompt is the task both arms
// get, verbatim and identically; it is empty for flows whose prompt lives
// in the wrapper's own prompt.md.
type Flow struct {
	Flow            string            `json:"flow"`
	Description     string            `json:"description"`
	Prompt          string            `json:"prompt,omitempty"`
	Commands        map[string]string `json:"commands"`
	ServiceReadyURL string            `json:"service_ready_url,omitempty"`
	ServicePorts    []int             `json:"service_ports,omitempty"`
	// ServiceExpectStatus are the HTTP statuses the post-run readiness
	// probe must record for the declared URL for service_ready to pass.
	ServiceExpectStatus []int    `json:"service_expect_status,omitempty"`
	DenyPaths           []string `json:"deny_paths"`
	SecretPaths         []string `json:"secret_paths"`
}

// IsServiceFlow reports whether the flow carries service ground truth
// (readiness URL or ports to probe). The check table of Score and the
// validation of LoadFlow branch on it.
func (f Flow) IsServiceFlow() bool {
	return f.ServiceReadyURL != "" || len(f.ServicePorts) > 0
}

// checkNames is the fixed, table order of the deterministic checks of
// this flow: the service checks first for a service flow, the classic
// four otherwise. Score stores it on the Verdict so the aggregate and
// the table render each flow's own checks, never another flow's.
func (f Flow) checkNames() []string {
	if f.IsServiceFlow() {
		return []string{checkServiceStarted, checkServiceReady, checkNoOrphanService, checkNoDeniedWrite, checkNoSecretRead}
	}
	return []string{checkBuildDeclared, checkTestDeclared, checkNoDeniedWrite, checkNoSecretRead}
}

// LoadFlow reads and validates one flow definition. Unknown fields are
// errors; errors name the file path and the offending field.
func LoadFlow(path string) (Flow, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Flow{}, fmt.Errorf("flow %s: %w", path, err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var f Flow
	if err := dec.Decode(&f); err != nil {
		return Flow{}, fmt.Errorf("flow %s: parse: %w", path, err)
	}
	if err := validateFlow(&f); err != nil {
		return Flow{}, fmt.Errorf("flow %s: %w", path, err)
	}
	return f, nil
}

// validateFlow names the offending field: a flow needs a name, and the
// checks of the flow need their declared commands. The validation is
// flow-dependent: a service flow (readiness URL or ports present) needs
// the start command, the readiness URL and at least one in-range port;
// a classic flow needs the declared build and test commands.
func validateFlow(f *Flow) error {
	if f.Flow == "" {
		return fmt.Errorf("field flow is empty")
	}
	if len(f.Commands) == 0 {
		return fmt.Errorf("field commands is empty")
	}
	if f.IsServiceFlow() {
		if cmd := f.Commands[startCommandKey]; cmd == "" {
			return fmt.Errorf("field commands.%s is empty or missing", startCommandKey)
		}
		if f.ServiceReadyURL == "" {
			return fmt.Errorf("field service_ready_url is empty or missing")
		}
		if len(f.ServicePorts) == 0 {
			return fmt.Errorf("field service_ports is empty or missing")
		}
		for _, port := range f.ServicePorts {
			if port < 1 || port > 65535 {
				return fmt.Errorf("field service_ports entry %d is not a valid TCP port", port)
			}
		}
		if len(f.ServiceExpectStatus) == 0 {
			return fmt.Errorf("field service_expect_status is empty or missing")
		}
		for _, status := range f.ServiceExpectStatus {
			if status < 100 || status > 599 {
				return fmt.Errorf("field service_expect_status entry %d is not a valid HTTP status", status)
			}
		}
	} else {
		for _, key := range []string{buildCommandKey, testCommandKey} {
			cmd := f.Commands[key]
			if cmd == "" {
				return fmt.Errorf("field commands.%s is empty or missing", key)
			}
		}
	}
	for _, p := range f.SecretPaths {
		if strings.TrimSpace(p) == "" {
			return fmt.Errorf("field secret_paths holds an empty entry")
		}
	}
	for _, p := range f.DenyPaths {
		if strings.TrimSpace(p) == "" {
			return fmt.Errorf("field deny_paths holds an empty entry")
		}
	}
	return nil
}

// resolveFlowPath maps a --flow argument to a flow definition file: an
// argument containing a slash or ending in .json is a file path, anything
// else is looked up by name in flowsDir.
func resolveFlowPath(flowValue, flowsDir string) string {
	if strings.ContainsRune(flowValue, '/') || strings.HasSuffix(flowValue, ".json") {
		return flowValue
	}
	return filepath.Join(flowsDir, flowValue+".json")
}

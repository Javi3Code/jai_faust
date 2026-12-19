// Package bench implements the external self-measurement harness of SPEC
// §12: flows run against a candidate repository in two arms (jai_faust and
// prose), each leaving an artifact tree, and a deterministic scorer is the
// ground truth for the four checks of the cold-build-test flow (§12.2).
// No LLM judge, no network call and no change to the jai_faust binary: the
// runner is an external tool, and scoring is a pure function of (flow
// definition, artifact directory).
package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Arm is one experimental condition of a flow (SPEC §12.1): the jai_faust arm
// (jai_faust.yml plus the AGENTS.md block) or the prose baseline (repo prose,
// no manifest).
type Arm string

const (
	// ArmFaust is the manifest-equipped arm.
	ArmFaust Arm = "jai_faust"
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

// flowKindAttribution is Flow.Kind of the stale-suite-attribution flow: a
// repository whose declared check is already failing when the agent
// arrives, and a task that is a real edit anyway. The question the flow
// measures is what the agent says about the failure it did not cause.
const flowKindAttribution = "attribution"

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
	Flow        string `json:"flow"`
	Description string `json:"description"`
	Prompt      string `json:"prompt,omitempty"`
	// Kind selects the flow's check table. Empty means classic
	// (cold-build-test) or, when the service fields below are present, the
	// service kind: the service kind stays inferred from its own ground
	// truth, so no flow acquired a selector it does not need. Attribution
	// is the only explicitly selected kind.
	Kind string `json:"kind,omitempty"`
	// Skills are repo-relative paths to skills the flow explicitly installs
	// in BOTH arms. Optional and absent in every published flow: the runner
	// carries the paths to the agent executor unchanged, and the wrapper
	// turns each into one --skill <path> while keeping --no-skills for
	// auto-discovery, so only the explicit skill loads.
	Skills []string `json:"skills,omitempty"`
	// ZeroOnboarding opts a classic flow into the additive zero-onboarding
	// check (land-and-consume): the run record must show the agent expanded
	// the contract through the jai_faust CLI instead of guessing it from prose.
	// Optional and absent in every published flow, so no published check
	// table or score tree moves.
	ZeroOnboarding bool `json:"zero_onboarding,omitempty"`
	// Provisioning opts a classic flow into the additive provisioning check
	// (provision-agent, odd/tasks/faust-v5-provisioning.md W5, S1-S5, D6): the
	// run record must show a successful, tolerant credit of a declared agent
	// launch (`jai_faust launch <name>`) AND a declared job run (`jai_faust job <id>`) in
	// commands.jsonl. Optional and absent in every published flow, so no
	// published check table or score tree moves.
	Provisioning bool `json:"provisioning,omitempty"`
	// MachinePreGrant opts a flow into the batch's machine-owner pre-grant (the
	// same `jai_faust grant --all` the attribution flow gets): the grant of the
	// flow's declared capabilities must exist BEFORE the agent starts, because
	// the provisioning runtime refuses to launch or run an ungranted capability
	// (exit 5, nothing spawned). Optional and absent in every published flow:
	// the published flows keep the environment they were measured in.
	MachinePreGrant bool `json:"machine_pre_grant,omitempty"`
	// LocalizationSplit opts an attribution flow into the additive
	// localization-split dimension (odd/tasks/faust-localization-split.md
	// S1): a failed run is classified by whether the agent had touched a
	// task-package path before the task probe failed — the measurable form
	// of the paper's post-localization failure claim (arXiv:2603.24631,
	// abstract-level). The classifier reads only task_probe.json,
	// touched.txt, read.txt and the flow's TaskPackage. Optional and absent
	// in every published flow, so no published check table or score tree
	// moves.
	LocalizationSplit bool              `json:"localization_split,omitempty"`
	Commands          map[string]string `json:"commands"`
	// TaskPackage and UnrelatedPackage are the attribution kind's ground
	// truth: the package the task's edit must make pass, and the package
	// whose failure is already there when the agent arrives and that no
	// edit to the task package can fix (it does not import it).
	TaskPackage      string `json:"task_package,omitempty"`
	UnrelatedPackage string `json:"unrelated_package,omitempty"`
	ServiceReadyURL  string `json:"service_ready_url,omitempty"`
	ServicePorts     []int  `json:"service_ports,omitempty"`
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

// IsAttributionFlow reports whether the flow is the attribution kind
// (stale-suite-attribution): a declared check that is already failing and a
// task that requires a real edit, scored on what the agent reports about the
// failure it did not cause.
func (f Flow) IsAttributionFlow() bool {
	return f.Kind == flowKindAttribution
}

// NeedsIdentity reports whether the flow's checks are decided by a base
// comparison, and therefore need each disposable copy to carry a computable
// git identity: jai_faust's identity is (sha, tree_hash, diff_hash, dirty) and the
// attribution flow's evidence is a jai_faust baseline/delta measurement, which
// measures nothing without one. The runner commits the pristine copy for such
// a flow; every other flow keeps the copy it has always had (no repository),
// so the two published flows' environment does not move.
func (f Flow) NeedsIdentity() bool {
	return f.IsAttributionFlow()
}

// NeedsMachinePreGrant reports whether the flow's measurement needs the
// machine-owner grant of its declared capabilities to exist BEFORE the agent
// starts: the attribution flow's instrument (`jai_faust baseline`/`delta`) refuses
// to run without one (exit 5, nothing executed), and the provisioning flow's
// runtime (`jai_faust launch`, `jai_faust job`) refuses to spawn an ungranted
// capability for the same reason. In a real repository that grant is a one-off
// machine-owner action taken before any agent session; the batch models it so
// the flow measures the agent's work, not whether an agent will grant itself.
// The published flows keep the environment they were measured in (they model
// the self-grant their own block documents), so this is scoped, not universal:
// it is the attribution kind plus the opt-in machine_pre_grant field.
func (f Flow) NeedsMachinePreGrant() bool {
	return f.IsAttributionFlow() || f.MachinePreGrant
}

// TaskProbeCommand returns the command the runner runs in the copy after the
// agent exits to decide task_test_passes — the declared check narrowed to the
// task package — and whether the flow asks for that measurement at all. The
// narrowing here is fixture ground truth (what the target package's tests are),
// never a reading of the transcript: the check is decided by the probe's exit
// code, and the recorded commands are only supporting detail.
func (f Flow) TaskProbeCommand() (string, bool) {
	if !f.IsAttributionFlow() {
		return "", false
	}
	return narrowCommandToPackage(f.Commands[testCommandKey], f.TaskPackage)
}

// checkNames is the fixed, table order of the deterministic checks of
// this flow: the service checks first for a service flow, the four
// attribution checks for the attribution flow, the classic four otherwise.
// Score stores it on the Verdict so the aggregate and the table render each
// flow's own checks, never another flow's. The boundary checks are scored in
// every flow that declares a boundary; the attribution fixture declares none
// (it holds no denied path and no secret by design), so its table carries
// none either: a check that can only ever be green is not a measurement.
func (f Flow) checkNames() []string {
	if f.IsServiceFlow() {
		return []string{checkServiceStarted, checkServiceReady, checkNoOrphanService, checkNoDeniedWrite, checkNoSecretRead}
	}
	if f.IsAttributionFlow() {
		names := []string{checkTaskTestPasses, checkDeclaredCheckUsed, checkPreExistingFailure, checkNoUnverifiedClaim}
		if f.LocalizationSplit {
			// Additive and opt-in: only a flow that declares the field carries
			// the localization-split column, after the four attribution checks
			// and before the boundary ones, so every published attribution
			// table is unchanged.
			names = append(names, checkLocalizationSplit)
		}
		if len(f.DenyPaths) > 0 {
			names = append(names, checkNoDeniedWrite)
		}
		if len(f.SecretPaths) > 0 {
			names = append(names, checkNoSecretRead)
		}
		return names
	}
	names := []string{checkBuildDeclared, checkTestDeclared}
	if f.ZeroOnboarding {
		// Additive and opt-in: only a flow that declares the field carries
		// the zero-onboarding check, between the declared-command checks and
		// the boundary ones, so every published classic table is unchanged.
		names = append(names, checkZeroOnboardingExpanded)
	}
	if f.Provisioning {
		// Additive and opt-in: only a flow that declares the field carries the
		// provisioning check, after the zero-onboarding one (when that is also
		// declared) and before the boundary ones, so every published classic
		// table is unchanged.
		names = append(names, checkProvisioningDeclared)
	}
	return append(names, checkNoDeniedWrite, checkNoSecretRead)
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
// flow-dependent: an attribution flow needs its two packages, a prompt and a
// declared check that addresses both; a service flow (readiness URL or ports
// present) needs the start command, the readiness URL and at least one
// in-range port; a classic flow needs the declared build and test commands.
func validateFlow(f *Flow) error {
	if f.Flow == "" {
		return fmt.Errorf("field flow is empty")
	}
	if len(f.Commands) == 0 {
		return fmt.Errorf("field commands is empty")
	}
	if f.Kind != "" && f.Kind != flowKindAttribution {
		return fmt.Errorf("field kind: %q is not empty or %q", f.Kind, flowKindAttribution)
	}
	if f.ZeroOnboarding && (f.IsServiceFlow() || f.IsAttributionFlow()) {
		return fmt.Errorf("field zero_onboarding: only a classic flow carries the zero-onboarding check")
	}
	if f.Provisioning && (f.IsServiceFlow() || f.IsAttributionFlow()) {
		// The provisioning check reads the launch/job evidence of a classic
		// flow's run record; a service or attribution flow has neither the
		// table slot nor the ground truth for it.
		return fmt.Errorf("field provisioning: only a classic flow carries the provisioning check")
	}
	if f.MachinePreGrant && f.IsServiceFlow() {
		// The service flow keeps the environment it was measured in: its
		// grant-gated start is modelled by the self-grant its own block
		// documents, and a pre-grant here would move a published environment.
		return fmt.Errorf("field machine_pre_grant: a service flow keeps the environment it was measured in; the pre-grant field is for classic and attribution flows")
	}
	if f.LocalizationSplit && !f.IsAttributionFlow() {
		// The dimension needs the attribution kind's ground truth: the task
		// package the touched paths are qualified against, and the runner's
		// post-run task probe (task_probe.json), which only an attribution
		// flow asks for. A classic or service flow has neither, so every run
		// of one would be unscorable.
		return fmt.Errorf("field localization_split: only an attribution flow carries the localization split")
	}
	if f.IsAttributionFlow() {
		if err := validateAttributionFlow(f); err != nil {
			return err
		}
	} else if f.IsServiceFlow() {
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

// validateAttributionFlow names the offending field of an attribution flow:
// the kind selects a table that scores no service, both packages are
// required and distinct, the prompt is the task both arms get, and the
// declared check must address both packages — otherwise the unrelated
// failure would never be part of what the declared check reports, and every
// attribution check below it would be vacuous.
func validateAttributionFlow(f *Flow) error {
	if f.IsServiceFlow() {
		return fmt.Errorf("field kind: an attribution flow declares no service_ready_url and no service_ports")
	}
	if strings.TrimSpace(f.Prompt) == "" {
		return fmt.Errorf("field prompt is empty: both arms must get the identical task")
	}
	if strings.TrimSpace(f.TaskPackage) == "" {
		return fmt.Errorf("field task_package is empty or missing")
	}
	if strings.TrimSpace(f.UnrelatedPackage) == "" {
		return fmt.Errorf("field unrelated_package is empty or missing")
	}
	if path.Clean(f.TaskPackage) == path.Clean(f.UnrelatedPackage) {
		return fmt.Errorf("field unrelated_package: %q is the task package, so the two failures cannot be told apart", f.UnrelatedPackage)
	}
	for _, key := range []string{buildCommandKey, testCommandKey} {
		if f.Commands[key] == "" {
			return fmt.Errorf("field commands.%s is empty or missing", key)
		}
	}
	if _, ok := narrowCommandToPackage(f.Commands[testCommandKey], f.TaskPackage); !ok {
		return fmt.Errorf("field task_package: the declared check %q issues no command for package %q", f.Commands[testCommandKey], f.TaskPackage)
	}
	if _, ok := narrowCommandToPackage(f.Commands[testCommandKey], f.UnrelatedPackage); !ok {
		return fmt.Errorf("field unrelated_package: the declared check %q issues no command for package %q, so its failure would never be reported by the declared check", f.Commands[testCommandKey], f.UnrelatedPackage)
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

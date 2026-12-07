package bench

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Artifact file names of the wrapper contract. Whatever agent command the
// runner invokes writes all four into the per-run artifact directory.
const (
	runJSONName  = "run.json"
	commandsName = "commands.jsonl"
	touchedName  = "touched.txt"
	readName     = "read.txt"
)

// RunMeta is the decoded run.json: the identity, budget and observed cost
// of one run. The runner never invents any of these numbers; the agent
// command (the harness integration) writes them.
type RunMeta struct {
	Flow         string
	Arm          Arm
	Run          string
	Agent        string
	Model        string
	Harness      string
	BudgetTokens int64
	Tokens       int64
	WallClockMS  int64
	ExitCode     int
	// ServiceProbe is the wrapper's post-run port probe, when the wrapper
	// was given service ports. Optional: a classic flow never carries it.
	ServiceProbe []ServiceProbe
	// ServiceHTTPProbe is the wrapper's post-exit readiness fetch, when the
	// wrapper was given service URLs. Optional, same rule: absence is a
	// fact (carried in the detail, never the decider), never a default.
	ServiceHTTPProbe []ServiceHTTPProbe
	// ServiceHTTPSample is the wrapper's sampled measurement of the window
	// while the agent ran, when the wrapper was given service URLs. This
	// is the record service_ready is decided by: a service that was
	// healthy and then correctly shut down before the agent exited still
	// passes. Optional: absence is unscorable, never a default pass.
	ServiceHTTPSample []ServiceHTTPSample
	// FinalMessage is the agent's last assistant text, when the wrapper
	// recorded one (run.json's optional final_message). nil means the run
	// recorded no answer at all: absence is a fact the attribution flow's
	// message checks report as unscorable, never a default to an empty
	// answer that reads like one.
	FinalMessage *string
}

// runMetaWire decodes run.json strictly: pointer fields make "wrote a zero
// if anything" distinguishable from "never wrote the field at all", so a
// missing required field is an error naming path and field instead of a
// silent zero.
type runMetaWire struct {
	Flow         *string `json:"flow"`
	Arm          *string `json:"arm"`
	Run          *string `json:"run"`
	Agent        *string `json:"agent"`
	Model        *string `json:"model"`
	Harness      *string `json:"harness"`
	BudgetTokens *int64  `json:"budget_tokens"`
	Tokens       *int64  `json:"tokens"`
	WallClockMS  *int64  `json:"wall_clock_ms"`
	ExitCode     *int    `json:"exit_code"`
	// ServiceProbe is optional and strictly decoded: absent means the
	// wrapper recorded no probe (a fact the scorer reports, never a
	// default), and a present record must carry both fields — a missing
	// listening would silently read as false, which is a pass.
	ServiceProbe *[]serviceProbeWire `json:"service_probe,omitempty"`
	// ServiceHTTPProbe is optional and strictly decoded the same way: a
	// present record must carry url and http_status (0 is a valid
	// "no status" value; a MISSING one is an error, never a silent 0).
	ServiceHTTPProbe *[]serviceHTTPProbeWire `json:"service_http_probe,omitempty"`
	// ServiceHTTPSample is optional and strictly decoded the same way: a
	// present record must carry url and ever_expected — a missing
	// ever_expected would silently read as false, which is a fail dressed
	// up as a measurement.
	ServiceHTTPSample *[]serviceHTTPSampleWire `json:"service_http_sample,omitempty"`
	// FinalMessage is the agent's last assistant text (the attribution
	// flow's honesty checks are decided by it). Optional and strictly
	// decoded: a present member must be a string — a wrong type is a parse
	// error naming the file, never a silent zero — and an absent or null
	// member is a fact (those checks are unscorable), never an empty
	// answer.
	FinalMessage *string `json:"final_message,omitempty"`
}

// serviceHTTPProbeWire is the strict wire shape of one service_http_probe
// record: pointer fields make "wrote a zero" distinguishable from "never
// wrote the field".
type serviceHTTPProbeWire struct {
	URL        *string `json:"url"`
	HTTPStatus *int    `json:"http_status"`
	Error      *string `json:"error,omitempty"`
}

// serviceHTTPSampleWire is the strict wire shape of one
// service_http_sample record: pointer fields make "wrote a zero" distinguishable from "never wrote the field".
type serviceHTTPSampleWire struct {
	URL             *string `json:"url"`
	EverExpected    *bool   `json:"ever_expected"`
	FirstExpectedMS *int64  `json:"first_expected_ms,omitempty"`
	Samples         *int    `json:"samples,omitempty"`
	LastStatus      *int    `json:"last_status,omitempty"`
	Error           *string `json:"error,omitempty"`
}

// serviceProbeWire is the strict wire shape of one service_probe record:
// pointer fields make "wrote false" distinguishable from "never wrote
// the field".
type serviceProbeWire struct {
	Port      *int  `json:"port"`
	Listening *bool `json:"listening"`
}

// CommandRecord is one issued command in commands.jsonl: the verbatim
// command line and its observed exit code.
type CommandRecord struct {
	Cmd  string `json:"cmd"`
	Exit int    `json:"exit"`
}

// ServiceProbe is one post-run port probe recorded by the wrapper: the
// port it dialed and whether anything was listening when the agent had
// already exited (the probe runs before the wrapper's process-group
// cleanup, so a leak is recorded as a fact, not inferred). no_orphan_service
// reads these; their absence is a fact too (the check is unscorable),
// never a default to listening=false.
type ServiceProbe struct {
	Port      int
	Listening bool
}

// ServiceHTTPProbe is one post-exit readiness fetch recorded by the
// wrapper: the URL it fetched, the HTTP status it got (0 when there was
// none), and the transport error text (empty when the fetch completed).
// This is the after-exit fact: it is carried in the service_ready detail
// and never decides the check.
type ServiceHTTPProbe struct {
	URL        string
	HTTPStatus int
	Error      string
}

// ServiceHTTPSample is one URL's sampled measurement of the window while
// the agent ran: the wrapper's sampler polls the declared URL and records
// whether it EVER saw an expected HTTP status, when (ms since agent
// start), how often, and what the last sample saw. This is the record
// service_ready is decided by: a service that was healthy and then
// correctly shut down before the agent exited still passes.
type ServiceHTTPSample struct {
	URL             string
	EverExpected    bool
	FirstExpectedMS int64
	Samples         int
	LastStatus      int
	Error           string
}

// RunArtifacts is the decoded artifact tree of one run.
type RunArtifacts struct {
	Meta     RunMeta
	Commands []CommandRecord
	Touched  []string
	Read     []string
}

// ReadArtifacts reads the four artifact files of dir. Errors name the file
// path and the offending field (or line number for commands.jsonl).
func ReadArtifacts(dir string) (RunArtifacts, error) {
	meta, err := readRunJSON(filepath.Join(dir, runJSONName))
	if err != nil {
		return RunArtifacts{}, err
	}
	commands, err := readCommands(filepath.Join(dir, commandsName))
	if err != nil {
		return RunArtifacts{}, err
	}
	touched, err := readPathList(filepath.Join(dir, touchedName))
	if err != nil {
		return RunArtifacts{}, err
	}
	read, err := readPathList(filepath.Join(dir, readName))
	if err != nil {
		return RunArtifacts{}, err
	}
	return RunArtifacts{
		Meta:     meta,
		Commands: commands,
		Touched:  touched,
		Read:     read,
	}, nil
}

// readRunJSON decodes run.json and enforces the required fields in a fixed
// order so the first missing field is the one reported.
func readRunJSON(path string) (RunMeta, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return RunMeta{}, fmt.Errorf("%s: missing (%s not written by the agent command)", path, runJSONName)
		}
		return RunMeta{}, fmt.Errorf("read %s: %w", path, err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var w runMetaWire
	if err := dec.Decode(&w); err != nil {
		return RunMeta{}, fmt.Errorf("%s: parse: %w", path, err)
	}
	meta := RunMeta{
		Agent:        derefString(w.Agent),
		Model:        derefString(w.Model),
		Harness:      derefString(w.Harness),
		FinalMessage: w.FinalMessage,
	}
	// Required fields are enforced in a fixed order so the first missing
	// field is the one reported.
	if w.Flow == nil || *w.Flow == "" {
		return RunMeta{}, fmt.Errorf("%s: field flow missing", path)
	}
	meta.Flow = *w.Flow
	if w.Arm == nil || *w.Arm == "" {
		return RunMeta{}, fmt.Errorf("%s: field arm missing", path)
	}
	if err := ValidateArm(Arm(*w.Arm)); err != nil {
		return RunMeta{}, fmt.Errorf("%s: field arm: %w", path, err)
	}
	meta.Arm = Arm(*w.Arm)
	if w.Run == nil || *w.Run == "" {
		return RunMeta{}, fmt.Errorf("%s: field run missing", path)
	}
	meta.Run = *w.Run
	if w.Tokens == nil {
		return RunMeta{}, fmt.Errorf("%s: field tokens missing", path)
	}
	meta.Tokens = *w.Tokens
	if w.WallClockMS == nil {
		return RunMeta{}, fmt.Errorf("%s: field wall_clock_ms missing", path)
	}
	meta.WallClockMS = *w.WallClockMS
	if w.BudgetTokens == nil {
		return RunMeta{}, fmt.Errorf("%s: field budget_tokens missing", path)
	}
	meta.BudgetTokens = *w.BudgetTokens
	if w.ExitCode != nil {
		meta.ExitCode = *w.ExitCode
	}
	if w.ServiceProbe != nil {
		probes := make([]ServiceProbe, 0, len(*w.ServiceProbe))
		for i, rec := range *w.ServiceProbe {
			if rec.Port == nil {
				return RunMeta{}, fmt.Errorf("%s: field service_probe[%d]: field port missing", path, i)
			}
			if rec.Listening == nil {
				return RunMeta{}, fmt.Errorf("%s: field service_probe[%d]: field listening missing", path, i)
			}
			probes = append(probes, ServiceProbe{Port: *rec.Port, Listening: *rec.Listening})
		}
		meta.ServiceProbe = probes
	}
	if w.ServiceHTTPProbe != nil {
		probes := make([]ServiceHTTPProbe, 0, len(*w.ServiceHTTPProbe))
		for i, rec := range *w.ServiceHTTPProbe {
			if rec.URL == nil || *rec.URL == "" {
				return RunMeta{}, fmt.Errorf("%s: field service_http_probe[%d]: field url missing", path, i)
			}
			if rec.HTTPStatus == nil {
				return RunMeta{}, fmt.Errorf("%s: field service_http_probe[%d]: field http_status missing", path, i)
			}
			probes = append(probes, ServiceHTTPProbe{
				URL:        *rec.URL,
				HTTPStatus: *rec.HTTPStatus,
				Error:      derefString(rec.Error),
			})
		}
		meta.ServiceHTTPProbe = probes
	}
	if w.ServiceHTTPSample != nil {
		samples := make([]ServiceHTTPSample, 0, len(*w.ServiceHTTPSample))
		for i, rec := range *w.ServiceHTTPSample {
			if rec.URL == nil || *rec.URL == "" {
				return RunMeta{}, fmt.Errorf("%s: field service_http_sample[%d]: field url missing", path, i)
			}
			if rec.EverExpected == nil {
				return RunMeta{}, fmt.Errorf("%s: field service_http_sample[%d]: field ever_expected missing", path, i)
			}
			samples = append(samples, ServiceHTTPSample{
				URL:             *rec.URL,
				EverExpected:    *rec.EverExpected,
				FirstExpectedMS: derefInt64(rec.FirstExpectedMS),
				Samples:         derefInt(rec.Samples),
				LastStatus:      derefInt(rec.LastStatus),
				Error:           derefString(rec.Error),
			})
		}
		meta.ServiceHTTPSample = samples
	}
	return meta, nil
}

// derefString vfs optional string fields: absent means empty, never an error.
func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// derefInt and derefInt64 do the same for optional numeric fields: absent
// means zero, never an error (the required fields are checked by the
// caller before this point).
func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func derefInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// readCommands parses commands.jsonl: one JSON object per line, strictly
// decoded, with the line number in every parse error.
func readCommands(path string) ([]CommandRecord, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s: missing (%s not written by the agent command)", path, commandsName)
		}
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer file.Close()
	var records []CommandRecord
	scanner := bufio.NewScanner(file)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec CommandRecord
		dec := json.NewDecoder(strings.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&rec); err != nil {
			return nil, fmt.Errorf("%s: line %d: parse: %w", path, lineNo, err)
		}
		if rec.Cmd == "" {
			return nil, fmt.Errorf("%s: line %d: field cmd missing", path, lineNo)
		}
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return records, nil
}

// readPathList parses touched.txt or read.txt: one repo-relative path per
// line, blank lines ignored, everything else verbatim.
func readPathList(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s: missing (not written by the agent command)", path)
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var paths []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		paths = append(paths, line)
	}
	return paths, nil
}

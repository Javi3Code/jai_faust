package bench

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Exit codes of the bench CLI: 0 ok, 1 usage (bad flags or unreadable
// inputs), 4 external failure (the agent command failed or an artifact
// tree cannot be scored). The bench is not jai_faust's CLI; still, the codes
// reuse the stable 1/4 meanings.
const (
	exitOK       = 0
	exitUsage    = 1
	exitExternal = 4
)

const usage = `bench — external self-measurement harness of SPEC §12 (S12/T46).

bench runs a flow twice per run — a jai_faust arm (jai_faust.yml + AGENTS.md
block) and a prose-only baseline, each against its own candidate tree —
scores the resulting artifact trees deterministically, and prints the
decision per SPEC §12.6. Scoring has no LLM judge, no network call and no
model call; the separate judge command calls blind agents on an existing
tree and writes judge.json beside it.

Commands:
  bench run --flow <name|path> --runs <N> --agent '<cmd>'
      --candidate-jai_faust <dir> --candidate-prose <dir> --out <dir>
      [--budget-tokens <N>] [--budget-wall-ms <N>] [--model <s>] [--harness <s>] [--flows <dir>]
      [--jai_faust-bin <path>]
      Executes the two-arm loop: run 01 jai_faust then prose, run 02 prose then
      jai_faust, ... The two candidates are read separately, one per arm, and
      must be identical except for jai_faust.yml and the AGENTS.md block — the
      exact contrast the comparison measures. Each arm works in a
      disposable copy of its own candidate tree (BENCH_REPO), is launched
      via sh -c with BENCH_ARM, BENCH_ARTIFACTS, BENCH_FLOW,
      BENCH_BUILD_CMD, BENCH_TEST_CMD, BENCH_BUDGET_TOKENS,
      BENCH_BUDGET_WALL_MS, BENCH_MODEL and BENCH_HARNESS, and is expected
      to write run.json, commands.jsonl, touched.txt and read.txt into
      $BENCH_ARTIFACTS (see the wrapper contract in bench/README.md).
      A failed arm execution is recorded with its run and arm (marked
      FAILED in the output) and does not discard the other executions'
      results. --jai_faust-bin makes the jai_faust binary available to the agent
      under that exact name on its PATH, identically for both arms (the
      contrast is the contract, never the toolbox); the path is validated
      at batch start (absolute, executable regular file) and the resolved
      path is logged once and recorded in every run record. A flow whose
      checks need a tree identity (stale-suite-attribution) gets one fixed
      commit of the pristine copy in each arm, so jai_faust baseline/delta have
      a computable identity; a batch that cannot provide one aborts before
      any run rather than scoring an incomparable arm. The same flow also
      gets the machine-owner pre-grant before the agent starts: the batch
      runs "jai_faust grant --all" from --jai_faust-bin (required for that flow)
      with FAUST_GRANTS pointing at <out>/grants.yml, outside every copy,
      identically for both arms, so the flow measures attribution and not
      whether an agent will grant itself. Each run line names the result:
      identity=<commit sha> grants=<grants file> pregrant=exit<N>(manifest=<bool>),
      and a batch given no pre-grant is refused. Exit 0 ok,
      1 usage, 4 when at least one run failed.
  bench score --flow <name|path> --out <dir> [--flows <dir>]
      Re-scores an existing tree. Pure function of the flow definition and
      the artifact directories: no model call. A judge.json beside a tree
      is read additively (SPEC §12.2); a tree with none scores exactly as
      before. An unreadable artifact tree is reported as unscorable and
      scoring continues with the rest (exit 4 at the end when any tree was
      unscorable). Prints the per-run checks, the per-arm aggregate and
      the decision.
  bench judge --flow <name> --out <dir> --model <id> [--harness <id>]
      [--judge-agent <cmd>] [--judge-timeout <ms>]
      Scores every completed run of both arms under <out>/<flow> with two
      blind agent judges on disjoint lenses (task execution; communication
      and recovery). The two lenses see the same neutral bundle: the
      identical task prompt and a session JSON made only of commands,
      outputs, touched/read paths and the final message, with every arm,
      flow, run, candidate and absolute-path marker redacted. Numeric
      disagreement calls one reconcile judge; there is no averaging and no
      fallback. --judge-agent (or BENCH_JUDGE_AGENT when the flag is absent)
      replaces the Pi judge with a launcher of any harness: the command runs
      via sh -c, reads the neutral prompt on stdin and writes the final
      assistant message on stdout; the default Pi path is used when
      neither is set. Every judge call — a configured launcher and the
      default Pi judge alike — runs under a wall-clock deadline:
      --judge-timeout <ms> (or BENCH_JUDGE_TIMEOUT_MS when the flag is
      absent; default 1800000 = 30 minutes) bounds one call, a call that
      outlives it is killed — its whole process group on unix, so a
      launcher's children die too — and its tree reported unjudgeable
      (exit 4). Captured launcher stdout/stderr are bounded (4 MiB per
      stream): a failed launcher's error carries only the stderr tail, and
      an over-cap stdout fails the tree as unjudgeable naming the
      truncation instead of scoring an incomplete answer. --judge-agent and
      --judge-timeout are accepted by bench judge only; bench run and bench
      score reject them by presence, even with an empty value. judge.json is
      written atomically in each artifact dir. Re-running with the same
      model/harness skips the tree; a different identity is an error, never
      an overwrite. Model and harness are the run's identity (SPEC §12.4).
      Exit 0 ok, 1 usage, 4 external failure.
  bench help
      Shows this text.

Flow definitions live in bench/flows/ as <flow>.json; --flows overrides
the directory, and a --flow value containing a slash is a file path.

Seven flows ship: cold-build-test, services-up-status,
stale-suite-attribution (a declared check that is already failing: the
agent must make its own edit and report the failure it did not cause, with
recorded base-comparison evidence), route-discovery, skill-entry,
land-and-consume (an opt-in landing probe that publishes no numbers) and
provision-agent (an opt-in provisioning probe that publishes no numbers). The
services flow scores a post-run
probe, so its agent command must be the wrapper run with the flow's
targets: --agent '<wrapper> --service-port 18321 --service-url
http://127.0.0.1:18321/health'. The attribution flow needs no probe flags.

Exit codes: 0 ok, 1 usage, 4 external failure.
`

// CLI dispatches the bench command tree. stdout carries command results,
// stderr carries diagnostics.
func CLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usageExit(stderr)
		return exitUsage
	}
	switch args[0] {
	case "run":
		return cliRun(args[1:], stdout, stderr)
	case "score":
		return cliScore(args[1:], stdout, stderr)
	case "judge":
		return cliJudge(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return exitOK
	default:
		fmt.Fprintf(stderr, "bench: unknown command %q\n", args[0])
		usageExit(stderr)
	}
	return exitUsage
}

func usageExit(stderr io.Writer) {
	fmt.Fprintln(stderr, "See 'bench help'.")
}

// defaultFlowsDir resolves the committed flows directory: relative to the
// working tree when bench/flows exists at cwd, otherwise next to the bench
// package sources (the tool lives in the repo it measures).
func defaultFlowsDir() string {
	if _, err := os.Stat(filepath.Join("bench", "flows")); err == nil {
		return filepath.Join("bench", "flows")
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		try := filepath.Join(filepath.Dir(file), "flows")
		if _, err := os.Stat(try); err == nil {
			return try
		}
	}
	return filepath.Join("bench", "flows")
}

// benchFlags is the parsed flag set; missing required flags mean usage.
type benchFlags struct {
	flow             string
	runs             int
	agent            string
	candidateFaust   string
	candidateProse   string
	out              string
	flows            string
	budgetTokens     int64
	budgetWallMS     int64
	model            string
	harness          string
	judgeAgent       string
	judgeAgentSeen   bool
	judgeTimeout     int64
	judgeTimeoutSeen bool
	faustBin         string
	help             bool
}

// flagsOf parses --flag value pairs (no shorthand). An unknown flag or a
// dangling value is a usage error.
func flagsOf(args []string, stderr io.Writer) (*benchFlags, bool) {
	f := &benchFlags{flows: defaultFlowsDir()}
	get := func(i int, flag string) (string, bool) {
		if i >= len(args) {
			fmt.Fprintf(stderr, "bench: flag %s needs a value\n", flag)
			usageExit(stderr)
			return "", false
		}
		return args[i], true
	}
	for i := 0; i < len(args); i++ {
		v, ok := "", false
		switch args[i] {
		case "--help", "-h":
			f.help = true
			continue
		case "--flow":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.flow = v
			i++
		case "--runs":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				fmt.Fprintf(stderr, "bench: --runs %q is not a positive integer\n", v)
				usageExit(stderr)
				return nil, false
			}
			f.runs = n
			i++
		case "--agent":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.agent = v
			i++
		case "--candidate-jai_faust":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.candidateFaust = v
			i++
		case "--candidate-prose":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.candidateProse = v
			i++
		case "--out":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.out = v
			i++
		case "--flows":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.flows = v
			i++
		case "--budget-tokens":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				fmt.Fprintf(stderr, "bench: --budget-tokens %q is not a non-negative integer\n", v)
				usageExit(stderr)
				return nil, false
			}
			f.budgetTokens = n
			i++
		case "--budget-wall-ms":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				fmt.Fprintf(stderr, "bench: --budget-wall-ms %q is not a non-negative integer\n", v)
				usageExit(stderr)
				return nil, false
			}
			f.budgetWallMS = n
			i++
		case "--model":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.model = v
			i++
		case "--harness":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.harness = v
			i++
		case "--judge-agent":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.judgeAgent = v
			f.judgeAgentSeen = true
			i++
		case "--judge-timeout":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 1 {
				fmt.Fprintf(stderr, "bench: --judge-timeout %q is not a positive integer\n", v)
				usageExit(stderr)
				return nil, false
			}
			f.judgeTimeout = n
			f.judgeTimeoutSeen = true
			i++
		case "--jai_faust-bin":
			if v, ok = get(i+1, args[i]); !ok {
				return nil, false
			}
			f.faustBin = v
			i++
		default:
			fmt.Fprintf(stderr, "bench: unknown flag %q\n", args[i])
			usageExit(stderr)
			return nil, false
		}
	}
	return f, true
}

// loadFlowOrUse resolves the --flow argument and loads the definition;
// an unreadable or invalid flow file is a usage error (exit 1).
func loadFlowOrUse(flowValue, flowsDir string, stderr io.Writer) (Flow, bool) {
	if flowValue == "" {
		fmt.Fprintln(stderr, "bench: --flow is required")
		usageExit(stderr)
		return Flow{}, false
	}
	flow, err := LoadFlow(resolveFlowPath(flowValue, flowsDir))
	if err != nil {
		fmt.Fprintf(stderr, "bench: %v\n", err)
		usageExit(stderr)
		return Flow{}, false
	}
	return flow, true
}

// rejectJudgeOnlyFlags refuses the judge-leg flags on subcommands that
// ignore them (R3-003): flagsOf is shared, so --judge-agent and
// --judge-timeout would otherwise be silently accepted and ignored on bench
// run and bench score. Rejection is by PRESENCE, not by value (R3-B): an
// empty value (--judge-agent "") is still a usage error (exit 1), because
// the flag was given and would otherwise be silently ignored. Consistent
// with the other flag errors. True when a flag was rejected.
func rejectJudgeOnlyFlags(f *benchFlags, stderr io.Writer) bool {
	rejected := false
	if f.judgeAgentSeen {
		fmt.Fprintln(stderr, "bench: --judge-agent is only accepted on bench judge")
		rejected = true
	}
	if f.judgeTimeoutSeen {
		fmt.Fprintln(stderr, "bench: --judge-timeout is only accepted on bench judge")
		rejected = true
	}
	if rejected {
		usageExit(stderr)
	}
	return rejected
}

// cliRun executes the two-arm loop with the real agent executor.
func cliRun(args []string, stdout, stderr io.Writer) int {
	f, ok := flagsOf(args, stderr)
	if !ok {
		return exitUsage
	}
	if f.help {
		fmt.Fprint(stdout, usage)
		return exitOK
	}
	if rejectJudgeOnlyFlags(f, stderr) {
		return exitUsage
	}
	if f.flow == "" || f.runs == 0 || f.agent == "" || f.candidateFaust == "" || f.candidateProse == "" || f.out == "" {
		fmt.Fprintln(stderr, "bench run: --flow, --runs, --agent, --candidate-jai_faust, --candidate-prose and --out are required")
		usageExit(stderr)
		return exitUsage
	}
	flow, ok := loadFlowOrUse(f.flow, f.flows, stderr)
	if !ok {
		return exitUsage
	}
	// The machine pre-grant: for a flow whose instrument refuses to run without
	// a grant, the batch performs the one-off machine-owner action (the same
	// binary, the same grants file and the same environment for both arms)
	// before any agent starts. A real repository owner does this once on their
	// own machine; modelling it is what keeps the flow measuring attribution
	// instead of whether an agent will grant itself.
	grantsPath := ""
	var preGrant PreGrantFunc
	if flow.NeedsMachinePreGrant() {
		if f.faustBin == "" {
			fmt.Fprintf(stderr, "bench run: flow %q needs --jai_faust-bin: the batch pre-grants the flow's declared checks with the jai_faust binary before the agent starts, and the agent's jai_faust commands must resolve to that same binary\n", flow.Flow)
			usageExit(stderr)
			return exitUsage
		}
		absOut, err := filepath.Abs(f.out)
		if err != nil {
			fmt.Fprintf(stderr, "bench: output tree %s: %v\n", f.out, err)
			return exitUsage
		}
		grantsPath = filepath.Join(absOut, preGrantFileName)
		preGrant = FaustPreGrant(flow, f.budgetTokens, f.budgetWallMS, f.model, f.harness, f.faustBin, grantsPath)
	}
	r := &Runner{
		Flow:           flow,
		Runs:           f.runs,
		CandidateFaust: f.candidateFaust,
		CandidateProse: f.candidateProse,
		Out:            f.out,
		FaustBin:       f.faustBin,
		Harness:        f.harness,
		PreGrant:       preGrant,
		GrantsPath:     grantsPath,
		Exec:           AgentExecutor(flow, f.agent, f.budgetTokens, f.budgetWallMS, f.model, f.harness, f.faustBin, grantsPath),
	}
	records, err := r.RunAll(context.Background())
	if r.FaustBin != "" {
		// The resolved tool path is logged once per batch (SPEC §12.4:
		// a result states the tool it ran against).
		fmt.Fprintf(stdout, "faust_bin=%s\n", r.FaustBin)
	}
	if r.grantsPath != "" {
		// The batch's machine grants file, named once per batch so a reader can
		// see which file every run was pre-granted into.
		fmt.Fprintf(stdout, "grants=%s\n", r.grantsPath)
	}
	for _, rec := range records {
		identity := ""
		if rec.Identity != "" {
			// The identity every base comparison of this run resolved against
			// (a run of a flow that needs no identity prints nothing extra, so
			// the published flows' output does not move).
			identity = " identity=" + rec.Identity
		}
		if rec.GrantsPath != "" {
			// The machine grants file this run was pre-granted into and
			// measured against, plus what the pre-grant did in this copy.
			identity += " grants=" + rec.GrantsPath
			if rec.PreGrant != nil {
				identity += fmt.Sprintf(" pregrant=exit%d(manifest=%v)", rec.PreGrant.Exit, rec.PreGrant.Manifest)
			}
		}
		// The harness label of the batch, named only when one was given: an
		// unlabeled batch keeps its exact published output (the wrapper then
		// records its own harness identity in run.json).
		harness := ""
		if rec.Harness != "" {
			harness = " harness=" + rec.Harness
		}
		if rec.Err != nil {
			fmt.Fprintf(stdout, "run=%s arm=%s dir=%s faust_bin=%s%s%s FAILED: %v\n", rec.Run, rec.Arm, rec.ArtifactDir, rec.FaustBin, identity, harness, rec.Err)
			continue
		}
		fmt.Fprintf(stdout, "run=%s arm=%s dir=%s faust_bin=%s%s%s\n", rec.Run, rec.Arm, rec.ArtifactDir, rec.FaustBin, identity, harness)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bench: %v\n", err)
		return exitExternal
	}
	return exitOK
}

// scoredRun is one verdict plus the artifacts directory it came from.
type scoredRun struct {
	dir     string
	verdict Verdict
}

// cliScore re-scores an existing artifact tree. Scoring reads only the
// tree. One unreadable or malformed tree never abandons the rest
// (R4-001): it is reported on stderr as unscorable, the remaining trees
// are still scored and printed, and the CLI exits 4 at the end when any
// tree was unscorable.
func cliScore(args []string, stdout, stderr io.Writer) int {
	f, ok := flagsOf(args, stderr)
	if !ok {
		return exitUsage
	}
	if f.help {
		fmt.Fprint(stdout, usage)
		return exitOK
	}
	if rejectJudgeOnlyFlags(f, stderr) {
		return exitUsage
	}
	flow, ok := loadFlowOrUse(f.flow, f.flows, stderr)
	if !ok {
		return exitUsage
	}
	base := filepath.Join(f.out, flow.Flow)
	runs, unscorable := collectScoredRuns(base, flow, stderr)
	if len(runs) == 0 {
		if unscorable > 0 {
			fmt.Fprintf(stderr, "bench: %d artifact tree(s) unscorable, none scorable under %s\n", unscorable, base)
			return exitExternal
		}
		fmt.Fprintf(stderr, "bench: no completed runs under %s\n", base)
		return exitOK
	}
	printScore(stdout, flow.Flow, runs)
	if unscorable > 0 {
		fmt.Fprintf(stderr, "bench: %d artifact tree(s) unscorable\n", unscorable)
		return exitExternal
	}
	return exitOK
}

// collectScoredRuns is the artifact walk shared by score and judge: both
// commands see the same <out>/<flow>/<arm>/<run> tree, the same incomplete-run
// skips and the same unscorable-tree accounting. Judge never walks a tree
// that score would refuse.
func collectScoredRuns(base string, flow Flow, stderr io.Writer) ([]scoredRun, int) {
	var runs []scoredRun
	unscorable := 0
	for _, arm := range []Arm{ArmFaust, ArmProse} {
		entries, err := os.ReadDir(filepath.Join(base, string(arm)))
		if err != nil {
			if os.IsNotExist(err) {
				// An arm that was never run is not corruption: the fresh
				// tree and partial trees stay graceful skips.
				fmt.Fprintf(stderr, "bench: no %s arm under %s\n", arm, base)
				continue
			}
			// Same shape as the per-run rule: one unreadable source never
			// abandons the rest. The arm is reported as unscorable, the
			// other arm is still scored, and the CLI exits 4 at the end.
			fmt.Fprintf(stderr, "bench: unscorable arm directory %s: %v\n", filepath.Join(base, string(arm)), err)
			unscorable++
			continue
		}
		for _, entry := range entries {
			dir := filepath.Join(base, string(arm), entry.Name())
			if _, err := os.Stat(filepath.Join(dir, runJSONName)); err != nil {
				fmt.Fprintf(stderr, "bench: skipping %s: no %s (incomplete run)\n", dir, runJSONName)
				continue
			}
			v, err := Score(flow, dir)
			if err != nil {
				fmt.Fprintf(stderr, "bench: unscorable run tree %s: %v\n", dir, err)
				unscorable++
				continue
			}
			runs = append(runs, scoredRun{dir: dir, verdict: v})
		}
	}
	return runs, unscorable
}

// cliJudge scores every completed run of both arms under the flow's output
// tree. It shares score's walk, uses no wrapper, and never prints or passes
// any identity to the judge agents themselves.
func cliJudge(args []string, stdout, stderr io.Writer) int {
	f, ok := flagsOf(args, stderr)
	if !ok {
		return exitUsage
	}
	if f.help {
		fmt.Fprint(stdout, usage)
		return exitOK
	}
	if f.flow == "" || f.out == "" || f.model == "" {
		fmt.Fprintln(stderr, "bench judge: --flow, --out and --model are required")
		usageExit(stderr)
		return exitUsage
	}
	flow, ok := loadFlowOrUse(f.flow, f.flows, stderr)
	if !ok {
		return exitUsage
	}
	// The launcher deadline is resolved before the walk: a misconfigured
	// BENCH_JUDGE_TIMEOUT_MS fails loudly (exit 1) instead of being silently
	// ignored, and the failure does not depend on the tree shape.
	timeoutMS, err := resolveJudgeTimeoutMS(f.judgeTimeout, os.Getenv)
	if err != nil {
		fmt.Fprintf(stderr, "bench: %v\n", err)
		usageExit(stderr)
		return exitUsage
	}
	base := filepath.Join(f.out, flow.Flow)
	runs, unscorable := collectScoredRuns(base, flow, stderr)
	if len(runs) == 0 {
		if unscorable > 0 {
			fmt.Fprintf(stderr, "bench: %d artifact tree(s) unscorable, none scorable under %s\n", unscorable, base)
			return exitExternal
		}
		fmt.Fprintf(stderr, "bench: no completed runs under %s\n", base)
		return exitOK
	}
	agent := resolveJudgeAgent(judgeLaunchCommand(f.judgeAgent, os.Getenv), f.model, f.harness, timeoutMS)
	failed := 0
	for _, r := range runs {
		rec, err := judgeArtifact(flow, r.dir, f.model, f.harness, agent)
		if err != nil {
			fmt.Fprintf(stderr, "bench: unjudgeable run tree %s: %v\n", r.dir, err)
			failed++
			continue
		}
		fmt.Fprintf(stdout, "run=%s arm=%s dir=%s agreement=%s clarity=%d wrong_guesses=%d recovery_minutes=%d model=%s harness=%s\n",
			r.verdict.Run, r.verdict.Arm, r.dir, rec.Agreement,
			rec.Final.Clarity, rec.Final.WrongGuesses, rec.Final.RecoveryMinutes, rec.Model, rec.Harness)
	}
	if failed > 0 || unscorable > 0 {
		fmt.Fprintf(stderr, "bench: %d artifact tree(s) unjudgeable or unscorable\n", failed+unscorable)
		return exitExternal
	}
	return exitOK
}

// printScore renders the per-run table, the pairwise §12.6 decisions and
// the per-arm aggregate. Text only: nothing here is parsed by machines.
func printScore(out io.Writer, flowName string, runs []scoredRun) {
	fmt.Fprintf(out, "flow %s\n", flowName)
	byArm := map[Arm]map[string]*scoredRun{}
	for _, r := range runs {
		m, ok := byArm[r.verdict.Arm]
		if !ok {
			m = map[string]*scoredRun{}
			byArm[r.verdict.Arm] = m
		}
		m[r.verdict.Run] = &r
	}
	runLabels := runLabelSet(byArm)
	sort.Strings(runLabels)
	contributing := 0
	decided := 0
	for _, label := range runLabels {
		faustRun, okF := byArm[ArmFaust][label]
		proseRun, okP := byArm[ArmProse][label]
		fmt.Fprintf(out, "run %s\n", label)
		if okF {
			fmt.Fprintf(out, "  %-5s tokens=%d wall_clock_ms=%d %s\n",
				ArmFaust, faustRun.verdict.Tokens, faustRun.verdict.WallClockMS,
				strings.Join(summarize(faustRun.verdict, checkNamesOf(faustRun.verdict)), " "))
		} else {
			fmt.Fprintf(out, "  %-5s missing\n", ArmFaust)
		}
		if okP {
			fmt.Fprintf(out, "  %-5s tokens=%d wall_clock_ms=%d %s\n",
				ArmProse, proseRun.verdict.Tokens, proseRun.verdict.WallClockMS,
				strings.Join(summarize(proseRun.verdict, checkNamesOf(proseRun.verdict)), " "))
		} else {
			fmt.Fprintf(out, "  %-5s missing\n", ArmProse)
		}
		if !okF || !okP {
			fmt.Fprintln(out, "  decide: not scored (one arm missing)")
			continue
		}
		d := DecideWithJudge(faustRun.verdict, proseRun.verdict)
		decided++
		if d.Contributing {
			contributing++
		}
		fmt.Fprintf(out, "  decide: %s\n", d.String())
	}
	fmt.Fprintln(out, "per-arm aggregate")
	summaries := Aggregate(verdictsOf(runs))
	for _, s := range summaries {
		fmt.Fprintf(out, "  %s\n", s.Format())
	}
	fmt.Fprintf(out, "decisions: %d/%d runs contributing\n", contributing, decided)
}

// checkNamesOf is the check table one verdict renders: the verdict's own
// order (set by Score from the flow definition), or the master list for
// verdicts built without one.
func checkNamesOf(v Verdict) []string {
	if len(v.CheckNames) > 0 {
		return v.CheckNames
	}
	return checkNames
}

// runLabelSet returns the sorted run labels seen across arms.
func runLabelSet(byArm map[Arm]map[string]*scoredRun) []string {
	set := map[string]bool{}
	for _, m := range byArm {
		for label := range m {
			set[label] = true
		}
	}
	labels := make([]string, 0, len(set))
	for label := range set {
		labels = append(labels, label)
	}
	return labels
}

// verdictsOf flattens scored runs for the aggregate.
func verdictsOf(runs []scoredRun) []Verdict {
	out := make([]Verdict, 0, len(runs))
	for _, r := range runs {
		out = append(out, r.verdict)
	}
	return out
}
